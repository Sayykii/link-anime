package api

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/recovery"
)

func (s *Server) backupFailed(operation string, err error) {
	log.Printf("[recovery] %s: %v", operation, err)
	if strings.HasPrefix(operation, "Before ") {
		operation = "Safety backup before " + strings.TrimPrefix(operation, "Before ")
	}
	detail := operation + " failed. Check free space and backup directory permissions."
	database.Record("recovery", "backup", "Backup needs attention", detail, "/backups", true)
	if n := s.Notifier.Load(); n != nil {
		n.Send("link-anime backup needs attention", detail, nil, "red")
	}
}

func (s *Server) safety(reason string) error {
	if s.Recovery == nil {
		return nil
	}
	progress, finish := s.Tasks.Observe("safety")
	if b, err := s.Recovery.CreateWithProgress("safety", reason, recovery.Progress(progress)); err != nil {
		finish("", errors.New("Check the safety backup in Backups."))
		if b.ID != "" {
			// A verified snapshot is already durable. A failure to remove
			// older copies should not stop the protected action.
			s.backupFailed("Safety backup cleanup", err)
			return nil
		}
		s.backupFailed(reason, err)
		return errors.New("operation stopped because a safety backup could not be completed. Check Backups")
	}
	finish("Safety backup verified.", nil)
	return nil
}

func (s *Server) BeforeBatch() error { return s.safety("Before batch linking") }

func (s *Server) protect(w http.ResponseWriter, reason string) bool {
	if err := s.safety(reason); err != nil {
		jsonError(w, err.Error(), http.StatusInsufficientStorage)
		return false
	}
	return true
}

func (s *Server) scheduledBackup() {
	if !s.Recovery.Due() {
		return
	}
	s.Maintenance.Lock()
	defer s.Maintenance.Unlock()
	progress, finish := s.Tasks.Observe("scheduled")
	b, err := s.Recovery.RunDueWithProgress(recovery.Progress(progress))
	if err != nil {
		finish("", errors.New("Check the scheduled backup in Backups."))
	} else if b != nil {
		finish("Scheduled backup verified.", nil)
	} else {
		finish("Schedule changed. No backup due.", nil)
	}
	if err != nil && b != nil {
		s.backupFailed("Scheduled backup cleanup", err)
	} else if err != nil {
		s.backupFailed("Scheduled backup", err)
	} else if b != nil {
		database.Record("recovery", "backup", "Scheduled backup verified", b.Version, "/backups", false)
	}
}

// StartBackups processes one missed schedule on startup. It returns a stop
// function so no scheduler or recovery check can write to a closed database.
func (s *Server) StartBackups() func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		s.scheduledBackup()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				s.scheduledBackup()
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		s.recoveryChecks.Wait()
		s.Recovery.Close()
	}
}
