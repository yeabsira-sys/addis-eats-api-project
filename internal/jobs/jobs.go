package jobs

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Task is a unit of background work. It receives a context that is detached from
// the originating HTTP request so work survives after the response is written.
type Task func(ctx context.Context)

// Metrics is a point-in-time snapshot of pool activity.
type Metrics struct {
	Workers   int   `json:"workers"`
	QueueSize int   `json:"queue_size"`
	Queued    int   `json:"queued"`
	Submitted int64 `json:"submitted"`
	Completed int64 `json:"completed"`
	Dropped   int64 `json:"dropped"`
	Panics    int64 `json:"panics"`
}

// Pool is a bounded worker pool. Submission is non-blocking: a full queue is
// reported to the caller and counted as dropped rather than stalling a request.
type Pool struct {
	logger *slog.Logger
	jobs   chan Task
	wg     sync.WaitGroup

	mu     sync.RWMutex
	closed bool

	submitted atomic.Int64
	completed atomic.Int64
	dropped   atomic.Int64
	panics    atomic.Int64
}

// New starts workers goroutines consuming from a queue of queueSize.
func New(workers, queueSize int, logger *slog.Logger) *Pool {
	if workers < 1 {
		workers = 1
	}
	if queueSize < 1 {
		queueSize = 1
	}
	if logger == nil {
		logger = slog.Default()
	}
	p := &Pool{
		logger: logger,
		jobs:   make(chan Task, queueSize),
	}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.worker()
	}
	return p
}

func (p *Pool) worker() {
	defer p.wg.Done()
	for task := range p.jobs {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					p.panics.Add(1)
					p.logger.Error("background task panic recovered", "err", rec)
				}
				p.completed.Add(1)
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			task(ctx)
		}()
	}
}

// Submit enqueues a task without blocking. It returns false if the pool is closed
// or the queue is full.
func (p *Pool) Submit(task Task) bool {
	if task == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		p.dropped.Add(1)
		return false
	}
	select {
	case p.jobs <- task:
		p.submitted.Add(1)
		return true
	default:
		p.dropped.Add(1)
		return false
	}
}

// Shutdown stops accepting tasks, drains the queue and waits for workers, or
// returns ctx.Err if the drain takes too long.
func (p *Pool) Shutdown(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.jobs)
	}
	p.mu.Unlock()

	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Metrics returns a snapshot of pool activity for the /v1/metrics endpoint.
func (p *Pool) Metrics() Metrics {
	return Metrics{
		Workers:   cap(p.jobs),
		QueueSize: cap(p.jobs),
		Queued:    len(p.jobs),
		Submitted: p.submitted.Load(),
		Completed: p.completed.Load(),
		Dropped:   p.dropped.Load(),
		Panics:    p.panics.Load(),
	}
}
