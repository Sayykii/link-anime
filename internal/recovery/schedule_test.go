package recovery

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"link-anime/internal/database"
)

func TestCalendarAndRetention(t *testing.T) {
	m := setup(t)
	zone, err := time.LoadLocation("Europe/Sofia")
	check(t, err)
	m.Location = zone
	now := time.Date(2026, 3, 28, 21, 0, 0, 0, zone)
	m.now = func() time.Time { return now }
	p := Policy{Mode: "daily", At: "03:00", Daily: 2, Weekly: 2, Safety: 2}
	check(t, m.SetPolicy(p))
	first, err := policy()
	check(t, err)
	if next := first.Next.In(zone); next.Hour() != 4 || next.Day() != 29 {
		t.Fatal("skipped local time", next)
	}
	if b, err := m.RunDue(); b != nil || err != nil {
		t.Fatal(b, err)
	}
	for _, kind := range []string{"manual", "migration", "rollback"} {
		_, err = m.Create(kind, "keep")
		check(t, err)
	}
	for i := 1; i <= 27; i++ {
		now = now.AddDate(0, 0, 1)
		b, err := m.RunDue()
		check(t, err)
		if b == nil {
			t.Fatal("missed backup", now)
		}
		if b, err = m.RunDue(); b != nil || err != nil {
			t.Fatal("repeat", b, err)
		}
	}
	for i := 0; i < 5; i++ {
		now = now.Add(time.Hour)
		_, err = m.Create("safety", "test")
		check(t, err)
	}
	info, err := m.Overview()
	check(t, err)
	kinds := map[string]int{}
	for _, b := range info.Backups {
		kinds[b.Kind]++
	}
	if kinds["manual"] != 1 || kinds["rollback"] != 1 || kinds["migration"] != 1 || kinds["scheduled"] != 4 || kinds["safety"] != 2 {
		t.Fatal(kinds)
	}
	p.Mode = "off"
	check(t, m.SetPolicy(p))
	now = now.AddDate(1, 0, 0)
	if b, err := m.RunDue(); b != nil || err != nil {
		t.Fatal("disabled", b, err)
	}
}

func TestSchedulesAndMissedRun(t *testing.T) {
	m := setup(t)
	m.Location = time.UTC
	now := time.Date(2026, 12, 19, 1, 1, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	p := Policy{Mode: "weekly", At: "13:37", Days: []int{1}, Daily: 7, Weekly: 4, Safety: 10}
	check(t, m.SetPolicy(p))
	next, err := policy()
	check(t, err)
	if next.Next.Weekday() != time.Monday || next.Next.Hour() != 13 || next.Next.Minute() != 37 {
		t.Fatal(next)
	}
	p.Days = []int{1, 5, 6}
	if m.SetPolicy(p) == nil {
		t.Fatal("weekly with several days accepted")
	}
	p.Mode = "custom"
	check(t, m.SetPolicy(p))
	next, err = policy()
	check(t, err)
	if next.Next.Weekday() != time.Saturday || next.Next.Day() != 19 {
		t.Fatal(next)
	}
	now = now.AddDate(0, 1, 0)
	restart := New(m.Dir, m.Version)
	restart.now = m.now
	restart.Location = m.Location
	check(t, restart.Init())
	b, err := restart.RunDue()
	check(t, err)
	if b == nil {
		t.Fatal("no catch-up")
	}
	if b, err = restart.RunDue(); b != nil || err != nil {
		t.Fatal("multiple catch-ups", b, err)
	}
	for _, v := range []string{"", "25:30", "01:60", "2:00", "03:15:00"} {
		p.At = v
		if m.SetPolicy(p) == nil {
			t.Fatal(v)
		}
	}
	p.At = "03:00"
	for _, days := range [][]int{nil, {1, 1}, {7}, {-1}} {
		p.Days = days
		if m.SetPolicy(p) == nil {
			t.Fatal(days)
		}
	}
}

func TestScheduledBackupOnceDuringRepeatedSofiaHour(t *testing.T) {
	m := setup(t)
	var err error
	m.Location, err = time.LoadLocation("Europe/Sofia")
	check(t, err)
	now := time.Date(2026, 10, 24, 23, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	check(t, m.SetPolicy(Policy{Mode: "daily", At: "03:00", Daily: 7, Weekly: 4, Safety: 12}))
	runs := 0
	for range 3 {
		now = now.Add(time.Hour)
		b, err := m.RunDue()
		check(t, err)
		if b != nil {
			runs++
		}
	}
	p, err := policy()
	check(t, err)
	if runs != 1 || p.Next == nil || p.Next.In(m.Location).Day() != 26 || p.Next.In(m.Location).Hour() != 3 {
		t.Fatal("expected one backup and the next day at 03:00", runs, p)
	}
}

func TestBackupFailureDoesNotUpgradeOrPrune(t *testing.T) {
	dir := t.TempDir()
	m := New(filepath.Join(dir, "unavailable"), "test")
	check(t, os.WriteFile(m.Dir, []byte("x"), 0600))
	check(t, database.Init(dir))
	_, err := database.DB.Exec("PRAGMA user_version=0; DROP TABLE recovery_events")
	check(t, err)
	database.Close()
	if err := database.InitWithBackup(dir, m.BeforeMigration); err == nil {
		t.Fatal("unprotected migration performed")
	}
	old, err := openSnapshot(filepath.Join(dir, "link-anime.db"))
	check(t, err)
	defer old.Close()
	var v int
	check(t, old.QueryRow("PRAGMA user_version").Scan(&v))
	if v != 0 {
		t.Fatal(v)
	}
	check(t, old.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='recovery_events'").Scan(&v))
	if v != 0 {
		t.Fatal("schema modified")
	}
}
