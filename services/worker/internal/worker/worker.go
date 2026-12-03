// Package worker holds background jobs that do not belong on a request path.
//
// Phase 0 scope is deliberately empty. The jobs this process will eventually
// own are: Stripe webhook reconciliation, retention sweeps that age out ops
// past a plan's window, device-token cleanup, and the email sends.
//
// Note on retention: a sweep deletes *ciphertext* segments. It cannot read
// them, so it must not attempt to filter by content, only by the server-side
// timestamp the control plane recorded. PROJECT.md §4.2.
package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Job is one unit of periodic work.
type Job struct {
	Name     string
	Interval time.Duration
	// RunOnce fires immediately on start, before the first tick. Jobs that
	// reconcile state that may have drifted while the process was down need
	// this; pure pollers do not.
	RunOnce bool
	Run     func(ctx context.Context) error
}

// Runner supervises a set of jobs.
//
// A failing job is logged and retried on the next tick rather than crashing
// the process. One broken webhook must not take retention sweeps offline with
// it.
type Runner struct {
	log  *slog.Logger
	jobs []Job

	mu   sync.Mutex
	stop context.CancelFunc
	done chan struct{}
}

// NewRunner builds a supervised runner.
func NewRunner(log *slog.Logger, jobs ...Job) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{log: log, jobs: jobs, done: make(chan struct{})}
}

// Start launches every job in its own goroutine.
func (r *Runner) Start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)

	r.mu.Lock()
	r.stop = cancel
	r.mu.Unlock()

	var wg sync.WaitGroup
	for _, job := range r.jobs {
		wg.Add(1)
		go func(j Job) {
			defer wg.Done()
			r.runJob(ctx, j)
		}(job)
	}

	go func() {
		wg.Wait()
		close(r.done)
	}()
}

// Stop cancels every job and waits for them to return.
func (r *Runner) Stop() {
	r.mu.Lock()
	stop := r.stop
	r.mu.Unlock()

	if stop != nil {
		stop()
	}
	<-r.done
}

func (r *Runner) runJob(ctx context.Context, j Job) {
	log := r.log.With(slog.String("job", j.Name))

	if j.RunOnce {
		r.attempt(ctx, log, j)
	}

	ticker := time.NewTicker(j.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info("job stopped")
			return
		case <-ticker.C:
			r.attempt(ctx, log, j)
		}
	}
}

func (r *Runner) attempt(ctx context.Context, log *slog.Logger, j Job) {
	start := time.Now()
	if err := j.Run(ctx); err != nil {
		if ctx.Err() != nil {
			return // shutting down; not a job failure
		}
		log.Error("job run failed", slog.Any("err", err), slog.Duration("took", time.Since(start)))
		return
	}
	log.Debug("job run complete", slog.Duration("took", time.Since(start)))
}
