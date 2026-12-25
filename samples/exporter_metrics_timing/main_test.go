package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

func TestExporterFamilyCoverageAndSharedQueries(t *testing.T) {
	tasks := workload([]dcgm.DeviceInfo{{DvInd: 0}, {DvInd: 1}}, []dcgm.VDeviceInfo{{DvInd: 0, VdvInd: 7}}, 1000)
	if missing := missingFamilies(tasks); len(missing) != 0 || len(snapshot.Metrics) != 91 {
		t.Fatalf("families=%d missing=%v", len(snapshot.Metrics), missing)
	}
	known := make(map[string]bool)
	for _, name := range snapshot.Metrics {
		known[name] = true
	}
	counts := make(map[string]int)
	ids := make(map[string]bool)
	for _, task := range tasks {
		if ids[task.ID] {
			t.Fatalf("duplicate task %s", task.ID)
		}
		ids[task.ID] = true
		for _, metric := range task.Metrics {
			if !known[metric] {
				t.Fatalf("unregistered family %s", metric)
			}
		}
		if strings.HasPrefix(task.ID, "device/0/") {
			counts[task.API]++
		}
	}
	for api, want := range map[string]int{"EccBlocksInfo": 5, "HyLinkStatusByHcuId": 3, "DFBandwidth(ALL)": 3, "DeviceRemainingInfo": 2, "PcieBw": 1, "HCUSampledUsage": 1, "HCUCUSampledUsage": 1, "HCUWaveSampledUsage": 1, "UMCBandwidth(32,10)": 1} {
		if counts[api] != want {
			t.Fatalf("%s calls=%d want=%d", api, counts[api], want)
		}
	}
	slow := 0
	for _, task := range tasks {
		if slowQuery(task) {
			slow++
		}
	}
	if slow != 8 {
		t.Fatalf("two cards should schedule eight slow queries, got %d", slow)
	}
	withoutVirtual := workload([]dcgm.DeviceInfo{{DvInd: 0}, {DvInd: 1}}, nil, 1000)
	if missing := missingFamilies(withoutVirtual); len(missing) != 5 {
		t.Fatalf("absent virtuals missing=%v", missing)
	}
}

func TestSerialAndParallelRetainErrors(t *testing.T) {
	var order []int
	tasks := []task{{Run: func() error { order = append(order, 1); return errors.New("failed") }}, {Run: func() error { order = append(order, 2); return nil }}}
	results, _ := collect(tasks, 1)
	if !reflect.DeepEqual(order, []int{1, 2}) || results[0].Error != "failed" || results[1].Error != "" {
		t.Fatalf("order=%v results=%v", order, results)
	}
	entered := []chan struct{}{make(chan struct{}), make(chan struct{})}
	for i := range tasks {
		i := i
		tasks[i].Run = func() error {
			close(entered[i])
			select {
			case <-entered[1-i]:
			case <-time.After(2 * time.Second):
				return errors.New("no overlap")
			}
			if i == 0 {
				return errors.New("failed")
			}
			return nil
		}
	}
	results, _ = collect(tasks, 2)
	if results[0].Error != "failed" || results[1].Error != "" {
		t.Fatalf("results=%v", results)
	}
}

func TestComparisonRejectsChangedWorkloadOrError(t *testing.T) {
	a := measurement{Results: []result{{task: task{ID: "device/0/0", API: "Power", Metrics: []string{"hcu_power_usage"}}}}}
	b := measurement{Results: append([]result(nil), a.Results...)}
	if !comparable(a, b) {
		t.Fatal("identical workload rejected")
	}
	b.Results[0].Error = "unsupported"
	if comparable(a, b) {
		t.Fatal("changed error accepted")
	}
	b.Results[0].Error = ""
	b.Results[0].ID = "device/1/0"
	if comparable(a, b) {
		t.Fatal("changed device accepted")
	}
}
