package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"link-anime/internal/auth"
	"link-anime/internal/database"
	"link-anime/internal/recovery"
	"link-anime/internal/rss"
)

// Never replace state while another operation is linking files, submitting
// transfers, or saving preferences.
func (s *Server) maintenanceGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Maintenance.RLock()
		defer s.Maintenance.RUnlock()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoveryRoutes(r chi.Router) {
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			// A userscript API key should not grant access to connection secrets.
			cookie, err := r.Cookie("link-anime-session")
			if err != nil || !auth.ValidateSession(cookie.Value) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				jsonError(w, "Sign in to manage backups.", 403)
				return
			}
			if s.Recovery == nil {
				jsonError(w, "Backups are unavailable.", 503)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/", s.handleBackups)
	r.Get("/paused", func(w http.ResponseWriter, _ *http.Request) { jsonOK(w, rss.Paused()) })
	r.Post("/backup", s.handleManualBackup)
	r.Put("/schedule", s.handleBackupSchedule)
	r.Get("/export", s.handleExport)
	r.Post("/preview", s.handlePreviewUpload)
	r.Post("/restore", s.handleRestore)
	r.Post("/cancel", s.handleCancelRestore)
	r.Post("/verify", s.handleVerify)
	r.Post("/check", s.handleRecheck)
	r.Post("/resume", s.handleResume)
	r.Get("/{id}/download", s.handleBackupDownload)
	r.Post("/{id}/preview", s.handlePreviewLocal)
	r.Post("/{id}/verify", s.handleVerify)
	r.Delete("/{id}", s.handleDeleteBackup)
}

func (s *Server) handleBackups(w http.ResponseWriter, _ *http.Request) {
	o, err := s.Recovery.Overview()
	if err != nil {
		jsonError(w, "Could not read the backup history or schedule.", 500)
		return
	}
	jsonOK(w, o)
}

func (s *Server) handleManualBackup(w http.ResponseWriter, _ *http.Request) {
	s.Maintenance.Lock()
	defer s.Maintenance.Unlock()
	b, err := s.Recovery.Create("manual", "Manual backup")
	if err != nil {
		s.backupFailed("Manual backup", err)
		jsonError(w, "Could not create a verified backup. Check free space and permissions.", 500)
		return
	}
	database.Record("recovery", "backup", "Manual backup verified", b.Version, "/backups", false)
	jsonOK(w, b)
}

func (s *Server) handleBackupSchedule(w http.ResponseWriter, r *http.Request) {
	var p recovery.Policy
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
		jsonError(w, "Invalid schedule.", 400)
		return
	}
	if err := s.Recovery.SetPolicy(p); err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	jsonOK(w, true)
}

func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	f, err := s.Recovery.Download(id)
	if err != nil {
		backupError(w, err)
		return
	}
	defer f.Close()
	name := "link-anime-" + id + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, time.Time{}, f)
}

func (s *Server) portableSettings() recovery.Settings {
	return recovery.Settings{Downloads: s.getDownloadDir(), Shows: s.getMediaDir(), Movies: s.getMoviesDir(),
		Category: settingOr("qbit_category", s.Config.QbitCategory), WebUI: settingOr("shoko_web_url", "")}
}

func (s *Server) exportSettings() ([]byte, error) {
	s.Maintenance.Lock()
	defer s.Maintenance.Unlock()
	return s.Recovery.Export(s.portableSettings())
}

func (s *Server) handleExport(w http.ResponseWriter, _ *http.Request) {
	data, err := s.exportSettings()
	if err != nil {
		backupError(w, err)
		return
	}
	name := "link-anime-config-" + time.Now().Format("2006-01-02") + ".json"
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write(data)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	if err := s.Recovery.Delete(chi.URLParam(r, "id")); err != nil {
		backupError(w, err)
		return
	}
	jsonOK(w, true)
}

func backupError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		jsonError(w, "Backup not found. Refresh the list.", 404)
	case errors.Is(err, os.ErrPermission):
		jsonError(w, "Check the backup directory permissions.", 500)
	default:
		jsonError(w, err.Error(), 400)
	}
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	if err := s.Recovery.Verify(chi.URLParam(r, "id")); err != nil {
		backupError(w, err)
		return
	}
	jsonOK(w, true)
}

func (s *Server) handlePreviewLocal(w http.ResponseWriter, r *http.Request) {
	p, err := s.Recovery.PreviewLocal(chi.URLParam(r, "id"))
	if err != nil {
		backupError(w, err)
		return
	}
	s.writePreview(w, p)
}

func (s *Server) writePreview(w http.ResponseWriter, p recovery.Preview) {
	// Empty settings fall back to this instance's environment.
	for value, fallback := range map[*string]string{
		&p.Settings.Downloads: s.Config.DownloadDir, &p.Settings.Shows: s.Config.MediaDir,
		&p.Settings.Movies: s.Config.MoviesDir, &p.Settings.Category: s.Config.QbitCategory,
	} {
		if *value == "" {
			*value = fallback
		}
	}
	jsonOK(w, struct {
		recovery.Preview
		Active recovery.Settings `json:"active"`
	}{p, s.portableSettings()})
}

func (s *Server) handlePreviewUpload(w http.ResponseWriter, r *http.Request) {
	mime, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	if mime != "application/json" && mime != "application/zip" {
		jsonError(w, "Choose a configuration JSON or a backup ZIP.", 415)
		return
	}
	limit := int64(recovery.MaxArchive)
	if mime == "application/json" {
		limit = recovery.MaxConfig
	}
	if r.ContentLength > limit {
		jsonError(w, "This file exceeds the upload limit.", 413)
		return
	}
	p, err := s.Recovery.PreviewUpload(http.MaxBytesReader(w, r.Body, limit), mime == "application/json")
	if err != nil {
		backupError(w, err)
		return
	}
	s.writePreview(w, p)
}

type confirmation struct {
	Token   string `json:"token"`
	Confirm bool   `json:"confirm"`
}

func confirmRequest(w http.ResponseWriter, r *http.Request) (confirmation, bool) {
	var v confirmation
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF || !v.Confirm {
		jsonError(w, "Explicit confirmation is required.", 400)
		return v, false
	}
	return v, true
}

func (s *Server) handleCancelRestore(w http.ResponseWriter, r *http.Request) {
	var v confirmation
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&v) != nil {
		jsonError(w, "Missing preview", 400)
		return
	}
	s.Recovery.Cancel(v.Token)
	jsonOK(w, true)
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	v, ok := confirmRequest(w, r)
	if !ok {
		return
	}
	s.Maintenance.Lock()
	defer s.Maintenance.Unlock()
	if r.Context().Err() != nil {
		return
	}
	ev, err := s.Recovery.Apply(v.Token)
	if err != nil {
		if errors.Is(err, recovery.ErrRollbackBackup) {
			s.backupFailed("Pre-restore backup", err)
			jsonError(w, "Restore stopped because the rollback copy could not be saved. Check free space and permissions.", http.StatusInsufficientStorage)
			return
		}
		jsonError(w, err.Error(), 409)
		return
	}
	s.importMu.Lock()
	if s.importTimer != nil {
		s.importTimer.Stop()
	}
	if s.verification != nil {
		s.verification.Stop()
	}
	s.importGeneration++
	s.importCheck = importCheck{}
	s.importMu.Unlock()
	s.ReinitClients()
	database.Record("recovery", "hold", "RSS paused after recovery", "Review the restored rules before resuming automation.", "/backups", true)
	s.startRecoveryCheck(ev.ID)
	jsonOK(w, ev)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	if _, ok := confirmRequest(w, r); !ok {
		return
	}
	s.Maintenance.Lock()
	defer s.Maintenance.Unlock()
	if err := database.SetSetting("recovery_hold", "0"); err != nil {
		jsonError(w, "Could not resume RSS.", 500)
		return
	}
	database.Record("recovery", "hold", "RSS resumed", "Rules will apply on the next poll.", "/rss", false)
	jsonOK(w, true)
}

func (s *Server) handleRecheck(w http.ResponseWriter, _ *http.Request) {
	s.Maintenance.RLock()
	defer s.Maintenance.RUnlock()
	res, err := database.DB.Exec(`UPDATE recovery_events SET status='checking',detail='Checking library links and Shoko matches'
		WHERE id=(SELECT MAX(id) FROM recovery_events) AND status<>'checking'`)
	if err != nil {
		jsonError(w, "Could not schedule checks.", 500)
		return
	}
	var id int64
	if n, _ := res.RowsAffected(); n != 1 || database.DB.QueryRow("SELECT MAX(id) FROM recovery_events").Scan(&id) != nil {
		jsonError(w, "No completed recovery to recheck.", 409)
		return
	}
	s.startRecoveryCheck(id)
	jsonOK(w, true)
}

// Report discrepancies for manual review. Neither this path nor the restore
// queues a Shoko import, submits a torrent, or mutates a media file.
func (s *Server) startRecoveryCheck(id int64) {
	s.recoveryChecks.Add(1)
	go func() {
		defer s.recoveryChecks.Done()
		s.Maintenance.RLock()
		defer s.Maintenance.RUnlock()
		var latest int64
		if database.DB.QueryRow("SELECT MAX(id) FROM recovery_events").Scan(&latest) != nil || latest != id {
			database.DB.Exec("UPDATE recovery_events SET status='warning',detail='Superseded by another recovery' WHERE id=?", id)
			return
		}
		health, err := s.linkRoots().CheckHealth()
		warnings := err != nil || len(health.Issues) > 0
		findings := "library findings"
		if len(health.Issues) == 1 {
			findings = "library finding"
		}
		detail := fmt.Sprintf("%d tracked links checked · %d %s", health.Checked, len(health.Issues), findings)
		if err != nil {
			detail = "Could not check the library"
		}
		client := s.Shoko.Load()
		if client == nil || !client.IsConfigured() {
			detail += " · Shoko not configured"
		} else if rows, err := s.review(client, true); err != nil {
			warnings = true
			detail += " · Shoko unavailable"
		} else {
			verified, issues := reviewCounts(rows)
			detail += fmt.Sprintf(" · %d Shoko matches verified · %d to review", verified, issues)
			warnings = warnings || issues > 0
		}
		status := "complete"
		if warnings {
			status = "warning"
		}
		if _, err := database.DB.Exec("UPDATE recovery_events SET status=?,detail=? WHERE id=?", status, detail, id); err != nil {
			log.Printf("record recovery check: %v", err)
		}
		database.Record("recovery", "review", "Recovery checks completed", detail, "/backups", warnings)
	}()
}
