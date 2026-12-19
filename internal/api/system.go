package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/rss"
	"link-anime/internal/scanner"
)

// Diagnostics are built from an allowlist, never by trying to redact a dump
// of settings, logs, task messages, upstream responses, or filenames.
type healthReport struct {
	Version  string          `json:"version"`
	Uptime   int64           `json:"uptime"`
	Checked  time.Time       `json:"checked"`
	Shoko    serviceReport   `json:"shoko"`
	Qbit     serviceReport   `json:"qbit"`
	Database databaseReport  `json:"database"`
	Storage  []storageReport `json:"storage"`
	RSS      feedReport      `json:"rss"`
	Backups  backupReport    `json:"backups"`
}
type serviceReport struct {
	Status  string `json:"status"`
	Latency int64  `json:"latency"`
}
type databaseReport struct {
	Status string `json:"status"`
	Bytes  int64  `json:"bytes"`
	Schema int    `json:"schema"`
}
type storageReport struct {
	Kind    string     `json:"kind"`
	Status  string     `json:"status"`
	Free    uint64     `json:"free"`
	Total   uint64     `json:"total"`
	Indexed *time.Time `json:"indexed,omitempty"`
}
type feedReport struct {
	Status    string     `json:"status"`
	Paused    bool       `json:"paused"`
	Enabled   int        `json:"enabled"`
	Rules     int        `json:"rules"`
	LastCheck *time.Time `json:"lastCheck,omitempty"`
}
type backupReport struct {
	Status string     `json:"status"`
	Count  int        `json:"count"`
	Latest *time.Time `json:"latest,omitempty"`
	Next   *time.Time `json:"next,omitempty"`
}

func feedHealth() feedReport {
	result := feedReport{Status: "unavailable"}
	hold, err := database.GetSetting("recovery_hold")
	if err != nil {
		return result
	}
	result.Paused = hold == "1"
	rules, err := rss.ListRules()
	if err != nil {
		return result
	}
	result.Rules = len(rules)
	waiting, late := false, false
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		result.Enabled++
		if rule.LastCheck == nil {
			waiting = true
			continue
		}
		if time.Since(*rule.LastCheck) > 30*time.Minute {
			late = true
		}
		if result.LastCheck == nil || rule.LastCheck.After(*result.LastCheck) {
			result.LastCheck = rule.LastCheck
		}
	}
	switch {
	case result.Paused:
		result.Status = "paused"
	case result.Enabled == 0:
		result.Status = "idle"
	case late:
		result.Status = "overdue"
	case waiting:
		result.Status = "waiting"
	default:
		result.Status = "ok"
	}
	return result
}

func (s *Server) backupHealth() backupReport {
	result := backupReport{Status: "unavailable"}
	if s.Recovery == nil {
		return result
	}
	info, err := s.Recovery.Overview()
	if err != nil {
		return result
	}
	result.Next = info.Policy.Next
	result.Status = "empty"
	var failed bool
	err = database.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM activity WHERE kind='recovery' AND ref='backup' AND attention=1)").Scan(&failed)
	problem := err != nil || failed || info.Problem != ""
	for _, b := range info.Backups {
		if b.Problem != "" {
			problem = true
			continue
		}
		result.Count++
		if result.Latest == nil {
			result.Latest = &b.Created
		}
	}
	if result.Count > 0 {
		result.Status = "ok"
	}
	if problem {
		result.Status = "warning"
	}
	return result
}

func (s *Server) storageHealth(kind string, root string) storageReport {
	v := storageReport{Kind: kind, Status: "unavailable"}
	if kind != "data" && kind != "backups" {
		k := scanner.Kind(kind)
		if snapshot := s.libraryIndex().Last(k, root); snapshot != nil {
			v.Indexed = &snapshot.Checked
		}
		if err := s.libraryIndex().Check(k, root); err != nil {
			if errors.Is(err, scanner.ErrReplaced) {
				v.Status = "changed"
			}
			return v
		}
	}
	var stat syscall.Statfs_t
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() || syscall.Statfs(root, &stat) != nil {
		return v
	}
	v.Total = stat.Blocks * uint64(stat.Bsize)
	v.Free = stat.Bavail * uint64(stat.Bsize)
	v.Status = "ok"
	if v.Total > 0 && v.Free < v.Total/20 {
		v.Status = "low"
	}
	return v
}

func databaseHealth(ctx context.Context, dataDir string) databaseReport {
	status := databaseReport{Status: "unavailable", Schema: database.SchemaVersion}
	st, err := os.Stat(filepath.Join(dataDir, "link-anime.db"))
	if err != nil {
		return status
	}
	status.Bytes = st.Size()
	var result string
	if database.DB.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result) == nil && result == "ok" {
		status.Status = "ok"
	}
	return status
}

type serviceProbe interface{ Probe(context.Context) error }

func measure(ctx context.Context, c serviceProbe) <-chan serviceReport {
	ch := make(chan serviceReport, 1)
	go func() {
		start := time.Now()
		result := serviceReport{Status: "ok"}
		if err := c.Probe(ctx); err != nil {
			result.Status = "unavailable"
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				result.Status = "timeout"
			}
		}
		result.Latency = time.Since(start).Milliseconds()
		ch <- result
	}()
	return ch
}

func waitForProbe(ctx context.Context, ch <-chan serviceReport) serviceReport {
	if ch == nil {
		return serviceReport{Status: "unconfigured"}
	}
	select {
	case v := <-ch:
		return v
	default:
	}
	select {
	case v := <-ch:
		return v
	case <-ctx.Done():
		return serviceReport{Status: "timeout"}
	}
}

var releaseName = regexp.MustCompile(`^(development|[0-9a-f]{7,40}|v?[0-9]+\.[0-9]+(\.[0-9]+)?)$`)

func (s *Server) systemReport(r *http.Request) healthReport {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var shoko, qbit <-chan serviceReport
	if c := s.Shoko.Load(); c != nil {
		shoko = measure(ctx, c)
	}
	if c := s.Qbit.Load(); c != nil {
		qbit = measure(ctx, c)
	}
	result := healthReport{Version: s.Config.Version, Checked: time.Now().UTC()}
	if !s.started.IsZero() {
		result.Uptime = int64(time.Since(s.started).Seconds())
	}
	if !releaseName.MatchString(result.Version) {
		result.Version = "custom"
	}
	result.Database = databaseHealth(ctx, s.Config.DataDir)
	result.RSS = feedHealth()
	result.Backups = s.backupHealth()
	for _, k := range []scanner.Kind{scanner.Shows, scanner.Movies, scanner.Downloads} {
		result.Storage = append(result.Storage, s.storageHealth(string(k), s.storageRoot(k)))
	}
	result.Storage = append(result.Storage, s.storageHealth("data", s.Config.DataDir))
	if s.Recovery != nil {
		result.Storage = append(result.Storage, s.storageHealth("backups", s.Recovery.Dir))
	}
	result.Shoko = waitForProbe(ctx, shoko)
	result.Qbit = waitForProbe(ctx, qbit)
	return result
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	report := s.systemReport(r)
	if r.URL.Path == "/api/system/diagnostics" {
		w.Header().Set("Content-Disposition", `attachment; filename="link-anime-diagnostics.json"`)
	}
	jsonOK(w, report)
}
