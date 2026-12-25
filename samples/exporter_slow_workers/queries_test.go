package main

import (
	"reflect"
	"testing"
)

// 同义指标同时启用仍只能触发一次底层查询；未启用的慢查询不应进入队列。
func TestMetricSelectionSharesQueriesAndSkipsDisabled(t *testing.T) {
	enabled := map[string]bool{
		"hcu_temp": true, "hcu_pciebw_mb": true, "hcu_pcie_sent_mb": true,
		"hcu_cu_sampled_usage": true, "hcu_cu_util": true,
	}
	queries := buildQueries([]int{2, 5}, 1000, enabled)
	var got []string
	for i, q := range queries {
		got = append(got, q.API)
		wantDevice := 2
		if i >= 3 {
			wantDevice = 5
		}
		if q.Device != wantDevice {
			t.Fatalf("wrong card: %d", q.Device)
		}
		if q.Slow != (q.API != "Temperature") {
			t.Fatalf("wrong scheduling class: %+v", q)
		}
		if q.API == "PcieBw" && !reflect.DeepEqual(q.Metrics, []string{"hcu_pciebw_mb", "hcu_pcie_sent_mb"}) {
			t.Fatalf("wrong selection: %v", q.Metrics)
		}
	}
	if !reflect.DeepEqual(got, []string{"Temperature", "PcieBw", "HCUCUSampledUsage", "Temperature", "PcieBw", "HCUCUSampledUsage"}) {
		t.Fatalf("selected queries=%v", got)
	}
}

func TestSampledRunsOnceAndPreservesWindowAndAliasValues(t *testing.T) {
	calls := 0
	get := func(device, duration int) (float64, error) {
		calls++
		if device != 5 || duration != 1000 {
			t.Fatalf("device=%d duration=%d", device, duration)
		}
		return 42.5, nil
	}
	run := sampled(get, 5, 1000, "hcu_cu_sampled_usage", "hcu_cu_util")
	if calls != 0 {
		t.Fatal("queue construction sampled early")
	}
	values, err := run()
	if err != nil || calls != 1 || !reflect.DeepEqual(values,
		map[string]float64{"hcu_cu_sampled_usage": 42.5, "hcu_cu_util": 42.5}) {
		t.Fatalf("calls=%d values=%v err=%v", calls, values, err)
	}
}
