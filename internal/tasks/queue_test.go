package tasks

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"link-anime/internal/statefile"
)

func TestQueueCancellationDedupRetryAndRestart(t *testing.T) {
	dir := t.TempDir()
	started := make(chan Task, 4)
	completed := make(chan Task, 4)
	run := func(ctx context.Context, t Task, p Progress) (Outcome, error) {
		p("Reading", 2, 4)
		started <- t
		if t.Kind == "scan" {
			<-ctx.Done()
			return Outcome{}, ctx.Err()
		}
		return Outcome{Message: "ok"}, nil
	}
	q := New(dir, run, func(t Task) {
		if t.Status == Completed || t.Status == Cancelled {
			completed <- t
		}
	})
	scan, err := q.Submit(Request{Kind: "scan"}, false)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if got := q.List()[0]; got.ID != scan.ID || got.Done != 2 || got.Total != 4 || !got.Cancellable {
		t.Fatal(got)
	}
	again, err := q.Submit(scan.Request, true)
	if err != nil || again.ID != scan.ID {
		t.Fatal("duplicate job", err)
	}
	queued, err := q.Submit(Request{Kind: "backup"}, false)
	if err != nil || queued.Status != Queued {
		t.Fatal(queued, err)
	}
	if _, err := q.Cancel(queued.ID); err != nil {
		t.Fatal(err)
	}
	if got := <-completed; got.ID != queued.ID || !got.Retryable {
		t.Fatal(got)
	}
	retry, err := q.Retry(queued.ID)
	if err != nil || retry.ID == queued.ID {
		t.Fatal(retry, err)
	}
	if _, err := q.Cancel(scan.ID); err != nil {
		t.Fatal(err)
	}
	if got := <-completed; got.ID != scan.ID || got.Status != Cancelled {
		t.Fatal(got)
	}
	if got := <-started; got.ID != retry.ID || got.Cancellable {
		t.Fatal(got)
	}
	if got := <-completed; got.ID != retry.ID || got.Message != "ok" || got.Retryable {
		t.Fatal(got)
	}
	q.Close()
	reopened := New(dir, run, nil)
	defer reopened.Close()
	history := reopened.List()
	if len(history) != 3 || history[0].Status != Completed || history[1].Status != Cancelled || history[2].Started == nil {
		t.Fatal(history)
	}
	if _, err := reopened.Retry(retry.ID); err == nil {
		t.Fatal("successful task replayed")
	}
}

func TestInterruptedTasksDoNotRunOnRestart(t *testing.T) {
	dir := t.TempDir()
	original := []Task{{Request: Request{Kind: "backup"}, ID: "a", Status: Running, Created: time.Now()}, {Request: Request{Kind: "sync"}, ID: "b", Status: Queued}}
	if err := statefile.Replace(filepath.Join(dir, "tasks.json"), original); err != nil {
		t.Fatal(err)
	}
	q := New(dir, func(context.Context, Task, Progress) (Outcome, error) {
		t.Error("automatic replay")
		return Outcome{}, errors.New("unexpected")
	}, nil)
	defer q.Close()
	for _, v := range q.List() {
		if v.Status != Failed || !v.Retryable || v.Finished == nil {
			t.Fatal(v)
		}
	}
	for _, r := range []Request{{Kind: "restore"}, {Kind: "verify", Target: "../example"}, {Kind: "backup", Target: "extra"}} {
		if _, err := q.Submit(r, false); err == nil {
			t.Fatal(r)
		}
	}
}

func TestWorkerSurvivesFailureAndRetainsManualHistory(t *testing.T) {
	finished := make(chan Task, 1)
	run := func(_ context.Context, task Task, _ Progress) (Outcome, error) {
		if task.Kind == "sync" {
			panic("private upstream error")
		}
		return Outcome{Message: "ok"}, nil
	}
	q := New("", run, func(task Task) {
		if !task.active() {
			finished <- task
		}
	})
	defer q.Close()
	submit := func(kind string, automatic bool) Task {
		t.Helper()
		if _, err := q.Submit(Request{Kind: kind}, automatic); err != nil {
			t.Fatal(err)
		}
		select {
		case result := <-finished:
			return result
		case <-time.After(2 * time.Second):
			t.Fatal("worker stopped")
		}
		return Task{}
	}
	failed := submit("sync", false)
	if failed.Status != Failed || !failed.Retryable || failed.Message == "" || strings.Contains(failed.Message, "private") {
		t.Fatal(failed)
	}
	for range historyLimit + 1 {
		if result := submit("scan", true); result.Status != Completed {
			t.Fatal(result)
		}
	}
	if history := q.List(); len(history) != 2 || history[1].ID != failed.ID {
		t.Fatal("automatic checks displaced manual history")
	}
	for range historyLimit + 1 {
		submit("backup", false)
	}
	if history := q.List(); len(history) != historyLimit || history[len(history)-1].Kind != "backup" {
		t.Fatal("unbounded task history")
	}
}

func TestRunningBackupCannotBeCancelledOrDuplicated(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	q := New("", func(context.Context, Task, Progress) (Outcome, error) {
		close(started)
		<-release
		return Outcome{}, nil
	}, nil)
	defer q.Close()
	defer close(release)
	task, err := q.Submit(Request{Kind: "backup"}, false)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := q.Cancel(task.ID); err == nil {
		t.Fatal("cancelled a running backup")
	}
	again, err := q.Submit(task.Request, false)
	if err != nil || again.ID != task.ID || again.Status != Running || again.Cancellable {
		t.Fatal(again, err)
	}
}
