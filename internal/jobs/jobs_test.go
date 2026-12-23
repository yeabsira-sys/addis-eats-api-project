package jobs

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestPoolRunsTasks(t *testing.T) {
	p := New(2, 8, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var ran atomic.Int32
	for i := 0; i < 4; i++ {
		if !p.Submit(func(ctx context.Context) { ran.Add(1) }) {
			t.Fatal("submit unexpectedly refused")
		}
	}
	deadline := time.Now().Add(time.Second)
	for ran.Load() != 4 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if ran.Load() != 4 {
		t.Fatalf("got %d tasks run, want 4", ran.Load())
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	m := p.Metrics()
	if m.Submitted != 4 || m.Completed != 4 {
		t.Fatalf("unexpected metrics: %+v", m)
	}
}

func TestPoolDropsWhenFullAndRecoversPanic(t *testing.T) {
	p := New(1, 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
	release := make(chan struct{})
	started := make(chan struct{})
	if !p.Submit(func(ctx context.Context) { close(started); <-release }) {
		t.Fatal("first submit refused")
	}
	<-started // worker is now busy and the queue is empty
	if !p.Submit(func(ctx context.Context) { panic("boom") }) {
		t.Fatal("second submit refused")
	}
	// Queue is now full (worker busy + 1 queued).
	if p.Submit(func(ctx context.Context) {}) {
		t.Fatal("third submit should have been dropped")
	}
	close(release)
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	m := p.Metrics()
	if m.Dropped != 1 || m.Panics != 1 {
		t.Fatalf("unexpected metrics: %+v", m)
	}
}
