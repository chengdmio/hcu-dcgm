// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
	"github.com/golang/glog"
)

type result struct {
	task
	MS    float64 `json:"ms"`
	Error string  `json:"error,omitempty"`
}

type measurement struct {
	Mode         string   `json:"mode"`
	TotalMS      float64  `json:"total_ms"`
	DiscoveryMS  float64  `json:"discovery_ms"`
	QueriesMS    float64  `json:"queries_ms"`
	SlowTasks    int      `json:"slow_tasks"`
	OtherTasks   int      `json:"other_tasks"`
	SlowGroupMS  float64  `json:"slow_group_ms,omitempty"`
	OtherGroupMS float64  `json:"other_group_ms,omitempty"`
	Devices      int      `json:"physical_devices"`
	Virtuals     int      `json:"virtual_devices"`
	Results      []result `json:"results"`
	NotRun       []string `json:"not_run_families"`
	Error        string   `json:"error,omitempty"`
}

type report struct {
	Started   string            `json:"started"`
	Host      string            `json:"host"`
	Go        string            `json:"go"`
	Workers   int               `json:"parallel_workers"`
	SampleMS  int               `json:"sample_ms"`
	Sources   map[string]string `json:"source_sha256"`
	Libraries map[string]string `json:"loaded_library_sha256"`
	Metrics   []string          `json:"registered_families"`
	Runs      []measurement     `json:"measurements"`
	Notes     []string          `json:"notes"`
}

func milliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func collect(tasks []task, workers int) ([]result, time.Duration) {
	results := make([]result, len(tasks))
	run := func(i int) {
		start := time.Now()
		err := tasks[i].Run()
		elapsed := time.Since(start)
		r := result{task: tasks[i], MS: milliseconds(elapsed)}
		if err != nil {
			r.Error = err.Error()
		}
		results[i] = r
	}
	start := time.Now()
	if workers == 1 {
		for i := range tasks {
			run(i)
		}
	} else {
		var wg sync.WaitGroup
		jobs := make(chan int, len(tasks))
		for n := 0; n < workers && n < len(tasks); n++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					run(i)
				}
			}()
		}
		for i := range tasks {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}
	return results, time.Since(start)
}

func measure(mode string, workers, sampleMS int) measurement {
	m := measurement{Mode: mode}
	start := time.Now()
	virtuals, vErr := dcgm.VDeviceInfos()
	devices, dErr := dcgm.DeviceInfos()
	m.DiscoveryMS = milliseconds(time.Since(start))
	m.Devices, m.Virtuals = len(devices), len(virtuals)
	if err := errors.Join(vErr, dErr); err != nil {
		m.Error = "enumeration: " + err.Error()
	} else if len(devices) == 0 {
		m.Error = "no physical devices"
	} else {
		tasks := workload(devices, virtuals, sampleMS)
		for _, t := range tasks {
			if slowQuery(t) {
				m.SlowTasks++
			} else {
				m.OtherTasks++
			}
		}
		queryStart := time.Now()
		if mode == "slow-parallel" {
			var slow, other time.Duration
			m.Results, slow, other = collectSlowParallel(tasks, workers)
			m.SlowGroupMS, m.OtherGroupMS = milliseconds(slow), milliseconds(other)
		} else {
			m.Results, _ = collect(tasks, workers)
			if mode == "serial" {
				// Serial tasks are interleaved; sum their durations by group.
				for _, r := range m.Results {
					if slowQuery(r.task) {
						m.SlowGroupMS += r.MS
					} else {
						m.OtherGroupMS += r.MS
					}
				}
			}
		}
		m.QueriesMS = milliseconds(time.Since(queryStart))
		m.NotRun = missingFamilies(tasks)
	}
	m.TotalMS = milliseconds(time.Since(start))
	return m
}

func missingFamilies(tasks []task) []string {
	covered := make(map[string]bool)
	for _, task := range tasks {
		for _, metric := range task.Metrics {
			covered[metric] = true
		}
	}
	var missing []string
	for _, metric := range snapshot.Metrics {
		if !covered[metric] {
			missing = append(missing, metric)
		}
	}
	return missing
}

func printMeasurement(m measurement) bool {
	failures := 0
	for _, r := range m.Results {
		if r.Error != "" {
			failures++
		}
	}
	fmt.Printf("mode=%s total_ms=%.3f discovery_ms=%.3f queries_ms=%.3f devices=%d virtuals=%d tasks=%d errors=%d not_run_families=%d\n",
		m.Mode, m.TotalMS, m.DiscoveryMS, m.QueriesMS, m.Devices, m.Virtuals, len(m.Results), failures, len(m.NotRun))
	fmt.Printf("  slow_tasks=%d other_tasks=%d slow_group_ms=%.3f other_group_ms=%.3f\n", m.SlowTasks, m.OtherTasks, m.SlowGroupMS, m.OtherGroupMS)
	if m.Error != "" {
		fmt.Println("ERROR:", m.Error)
	}
	for _, r := range m.Results {
		status := "returned_nil_error"
		if r.Error != "" {
			status = "ERROR: " + r.Error
		}
		fmt.Printf("  %s %-32s ms=%10.3f %s\n", r.ID, r.API, r.MS, status)
	}
	if len(m.NotRun) > 0 {
		fmt.Println("not_run:", strings.Join(m.NotRun, ","))
	}
	return failures == 0 && m.Error == ""
}

func comparable(a, b measurement) bool {
	if a.Error != "" || b.Error != "" || len(a.Results) == 0 || len(a.Results) != len(b.Results) {
		return false
	}
	for i := range a.Results {
		x, y := a.Results[i], b.Results[i]
		if x.ID != y.ID || x.API != y.API || strings.Join(x.Metrics, ",") != strings.Join(y.Metrics, ",") || x.Error != y.Error {
			return false
		}
	}
	return true
}

func run() (code int) {
	mode := flag.String("mode", "both", "serial、parallel、both、slow-parallel、compare-slow")
	workers := flag.Int("workers", 16, "最大并发数；slow-parallel/compare-slow 默认4，原全量并行默认16")
	sampleMS := flag.Int("sample-ms", 1000, "与 Exporter sample-duration-ms 相同")
	output := flag.String("output", "", "可选 JSON 输出文件；请使用共享盘路径")
	exporterRoot := flag.String("exporter-root", "/public/chengdm/hcu-exporter/hcu-exporter", "核对已审阅 Exporter 源码快照的目录")
	list := flag.Bool("list", false, "只输出 91 族的查询覆盖清单，不初始化设备")
	flag.Parse()
	defer glog.Flush()
	if *mode == "slow-parallel" || *mode == "compare-slow" {
		explicitWorkers := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "workers" {
				explicitWorkers = true
			}
		})
		if !explicitWorkers {
			*workers = 4
		}
	}
	if (*mode != "both" && *mode != "serial" && *mode != "parallel" && *mode != "slow-parallel" && *mode != "compare-slow") || *workers < 2 || *sampleMS < 1 || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "参数错误：mode=serial|parallel|both|slow-parallel|compare-slow，workers>=2，sample-ms>=1")
		return 2
	}
	if err := checkSource(*exporterRoot); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if *list {
		tasks := workload([]dcgm.DeviceInfo{{DvInd: 0}, {DvInd: 1}}, []dcgm.VDeviceInfo{{DvInd: 0, VdvInd: 0}}, *sampleMS)
		return writeJSON(*output, tasks)
	}
	if err := dcgm.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "dcgm.Init:", err)
		return 1
	}
	defer func() {
		if err := dcgm.ShutDown(); err != nil {
			fmt.Fprintln(os.Stderr, "dcgm.ShutDown:", err)
			code = 1
		}
	}()
	host, _ := os.Hostname()
	r := report{Started: time.Now().Format(time.RFC3339), Host: host, Go: runtime.Version(), Workers: *workers,
		SampleMS: *sampleMS, Sources: snapshot.Hashes, Libraries: libraryHashes(), Metrics: snapshot.Metrics,
		Notes: []string{
			"Uses current local DCGM module, not Exporter's normally resolved cached v3.0.0.",
			"API workload only. Init/shutdown, reconcile, Kubernetes, Prometheus and sleep are excluded.",
			"Some DCGM wrappers hide native errors or return partial results. Nil error is not proof of complete data.",
			"No vHCU is created; absent virtual devices mean five families are not run.",
			"slow-parallel: ordinary tasks run serially first, then only PcieBw/HCU/CU/Wave sampled queries enter the worker pool. Results retain original order.",
			"slow_group_ms/other_group_ms: summed task durations in serial, phase wall times in slow-parallel; omitted for all-task parallel.",
		}}
	fmt.Printf("host=%s go=%s GOMAXPROCS=%d mode=%s workers=%d sample_ms=%d registered_families=%d\n", host, runtime.Version(), runtime.GOMAXPROCS(0), *mode, *workers, *sampleMS, len(snapshot.Metrics))
	modes := []string{*mode}
	if *mode == "both" {
		modes = []string{"serial", "parallel"}
	} else if *mode == "compare-slow" {
		modes = []string{"serial", "slow-parallel"}
	}
	for _, name := range modes {
		fmt.Println("starting_mode=" + name)
		n := *workers
		if name == "serial" {
			n = 1
		}
		m := measure(name, n, *sampleMS)
		r.Runs = append(r.Runs, m)
		if !printMeasurement(m) {
			code = 1
		}
		if *output != "" && writeJSON(*output, r) != 0 {
			return 1
		}
	}
	if len(r.Runs) == 2 {
		if comparable(r.Runs[0], r.Runs[1]) {
			fmt.Printf("attempted_workload_speedup=%.3fx saved_ms=%.3f (see errors/not_run and wrapper limitations)\n", r.Runs[0].TotalMS/r.Runs[1].TotalMS, r.Runs[0].TotalMS-r.Runs[1].TotalMS)
		} else {
			fmt.Println("comparison=INVALID: workload or returned errors differ; inspect each mode separately")
		}
	}
	return code
}

func writeJSON(path string, value any) int {
	data, err := json.MarshalIndent(value, "", "  ")
	if err == nil {
		if path == "" {
			fmt.Println(string(data))
		} else {
			err = os.WriteFile(path, append(data, '\n'), 0644)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "report:", err)
		return 1
	}
	return 0
}

// Stable comparison of task outputs is for coverage/status, not changing values.
func sortedNames(names []string) []string {
	result := append([]string(nil), names...)
	sort.Strings(result)
	return result
}

func main() { os.Exit(run()) }
