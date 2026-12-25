package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// 如果普通查询进入并行池、池按每卡各开4个或结果映射错位，此测试应失败。
func TestOnlySlowQueriesOverlapAndResultsKeepDevice(t *testing.T) {
	var mu sync.Mutex
	var ordinaryOrder []int
	activeOrdinary, activeSlow, peakSlow := 0, 0, 0
	var violations []string
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	var queries []query
	for i := 0; i < 11; i++ {
		i := i
		ordinary := i == 0 || i == 3 || i == 7
		queries = append(queries, query{
			Device: i % 2, API: fmt.Sprintf("query%d", i), Slow: !ordinary,
			Metrics: []string{fmt.Sprintf("metric%d", i)},
			Run: func() (map[string]float64, error) {
				mu.Lock()
				if ordinary {
					if activeOrdinary != 0 || activeSlow != 0 {
						violations = append(violations, "ordinary query overlapped")
					}
					activeOrdinary++
					ordinaryOrder = append(ordinaryOrder, i)
				} else {
					if activeOrdinary != 0 || len(ordinaryOrder) != 3 {
						violations = append(violations, "slow pool overlapped ordinary phase")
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
					activeOrdinary--
				} else {
					activeSlow--
				}
				mu.Unlock()
				if i == 5 {
					return map[string]float64{"metric5": 123}, errors.New("sensor failed")
				}
				return map[string]float64{fmt.Sprintf("metric%d", i): float64(i)}, nil
			},
		})
	}
	done := make(chan measurement, 1)
	go func() { done <- collect(queries, true, 4) }()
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
	m := <-done
	if len(violations) != 0 || peakSlow != 4 || !reflect.DeepEqual(ordinaryOrder, []int{0, 3, 7}) {
		t.Fatalf("violations=%v peak=%d ordinary=%v", violations, peakSlow, ordinaryOrder)
	}
	if len(m.Results) != 11 {
		t.Fatalf("results=%d", len(m.Results))
	}
	for i, r := range m.Results {
		if r.Device != i%2 || r.API != fmt.Sprintf("query%d", i) {
			t.Fatalf("wrong result identity at %d: %+v", i, r)
		}
		value, present := m.Values[i%2][fmt.Sprintf("metric%d", i)]
		if i == 5 {
			if present || len(r.Values) != 0 || !strings.Contains(r.Error, "device=1 api=query5") || !strings.Contains(r.Error, "sensor failed") {
				t.Fatalf("failed value exported or error context lost: %+v", r)
			}
		} else if !present || value != float64(i) || r.Error != "" {
			t.Fatalf("value lost: %+v", r)
		}
	}
}

func TestSerialKeepsOriginalOrder(t *testing.T) {
	var order []int
	queries := make([]query, 3)
	for i := range queries {
		i := i
		queries[i] = query{Slow: i == 1, Run: func() (map[string]float64, error) {
			order = append(order, i)
			return nil, nil
		}}
	}
	collect(queries, false, 4)
	if !reflect.DeepEqual(order, []int{0, 1, 2}) {
		t.Fatalf("serial order=%v", order)
	}
}

func TestComparisonAllowsChangingValuesButRejectsDifferentErrors(t *testing.T) {
	a := []queryResult{{Device: 2, API: "Temperature", Values: map[string]float64{"hcu_temp": 30}}}
	b := []queryResult{{Device: 2, API: "Temperature", Values: map[string]float64{"hcu_temp": 31}}}
	if !matchingStatus(a, b) {
		t.Fatal("changing metric values should not invalidate timing comparison")
	}
	b[0].Error = "sensor failed"
	if matchingStatus(a, b) {
		t.Fatal("different returned errors must invalidate comparison")
	}
}
