package core

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestScheduler_RegisterAndSnapshot(t *testing.T) {
	s := NewScheduler(time.UTC, zap.NewNop())

	var ran bool
	if err := s.Register("test-job", "*/1 * * * * *", func() { ran = true }); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	snap := s.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 job, got %d", len(snap))
	}
	if snap[0].Name != "test-job" {
		t.Errorf("wrong name: %q", snap[0].Name)
	}
	if snap[0].Spec != "*/1 * * * * *" {
		t.Errorf("wrong spec: %q", snap[0].Spec)
	}
	if snap[0].NextRun.IsZero() {
		t.Error("NextRun should be set")
	}

	// ran should not fire until Start().
	if ran {
		t.Error("job ran before Start()")
	}
}

func TestScheduler_StartFiresJob(t *testing.T) {
	s := NewScheduler(time.UTC, zap.NewNop())
	count := 0
	// Fire as fast as possible for the test (every second).
	if err := s.Register("counter", "* * * * * *", func() { count++ }); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	s.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.Stop(ctx)
	}()

	// Wait long enough for at least one tick.
	time.Sleep(1500 * time.Millisecond)

	if count == 0 {
		t.Fatal("job should have fired at least once")
	}
}

func TestScheduler_RegisterInvalidSpec(t *testing.T) {
	s := NewScheduler(time.UTC, zap.NewNop())
	err := s.Register("bad", "not a cron spec", func() {})
	if err == nil {
		t.Fatal("expected error on invalid spec")
	}
}

func TestScheduler_RegisterOverwrites(t *testing.T) {
	s := NewScheduler(time.UTC, zap.NewNop())

	if err := s.Register("dup", "0 0 * * * *", func() {}); err != nil {
		t.Fatalf("first register failed: %v", err)
	}
	if err := s.Register("dup", "*/5 * * * * *", func() {}); err != nil {
		t.Fatalf("overwrite register failed: %v", err)
	}

	snap := s.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("overwrite should not duplicate entry, got %d", len(snap))
	}
	if snap[0].Spec != "*/5 * * * * *" {
		t.Errorf("expected overwritten spec, got %q", snap[0].Spec)
	}
}

func TestScheduler_JobNames(t *testing.T) {
	s := NewScheduler(time.UTC, zap.NewNop())
	_ = s.Register("zeta", "0 0 * * * *", func() {})
	_ = s.Register("alpha", "0 0 * * * *", func() {})
	_ = s.Register("mu", "0 0 * * * *", func() {})

	names := s.JobNames()
	want := []string{"alpha", "mu", "zeta"}
	if len(names) != len(want) {
		t.Fatalf("expected %d names, got %d", len(want), len(names))
	}
	for i, n := range want {
		if names[i] != n {
			t.Errorf("name[%d]: want %q, got %q", i, n, names[i])
		}
	}
}

func TestScheduler_NilTimezoneFallsBackUTC(t *testing.T) {
	s := NewScheduler(nil, nil)
	if s == nil {
		t.Fatal("scheduler should not be nil even with nil timezone")
	}
	// Just verify we can register; the actual timezone fallback is implicit.
	if err := s.Register("x", "0 0 * * * *", func() {}); err != nil {
		t.Errorf("register should work with UTC fallback: %v", err)
	}
}

func TestScheduler_StopHonorsContext(t *testing.T) {
	s := NewScheduler(time.UTC, zap.NewNop())
	block := make(chan struct{})
	_ = s.Register("blocker", "*/1 * * * * *", func() {
		<-block // never returns during test
	})
	s.Start()

	// Wait for the first tick to enter the blocking function.
	time.Sleep(1100 * time.Millisecond)

	// Now stop with a short context — should time out because the job
	// is still blocked.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := s.Stop(ctx)
	if err == nil {
		t.Fatal("expected context timeout error")
	}

	// Unblock and clean up.
	close(block)
	// Give it a moment to finish, then stop cleanly with longer timeout.
	time.Sleep(100 * time.Millisecond)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	_ = s.Stop(ctx2)
}

func TestScheduler_NoOverlap(t *testing.T) {
	s := NewScheduler(time.UTC, zap.NewNop())
	var running atomic.Int32
	var overlaps atomic.Int32
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var releaseOnce sync.Once

	if err := s.Register("slow", "* * * * * *", func() {
		if running.Add(1) > 1 {
			overlaps.Add(1)
		}
		defer running.Add(-1)
		started <- struct{}{}
		<-release
	}); err != nil {
		t.Fatalf("register: %v", err)
	}

	s.Start()
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.Stop(ctx)
	})

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first scheduled run did not start")
	}

	// One complete second guarantees another cron tick while the first
	// invocation is still blocked.
	time.Sleep(1200 * time.Millisecond)
	if got := overlaps.Load(); got != 0 {
		t.Fatalf("overlapping runs=%d, want 0", got)
	}
}
