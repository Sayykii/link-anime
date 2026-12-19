package recovery

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
	_ "time/tzdata"

	"link-anime/internal/database"
)

// The manager owns the archive directory. Database changes and integrations
// are additionally quiesced by the server while a restore is committed.
type Manager struct {
	Dir, Version string
	Location     *time.Location
	mu           sync.Mutex
	now          func() time.Time
	pending      *prepared
	retry        time.Time
}

func New(dir, version string) *Manager {
	if version == "" {
		version = "development"
	}
	if abs, err := filepath.Abs(dir); err == nil && dir != "" {
		dir = abs
	}
	return &Manager{Dir: dir, Version: version, Location: time.Local, now: time.Now}
}

func (m *Manager) BeforeMigration(schema int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	previous, _ := database.GetSetting("recovery_version")
	if previous == "" {
		previous = "pre-4.6"
	}
	_, err := m.snapshot("migration", "Before database upgrade", previous, schema, nil)
	return err
}

type Policy struct {
	Mode   string     `json:"mode"`
	At     string     `json:"at"`
	Days   []int      `json:"days"` // Sunday is zero. Weekly uses a single day.
	Daily  int        `json:"daily"`
	Weekly int        `json:"weekly"`
	Safety int        `json:"safety"`
	Next   *time.Time `json:"next,omitempty"`
}

func (p Policy) valid() bool {
	if _, err := time.Parse("15:04", p.At); err != nil || len(p.At) != 5 {
		return false
	}
	if p.Daily < 1 || p.Daily > 365 || p.Weekly < 0 || p.Weekly > 104 || p.Safety < 1 || p.Safety > 100 || len(p.Days) > 7 {
		return false
	}
	for i, day := range p.Days {
		if day < 0 || day > 6 || slices.Contains(p.Days[:i], day) {
			return false
		}
	}
	switch p.Mode {
	case "off", "daily":
		return true
	case "weekly":
		return len(p.Days) == 1
	case "custom":
		return len(p.Days) > 0
	}
	return false
}

// Walk calendar dates instead of adding 24 hours. If a local time is
// skipped during spring daylight saving, take the snapshot that morning
// at the next valid hour. Never run twice on a repeated autumn hour.
func (p *Policy) following(now time.Time, zone *time.Location) {
	p.Next = nil
	if p.Mode == "off" {
		return
	}
	clock, _ := time.Parse("15:04", p.At)
	today := now.In(zone)
	for i := 0; i <= 7; i++ {
		day := today.AddDate(0, 0, i)
		if p.Mode != "daily" && !slices.Contains(p.Days, int(day.Weekday())) {
			continue
		}
		due := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, zone)
		if due.Hour() < clock.Hour() {
			due = due.Add(time.Hour)
		}
		if due.After(now) {
			p.Next = &due
			return
		}
	}
}

func policy() (Policy, error) {
	raw, err := database.GetSetting("recovery_schedule")
	var p Policy
	if err != nil {
		return p, err
	}
	if raw == "" {
		return Policy{Mode: "daily", At: "03:00", Days: []int{}, Daily: 7, Weekly: 4, Safety: 12}, nil
	}
	if json.Unmarshal([]byte(raw), &p) != nil || !p.valid() {
		return p, errors.New("invalid saved schedule")
	}
	return p, nil
}

func (m *Manager) save(p Policy) error {
	if p.Days == nil {
		p.Days = []int{}
	}
	p.following(m.now(), m.Location)
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return database.SetSetting("recovery_schedule", string(data))
}

func (m *Manager) SetPolicy(p Policy) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !p.valid() {
		return errors.New("choose a valid time, days and retention limits")
	}
	if err := m.save(p); err != nil {
		return err
	}
	m.retry = time.Time{}
	return nil
}

func (m *Manager) Init() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := database.SetSetting("recovery_version", m.Version); err != nil {
		return err
	}
	if _, err := database.DB.Exec("UPDATE recovery_events SET status='warning', detail='Checks were interrupted. Run checks again.' WHERE status='checking'"); err != nil {
		return err
	}
	p, err := policy()
	if err != nil {
		return err
	}
	if p.Mode != "off" && p.Next == nil {
		return m.save(p)
	}
	return nil
}

type Progress func(stage string, done, total int)

func (p Progress) report(stage string, done, total int) {
	if p != nil {
		p(stage, done, total)
	}
}
func (m *Manager) Create(kind, reason string) (Backup, error) {
	return m.CreateWithProgress(kind, reason, nil)
}
func (m *Manager) CreateWithProgress(kind, reason string, publish Progress) (Backup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.snapshot(kind, reason, m.Version, database.SchemaVersion, publish)
	if err != nil || kind != "safety" {
		return b, err
	}
	p, err := policy()
	if err != nil {
		return b, err
	}
	return b, m.prune(p, kind, b.ID)
}

// Avoid taking the application's exclusive maintenance lock on idle ticks.
func (m *Manager) Due() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if now.Before(m.retry) {
		return false
	}
	p, err := policy()
	return err != nil || p.Mode != "off" && p.Next != nil && !now.Before(*p.Next)
}

// RunDue runs at most once for a missed time, even after a long downtime.
// Persist the next run before pruning and retry failed writes at most hourly.
func (m *Manager) RunDue() (*Backup, error) {
	return m.RunDueWithProgress(nil)
}
func (m *Manager) RunDueWithProgress(publish Progress) (*Backup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if now.Before(m.retry) {
		return nil, nil
	}
	p, err := policy()
	if err != nil {
		m.retry = now.Add(time.Hour)
		return nil, err
	}
	if p.Mode == "off" || p.Next == nil || now.Before(*p.Next) {
		return nil, nil
	}
	b, err := m.snapshot("scheduled", "Scheduled backup", m.Version, database.SchemaVersion, publish)
	if err == nil {
		err = m.save(p)
	}
	if err != nil {
		m.retry = now.Add(time.Hour)
		return nil, err
	}
	m.retry = time.Time{}
	return &b, m.prune(p, "scheduled", b.ID)
}

// Only rotate the category just backed up, after a verified success. Keep
// manual, migration and pre-restore snapshots until explicitly removed.
func (m *Manager) prune(p Policy, kind, latest string) error {
	backups, err := m.list()
	if err != nil {
		return err
	}
	if kind != "scheduled" && kind != "safety" {
		return errors.New("unsupported retention category")
	}
	seen := map[string]bool{}
	weeks := 0
	n := 0
	for _, b := range backups {
		if b.Kind != kind || b.Problem != "" {
			continue
		}
		n++
		if kind == "scheduled" {
			year, week := b.Created.In(m.Location).ISOWeek()
			key := fmt.Sprintf("%d-%d", year, week)
			if n <= p.Daily {
				seen[key] = true
				continue
			}
			if !seen[key] && weeks < p.Weekly {
				weeks++
				seen[key] = true
				continue
			}
		} else if n <= p.Safety {
			continue
		}
		if b.ID != latest {
			if err := os.Remove(m.filename(b.ID)); err != nil {
				return fmt.Errorf("could not clean up expired backup: %w", err)
			}
		}
	}
	return nil
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !validID(id) {
		return os.ErrNotExist
	}
	f, err := m.open(id)
	if err != nil {
		return err
	}
	f.Close()
	if m.pending != nil && m.pending.localID == id {
		m.discard()
	}
	return os.Remove(m.filename(id))
}

func (m *Manager) Download(id string) (*os.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, err := m.open(id)
	if err != nil {
		return nil, err
	}
	b, err := readArchive(f, io.Discard)
	if err != nil || b.ID != id {
		f.Close()
		return nil, errors.New("could not verify the selected archive")
	}
	return f, nil
}

type Event struct {
	ID       int64  `json:"id"`
	Created  string `json:"created"`
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	SafetyID string `json:"safetyId"`
	Status   string `json:"status"`
	Detail   string `json:"detail"`
}

type Overview struct {
	Backups []Backup `json:"backups"`
	Events  []Event  `json:"events"`
	Policy  Policy   `json:"policy"`
	Version string   `json:"version"`
	Schema  int      `json:"schema"`
	Dir     string   `json:"directory"`
	Zone    string   `json:"zone"`
	Paused  bool     `json:"paused"`
	Problem string   `json:"problem,omitempty"`
}

func (m *Manager) Overview() (Overview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := Overview{Version: m.Version, Schema: database.SchemaVersion, Dir: m.Dir, Zone: m.Location.String(), Events: []Event{}}
	var err error
	if o.Backups, err = m.list(); err != nil {
		o.Backups = []Backup{}
		o.Problem = "Cannot read the backup directory. Check its mount and permissions."
	}
	if o.Policy, err = policy(); err != nil {
		return o, err
	}
	if m.retry.After(m.now()) && o.Policy.Mode != "off" {
		next := m.retry
		o.Policy.Next = &next
		if o.Problem == "" {
			o.Problem = "The last scheduled backup failed. Check free space and permissions before the next retry."
		}
	}
	v, err := database.GetSetting("recovery_hold")
	if err != nil {
		return o, err
	}
	o.Paused = v == "1"
	rows, err := database.DB.Query("SELECT id,created,kind,source,safety_id,status,detail FROM recovery_events ORDER BY id DESC LIMIT 50")
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.ID, &ev.Created, &ev.Kind, &ev.Source, &ev.SafetyID, &ev.Status, &ev.Detail); err != nil {
			return o, err
		}
		o.Events = append(o.Events, ev)
	}
	return o, rows.Err()
}
