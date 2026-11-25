package main

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestSerialOrderAndErrors(t *testing.T) {
	var order []int
	wantErr := errors.New("query failed")
	tasks := []task{
		{"first", func() error { order = append(order, 1); return wantErr }},
		{"second", func() error { order = append(order, 2); return nil }},
	}
	results, elapsed := collect(tasks, false)
	if !reflect.DeepEqual(order, []int{1, 2}) || !errors.Is(results[0].err, wantErr) || results[1].err != nil || elapsed <= 0 {
		t.Fatalf("order=%v results=%+v elapsed=%v", order, results, elapsed)
	}
}

// Each query waits for the other to enter: a serial implementation cannot pass.
// No fixed sleeps or speedup thresholds are used as performance assertions.
func TestParallelOverlapAndErrors(t *testing.T) {
	entered := []chan struct{}{make(chan struct{}), make(chan struct{})}
	wantErr := errors.New("query failed")
	tasks := make([]task, 2)
	for i := range tasks {
		i := i
		tasks[i] = task{run: func() error {
			close(entered[i])
			select {
			case <-entered[1-i]:
			case <-time.After(2 * time.Second):
				return errors.New("queries did not overlap")
			}
			if i == 0 {
				return wantErr
			}
			return nil
		}}
	}
	results, elapsed := collect(tasks, true)
	if !errors.Is(results[0].err, wantErr) || results[1].err != nil || elapsed <= 0 {
		t.Fatalf("results=%+v elapsed=%v", results, elapsed)
	}
}
