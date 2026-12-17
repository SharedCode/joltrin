package sop

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestScatterGatherKeepsInputOrder(t *testing.T) {
	in := []int{1, 2, 3, 4, 5, 6, 7, 8}
	got, err := ScatterGather(context.Background(), 3, in, func(_ context.Context, n int) (int, error) {
		time.Sleep(time.Duration(9-n) * time.Millisecond)
		return n * n, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range in {
		if got[i] != n*n {
			t.Fatalf("got[%d] = %d, want %d", i, got[i], n*n)
		}
	}
}

func TestScatterGatherHonorsWorkerLimit(t *testing.T) {
	var running, peak atomic.Int32
	_, err := ScatterGather(context.Background(), 2, make([]int, 12), func(_ context.Context, _ int) (int, error) {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		running.Add(-1)
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if peak.Load() > 2 {
		t.Fatalf("peak concurrency %d, limit 2", peak.Load())
	}
}

func TestScatterGatherFirstErrorStopsTheRest(t *testing.T) {
	boom := errors.New("boom")
	var started atomic.Int32
	_, err := ScatterGather(context.Background(), 1, make([]int, 50), func(_ context.Context, _ int) (int, error) {
		if started.Add(1) == 3 {
			return 0, boom
		}
		return 0, nil
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if started.Load() >= 50 {
		t.Fatalf("all %d calls ran after an error", started.Load())
	}
}

func TestScatterGatherCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ScatterGather(ctx, 2, []int{1, 2, 3}, func(_ context.Context, n int) (int, error) { return n, nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestScatterGatherEmptyInput(t *testing.T) {
	got, err := ScatterGather(context.Background(), 4, []string{}, func(_ context.Context, s string) (string, error) { return s, nil })
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
