package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"link-anime/internal/auth"
	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/recovery"
	"link-anime/internal/scanner"
	"link-anime/internal/shoko"
	"link-anime/internal/tasks"
)

// Task control and progress stay reachable even while a backup holds the
// maintenance lock. Only the worker acquires the lock for the actual work.
func sessionOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		cookie, err := r.Cookie("link-anime-session")
		if err != nil || !auth.ValidateSession(cookie.Value) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			jsonError(w, "Sign in to manage this server.", 403)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) taskRoutes(r chi.Router) {
	r.Use(sessionOnly)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.Tasks == nil {
				jsonError(w, "Tasks are unavailable.", 503)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/", func(w http.ResponseWriter, r *http.Request) { jsonOK(w, s.Tasks.List()) })
	r.Post("/", func(w http.ResponseWriter, r *http.Request) {
		var input tasks.Request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !input.Allowed() {
			jsonError(w, "Choose a supported task.", 400)
			return
		}
		task, err := s.Tasks.Submit(input, false)
		writeTask(w, task, err)
	})
	r.Post("/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.Cancel(chi.URLParam(r, "id"))
		writeTask(w, t, err)
	})
	r.Post("/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.Retry(chi.URLParam(r, "id"))
		writeTask(w, t, err)
	})
}

func writeTask(w http.ResponseWriter, t tasks.Task, err error) {
	if err != nil {
		jsonError(w, err.Error(), 409)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	jsonOK(w, t)
}

func (s *Server) StartOperations() func() {
	s.started = time.Now()
	s.scanWake = make(chan struct{}, 1)
	s.libraryIndex()
	s.Tasks = tasks.New(s.Config.DataDir, s.runTask, func(t tasks.Task) {
		if s.Hub == nil {
			return
		}
		s.Hub.Broadcast(models.WSMessage{Type: "tasks_changed", Data: map[string]any{"kind": t.Kind, "status": t.Status, "automatic": t.Automatic}})
	})
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(5 * time.Minute)
		defer tick.Stop()
		var pending <-chan time.Time
		submit := func() { s.Tasks.Submit(tasks.Request{Kind: "scan"}, true) }
		submit()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				submit()
			case <-s.scanWake:
				if pending == nil {
					pending = time.After(350 * time.Millisecond)
				}
			case <-pending:
				pending = nil
				submit()
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		s.downloads.close()
		s.Tasks.Close()
		// Stop delayed import work before the caller closes SQLite. A timer
		// already waiting for the lock will see the detached client and exit.
		s.Maintenance.Lock()
		defer s.Maintenance.Unlock()
		s.importMu.Lock()
		defer s.importMu.Unlock()
		s.Shoko.Store(nil)
		if s.importTimer != nil {
			s.importTimer.Stop()
		}
		if s.verification != nil {
			s.verification.Stop()
		}
	}
}

func (s *Server) runTask(ctx context.Context, t tasks.Task, progress tasks.Progress) (tasks.Outcome, error) {
	var zero tasks.Outcome
	if t.Kind == "backup" {
		if s.Recovery == nil {
			return zero, errors.New("Backups are unavailable.")
		}
		progress("Waiting for active changes", 0, 5)
		b, err := s.manualBackup(recovery.Progress(progress))
		if err != nil {
			return zero, errors.New("Could not save a verified backup. Check free space and permissions.")
		}
		return tasks.Outcome{Message: "Backup saved and verified.", BackupID: b.ID}, nil
	}
	// The sync reads only the captured client. Holding the maintenance
	// lock across remote pages would unnecessarily delay a backup or restore.
	if t.Kind == "sync" {
		c := s.Shoko.Load()
		if c == nil {
			return zero, errors.New("Connect Shoko in Settings to sync metadata.")
		}
		result, err := c.Sync(ctx, shoko.Progress(progress))
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		if err != nil || s.Shoko.Load() != c {
			return zero, errors.New("Could not finish the sync. Check Shoko in System health and retry.")
		}
		return tasks.Outcome{Message: result}, nil
	}
	s.Maintenance.RLock()
	defer s.Maintenance.RUnlock()
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	switch t.Kind {
	case "scan", "rescan":
		return s.runScan(ctx, t.Kind == "rescan", progress)
	case "integrity", "verify":
		if s.Recovery == nil {
			return zero, errors.New("Database checks are unavailable.")
		}
		if err := s.Recovery.VerifyWithProgress(t.Target, recovery.Progress(progress)); err != nil {
			if t.Target != "" {
				return zero, errors.New("Backup verification failed. Check the archive in Backups.")
			}
			return zero, errors.New("SQLite integrity check failed. Review your backups before making changes.")
		}
		if t.Target == "" {
			return tasks.Outcome{Message: "SQLite integrity and references verified."}, nil
		}
		return tasks.Outcome{Message: "Archive contents and database verified.", BackupID: t.Target}, nil
	default:
		return zero, errors.New("Unsupported task.")
	}
}

func (s *Server) manualBackup(p recovery.Progress) (recovery.Backup, error) {
	s.Maintenance.Lock()
	defer s.Maintenance.Unlock()
	b, err := s.Recovery.CreateWithProgress("manual", "Manual backup", p)
	if err != nil {
		s.backupFailed("Manual backup", err)
		return b, err
	}
	database.Record("recovery", "backup", "Manual backup verified", b.Version, "/backups", false)
	return b, nil
}

func (s *Server) runScan(ctx context.Context, full bool, p tasks.Progress) (tasks.Outcome, error) {
	read, reused := 0, 0
	var unavailable []string
	var replaced bool
	for _, k := range []scanner.Kind{scanner.Shows, scanner.Movies, scanner.Downloads} {
		root := s.storageRoot(k)
		stage := "Scanning " + string(k)
		p(stage, 0, 0)
		_, counts, err := s.libraryIndex().Refresh(ctx, k, root, full, func(done, total int) { p(stage, done, total) })
		if ctx.Err() != nil {
			return tasks.Outcome{}, ctx.Err()
		}
		if err != nil || root != s.storageRoot(k) {
			unavailable = append(unavailable, string(k))
			replaced = replaced || errors.Is(err, scanner.ErrReplaced)
			continue
		}
		if s.libraryIndex().Pending(k) {
			s.wakeIndex()
		}
		read += counts.Read
		reused += counts.Reused
	}
	if len(unavailable) > 0 {
		hint := "Check storage in System health and retry."
		if replaced {
			hint = "Verify that the original mount is present before forcing a full rescan."
		}
		return tasks.Outcome{}, fmt.Errorf("Could not update %s. %s", strings.Join(unavailable, ", "), hint)
	}
	return tasks.Outcome{Message: fmt.Sprintf("%d entries scanned, %d unchanged.", read, reused)}, nil
}
