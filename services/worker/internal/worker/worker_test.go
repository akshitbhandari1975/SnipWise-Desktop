package worker_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/snipwise/worker/internal/worker"
)

// TestRunnerExecutesAndStops covers the supervisor's basic contract: run the
// job, then shut down cleanly when the context is canceled.
func TestRunnerExecutesAndStops(t *testing.T) {
	var runs atomic.Int32

	r := worker.NewRunner(nil, worker.Job{
		Name:     "probe",
		Interval: 5 * time.Millisecond,
		RunOnce:  true,
		Run: func(context.Context) error {
			runs.Add(1)
			return nil
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	r.Start(ctx)

	// Wait for the first run rather than sleeping a fixed interval, so the
	// test is not flaky on a loaded CI machine.
	waitFor(t, &runs, 1)

	cancel()
	r.Stop()

	before := runs.Load()
	time.Sleep(25 * time.Millisecond)
	if after := runs.Load(); after != before {
		t.Fatalf("job kept running after Stop: %d -> %d", before, after)
	}
}

// TestFailingJobDoesNotStopTheSupervisor is the reason Runner exists: one
// broken webhook must not take retention sweeps down with it.
func TestFailingJobDoesNotStopTheSupervisor(t *testing.T) {
	var runs atomic.Int32

	r := worker.NewRunner(nil, worker.Job{
		Name:     "flaky",
		Interval: 5 * time.Millisecond,
		RunOnce:  true,
		Run: func(context.Context) error {
			runs.Add(1)
			return errors.New("upstream is down")
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)

	// It keeps being retried rather than the runner giving up.
	waitFor(t, &runs, 3)
	cancel()
	r.Stop()
}

func TestRunOnceIsOptional(t *testing.T) {
	var runs atomic.Int32

	r := worker.NewRunner(nil, worker.Job{
		Name:     "poller",
		Interval: time.Hour, // would never fire in a test without RunOnce
		Run: func(context.Context) error {
			runs.Add(1)
			return nil
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	r.Start(ctx)
	time.Sleep(30 * time.Millisecond) // several intervals would have passed
	if got := runs.Load(); got != 0 {
		t.Fatalf("job ran %d times without RunOnce, want 0", got)
	}
	cancel()
	r.Stop()
}

// waitFor polls until fn reaches want, or fails the test.
func waitFor(t *testing.T, fn *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fn.Load() >= want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d runs, got %d", want, fn.Load())
}
