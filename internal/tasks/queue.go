// Package tasks runs a bounded maintenance queue independent of HTTP requests.
// Progress is in memory. Persist only state transitions, outside app backups.
package tasks

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"link-anime/internal/statefile"
)

const (
	Queued       = "queued"
	Running      = "running"
	Completed    = "completed"
	Failed       = "failed"
	Cancelled    = "cancelled"
	historyLimit = 60
	queueLimit   = 16
)

type Request struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
}
type Task struct {
	Request
	ID          string     `json:"id"`
	Automatic   bool       `json:"automatic,omitempty"`
	Status      string     `json:"status"`
	Created     time.Time  `json:"created"`
	Started     *time.Time `json:"started,omitempty"`
	Finished    *time.Time `json:"finished,omitempty"`
	Stage       string     `json:"stage"`
	Done        int        `json:"done"`
	Total       int        `json:"total"`
	Message     string     `json:"message,omitempty"`
	BackupID    string     `json:"backupId,omitempty"`
	Cancellable bool       `json:"cancellable"`
	Retryable   bool       `json:"retryable"`
}

func (t Task) active() bool { return t.Status == Running || t.Status == Queued }

// Only explicit user operations with no destructive effects are replayable.
func (r Request) Allowed() bool {
	if r.Kind == "verify" {
		id, err := uuid.Parse(r.Target)
		return err == nil && id.String() == r.Target && id != uuid.Nil
	}
	return r.Target == "" && slices.Contains([]string{"scan", "rescan", "sync", "backup", "integrity"}, r.Kind)
}

type Progress func(stage string, done, total int)
type Outcome struct{ Message, BackupID string }
type Runner func(context.Context, Task, Progress) (Outcome, error)

type Queue struct {
	mu      sync.Mutex
	items   []*Task
	path    string
	run     Runner
	notify  func(Task)
	wake    chan struct{}
	stopped chan struct{}
	closing bool
	cancel  context.CancelFunc
}

func New(dataDir string, run Runner, notify func(Task)) *Queue {
	q := &Queue{run: run, notify: notify, wake: make(chan struct{}, 1), stopped: make(chan struct{}), items: []*Task{}}
	if dataDir != "" {
		q.path = filepath.Join(dataDir, "tasks.json")
		var history []Task
		if statefile.Read(q.path, &history) == nil {
			interrupted := false
			for _, t := range history {
				if t.active() {
					t.finish(Failed, "Server restarted before completion. Check the result before retrying.")
					interrupted = true
				}
				q.items = append(q.items, &t)
			}
			if interrupted {
				q.save()
			}
		}
	}
	go q.work()
	return q
}

func (q *Queue) List() []Task {
	q.mu.Lock()
	defer q.mu.Unlock()
	list := make([]Task, 0, len(q.items))
	for _, t := range q.items {
		list = append(list, *t)
	}
	return list
}

func (q *Queue) find(id string) *Task {
	for _, t := range q.items {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (q *Queue) Submit(req Request, automatic bool) (Task, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !req.Allowed() {
		return Task{}, errors.New("choose a supported task")
	}
	if q.closing {
		return Task{}, errors.New("server is stopping")
	}
	active := 0
	for _, t := range q.items {
		if !t.active() {
			continue
		}
		active++
		if t.Request == req {
			return *t, nil
		}
	}
	if active >= queueLimit {
		return Task{}, errors.New("task queue is full")
	}
	t := &Task{ID: uuid.NewString(), Request: req, Automatic: automatic, Status: Queued, Stage: "Waiting", Created: time.Now().UTC(), Cancellable: true}
	q.items = append([]*Task{t}, q.items...)
	q.changed(t)
	q.signal()
	return *t, nil
}

func (q *Queue) Retry(id string) (Task, error) {
	q.mu.Lock()
	t := q.find(id)
	if t == nil || !t.Retryable {
		q.mu.Unlock()
		return Task{}, errors.New("this task cannot be retried")
	}
	req := t.Request
	q.mu.Unlock()
	return q.Submit(req, false)
}

func (q *Queue) Cancel(id string) (Task, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	t := q.find(id)
	if t == nil || !t.Cancellable || !t.active() {
		return Task{}, errors.New("this task cannot be cancelled")
	}
	if t.Status == Queued {
		t.finish(Cancelled, "Cancelled before starting.")
	} else {
		t.Stage = "Cancelling"
		t.Cancellable = false
		q.cancel()
	}
	q.changed(t)
	return *t, nil
}

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue) Close() {
	q.mu.Lock()
	q.closing = true
	for _, t := range q.items {
		if t.Status == Queued {
			t.finish(Failed, "Server stopped before this task started.")
		}
		if t.Status == Running && t.Cancellable {
			q.cancel()
		}
	}
	q.save()
	q.signal()
	q.mu.Unlock()
	<-q.stopped
}

func (q *Queue) save() {
	if q.path != "" {
		if err := statefile.Replace(q.path, q.items); err != nil {
			log.Printf("Saving task history: %v", err)
		}
	}
}

func (q *Queue) changed(t *Task) {
	// Keep the most recent automatic scan so quiet periodic scans cannot
	// push manual operations out of history.
	completed := 0
	q.items = slices.DeleteFunc(q.items, func(other *Task) bool {
		if other.active() {
			return false
		}
		if t.Automatic && !t.active() && other != t && other.Automatic && other.Kind == t.Kind && other.Status == t.Status {
			return true
		}
		completed++
		return completed > historyLimit
	})
	q.save()
	if q.notify != nil {
		q.notify(*t)
	}
}

func (t *Task) start() {
	now := time.Now().UTC()
	t.Started = &now
	t.Status = Running
	t.Stage = "Starting"
	t.Cancellable = t.Kind == "scan" || t.Kind == "rescan" || t.Kind == "sync"
}

func (t *Task) finish(status, message string) {
	now := time.Now().UTC()
	t.Finished = &now
	t.Status = status
	t.Message = message
	t.Cancellable = false
	t.Retryable = (status == Failed || status == Cancelled) && t.Request.Allowed()
}

func (q *Queue) report(t *Task) Progress {
	return func(stage string, done, total int) {
		q.mu.Lock()
		defer q.mu.Unlock()
		if t.Status == Running && t.Stage != "Cancelling" {
			t.Stage, t.Done, t.Total = stage, done, total
		}
	}
}

func (q *Queue) complete(t *Task, out Outcome, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch {
	case errors.Is(err, context.Canceled):
		t.finish(Cancelled, "Stopped. Previously completed steps are kept.")
	case err != nil:
		t.finish(Failed, err.Error())
	default:
		t.BackupID = out.BackupID
		t.finish(Completed, out.Message)
	}
	q.changed(t)
}

// Observe work already protected by the recovery manager. Never requeue a
// safety operation or allow a snapshot to be cancelled partway through.
func (q *Queue) Observe(kind string) (Progress, func(string, error)) {
	if q == nil {
		return func(string, int, int) {}, func(string, error) {}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	t := &Task{ID: uuid.NewString(), Request: Request{Kind: kind}, Created: time.Now().UTC(), Automatic: true}
	t.start()
	t.Cancellable = false
	q.items = append([]*Task{t}, q.items...)
	q.changed(t)
	return q.report(t), func(message string, err error) { q.complete(t, Outcome{Message: message}, err) }
}

// A panic in a background runner must not take down unrelated transfers
// or copy an upstream error (potentially containing credentials) to disk.
func (q *Queue) execute(ctx context.Context, task Task, progress Progress) (out Outcome, err error) {
	defer func() {
		if recover() != nil {
			log.Printf("Unexpected failure in %s task %s", task.Kind, task.ID)
			err = errors.New("Task stopped unexpectedly. Check the result before retrying.")
		}
	}()
	return q.run(ctx, task, progress)
}

func (q *Queue) work() {
	defer close(q.stopped)
	for {
		q.mu.Lock()
		if q.closing {
			q.mu.Unlock()
			return
		}
		var job *Task
		for i := len(q.items) - 1; i >= 0; i-- {
			if q.items[i].Status == Queued {
				job = q.items[i]
				break
			}
		}
		if job == nil {
			q.mu.Unlock()
			<-q.wake
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		q.cancel = cancel
		job.start()
		q.changed(job)
		task := *job
		q.mu.Unlock()

		out, err := q.execute(ctx, task, q.report(job))
		cancel()
		q.complete(job, out, err)
	}
}
