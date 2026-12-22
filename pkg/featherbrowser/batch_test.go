package featherbrowser

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestBatchOrderPartialProgressAndBounds(t *testing.T) {
	var running, peak atomic.Int32
	var progress []BatchProgress
	inputs := []int{0, 1, 2, 3, 4, 5}
	items, err := Batch(context.Background(), inputs, BatchOptions{Workers: 2, Progress: func(p BatchProgress) { progress = append(progress, p) }}, func(ctx context.Context, n int) (int, error) {
		v := running.Add(1)
		defer running.Add(-1)
		for old := peak.Load(); v > old && !peak.CompareAndSwap(old, v); old = peak.Load() {
		}
		time.Sleep(time.Millisecond)
		if n == 2 {
			return 0, NewError("TEST_FAILURE", "fixture failure", true, nil)
		}
		return n * 2, nil
	})
	if err != nil || len(items) != len(inputs) || peak.Load() > 2 {
		t.Fatalf("items=%v err=%v peak=%d", items, err, peak.Load())
	}
	for i, item := range items {
		if i == 2 {
			if item.Error == nil || item.Error.Code != "TEST_FAILURE" || item.Result != nil {
				t.Fatalf("failure: %+v", item)
			}
			continue
		}
		if item.Result == nil || *item.Result != i*2 || item.Error != nil {
			t.Fatalf("item %d: %+v", i, item)
		}
	}
	for i, p := range progress {
		if p.Completed != i+1 || p.Total != len(inputs) {
			t.Fatalf("progress: %+v", progress)
		}
	}
	if len(progress) != len(inputs) {
		t.Fatalf("progress: %+v", progress)
	}
}

func TestBatchCancellationAndValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	items, err := Batch(ctx, []int{1, 2, 3}, BatchOptions{Workers: 1, Progress: func(p BatchProgress) {
		if p.Completed == 1 {
			cancel()
		}
	}}, func(_ context.Context, n int) (int, error) { return n, nil })
	if err != nil || items[0].Result == nil || items[1].Error == nil || items[1].Error.Code != "CANCELED" || items[2].Error == nil {
		t.Fatalf("%+v %v", items, err)
	}
	_, err = Batch(context.Background(), []int{1}, BatchOptions{Workers: 9}, func(context.Context, int) (int, error) { return 0, nil })
	var e *Error
	if !errors.As(err, &e) || e.Code != "INVALID_ARGUMENT" {
		t.Fatal(err)
	}
}

func TestBatchIsolatesPanickingItem(t *testing.T) {
	items, err := Batch(context.Background(), []int{1, 2}, BatchOptions{Workers: 1}, func(_ context.Context, n int) (int, error) {
		if n == 1 {
			panic("private detail")
		}
		return n, nil
	})
	if err != nil || items[0].Error == nil || items[0].Error.Code != "INTERNAL_ERROR" || items[0].Error.Message == "private detail" || items[1].Result == nil || *items[1].Result != 2 {
		t.Fatalf("%+v %v", items, err)
	}
}
