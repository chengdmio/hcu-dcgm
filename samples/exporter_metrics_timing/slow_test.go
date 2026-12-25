package main

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

// Catch accidentally sending ordinary queries to the pool, serializing the
// slow queries, exceeding four workers, or losing result identity/errors.
func TestSlowParallelKeepsOtherQueriesSerial(t *testing.T) {
	apis := []string{"Temperature", "PcieBw", "UMCBandwidth(32,10)",
		"HCUSampledUsage", "XHCLBandwidth(recv,send,10)",
		"HCUCUSampledUsage", "HCUWaveSampledUsage", "PcieBw",
		"HCUSampledUsage", "HCUCUSampledUsage", "HCUWaveSampledUsage"}
	var mu sync.Mutex
	var fastOrder []string
	activeFast, activeSlow, peakSlow := 0, 0, 0
	var violations []string
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	tasks := make([]task, len(apis))
	for i, api := range apis {
		i, api := i, api
		ordinary := i == 0 || i == 2 || i == 4
		tasks[i] = task{ID: fmt.Sprint(i), API: api, Metrics: []string{fmt.Sprint(i)}}
		tasks[i].Run = func() error {
			mu.Lock()
			if ordinary {
				if activeFast != 0 || activeSlow != 0 {
					violations = append(violations, "ordinary query overlapped another query")
				}
				activeFast++
				fastOrder = append(fastOrder, api)
			} else {
				if activeFast != 0 || len(fastOrder) != 3 {
					violations = append(violations, "slow pool overlapped serial phase")
				}
				activeSlow++
				peakSlow = max(peakSlow, activeSlow)
			}
			mu.Unlock()
			if ordinary {
				time.Sleep(time.Millisecond)
			} else {
				entered <- struct{}{}
				<-release
			}
			mu.Lock()
			if ordinary {
				activeFast--
			} else {
				activeSlow--
			}
			mu.Unlock()
			if i == 8 {
				return errors.New("sample failed")
			}
			return nil
		}
	}
	type outcome struct {
		results     []result
		slow, other time.Duration
	}
	done := make(chan outcome, 1)
	go func() {
		results, slow, other := collectSlowParallel(tasks, 4)
		done <- outcome{results, slow, other}
	}()
	for n := 0; n < 4; n++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(release)
			<-done
			t.Fatal("four slow queries did not overlap")
		}
	}
	select {
	case <-entered:
		mu.Lock()
		violations = append(violations, "more than four slow queries entered")
		mu.Unlock()
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	got := <-done
	if len(violations) != 0 || peakSlow != 4 || !reflect.DeepEqual(fastOrder,
		[]string{"Temperature", "UMCBandwidth(32,10)", "XHCLBandwidth(recv,send,10)"}) {
		t.Fatalf("violations=%v peak=%d fast=%v", violations, peakSlow, fastOrder)
	}
	if len(got.results) != len(tasks) || got.slow <= 0 || got.other <= 0 {
		t.Fatalf("incomplete results or timing: %+v", got)
	}
	for i, r := range got.results {
		wantError := ""
		if i == 8 {
			wantError = "sample failed"
		}
		if r.ID != tasks[i].ID || r.API != tasks[i].API || !reflect.DeepEqual(r.Metrics, tasks[i].Metrics) || r.Error != wantError {
			t.Fatalf("result %d: %+v", i, r)
		}
	}
}
