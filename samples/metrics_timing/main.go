/*
 * SPDX-License-Identifier: Apache-2.0
 * Copyright (c) 2026 Hygon Information Technology Co., Ltd.
 */
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
	"github.com/golang/glog"
)

type task struct {
	name string
	run  func() error
}

type result struct {
	elapsed time.Duration
	err     error
}

// discard retains the API error; metric formatting is outside the timed workload.
func discard[T any](get func() (T, error)) func() error {
	return func() error {
		_, err := get()
		return err
	}
}

func tasksFor(profile string, device int) []task {
	rsmi := []task{
		{"DevTypeID", discard(func() (string, error) { return dcgm.DevTypeID(device) })},
		{"MaxPower", discard(func() (int64, error) { return dcgm.MaxPower(device) })},
		{"PerfLevel", discard(func() (string, error) { return dcgm.PerfLevel(device) })},
		{"Power", discard(func() (int64, error) { return dcgm.Power(device) })},
		{"GetTempByMetric(CURRENT)", discard(func() (float64, error) {
			return dcgm.GetTempByMetric(device, dcgm.RSMI_TEMP_CURRENT)
		})},
		{"MemoryPercent", discard(func() (int, error) { return dcgm.MemoryPercent(device) })},
		{"MemInfo(VRAM)", func() error { _, _, err := dcgm.MemInfo(device, "vram"); return err }},
		{"GetClocksByType(SYS)", func() error {
			_, _, err := dcgm.GetClocksByType(device, dcgm.RSMI_CLK_TYPE_SYS)
			return err
		}},
		{"GetClocksByType(SOC)", func() error {
			_, _, err := dcgm.GetClocksByType(device, dcgm.RSMI_CLK_TYPE_SOC)
			return err
		}},
		{"HCUCuUsage", discard(func() (float64, error) { return dcgm.HCUCuUsage(device) })},
	}
	dmi := []task{
		{"GetDeviceInfo", discard(func() (dcgm.DMIDeviceInfo, error) { return dcgm.GetDeviceInfo(device) })},
		{"HCUUse", discard(func() (int, error) { return dcgm.HCUUse(device) })},
		{"DeviceRemainingInfo", func() error { _, _, err := dcgm.DeviceRemainingInfo(device); return err }},
	}
	switch profile {
	case "rsmi":
		return rsmi
	case "dmi":
		return dmi
	case "mixed":
		return append(rsmi, dmi...)
	default:
		return nil
	}
}

// Both modes execute each task once, wait for all tasks, and retain every error.
// Parallel wall time includes goroutine creation, scheduling and synchronization.
func collect(tasks []task, parallel bool) ([]result, time.Duration) {
	results := make([]result, len(tasks))
	run := func(i int) {
		start := time.Now()
		err := tasks[i].run()
		results[i] = result{elapsed: time.Since(start), err: err}
	}
	start := time.Now()
	if parallel {
		var wg sync.WaitGroup
		ready := make(chan struct{})
		for i := range tasks {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-ready
				run(i)
			}(i)
		}
		close(ready)
		wg.Wait()
	} else {
		for i := range tasks {
			run(i)
		}
	}
	return results, time.Since(start)
}

func printResults(mode string, results []result, tasks []task, elapsed time.Duration) int {
	failures := 0
	fmt.Printf("%s total_ms=%.6f\n", mode, float64(elapsed)/float64(time.Millisecond))
	for i, r := range results {
		status := "OK"
		if r.err != nil {
			failures++
			status = "ERROR: " + r.err.Error()
		}
		fmt.Printf("  %-26s ms=%10.6f %s\n", tasks[i].name, float64(r.elapsed)/float64(time.Millisecond), status)
	}
	return failures
}

func run() (exitCode int) {
	device := flag.Int("device", 0, "物理设备索引，单卡比较")
	profile := flag.String("profile", "rsmi", "查询组：rsmi、dmi、mixed")
	rounds := flag.Int("rounds", 1, "测量轮数，每轮各执行一次串行和并行")
	warmup := flag.Int("warmup", 1, "预热轮数，每轮各执行一次串行和并行；不计入结果")
	flag.Parse()
	defer glog.Flush()
	tasks := tasksFor(*profile, *device)
	if len(tasks) == 0 || *device < 0 || *rounds < 1 || *warmup < 0 || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "参数错误：profile=rsmi|dmi|mixed，device>=0，rounds>=1，warmup>=0；不接受位置参数")
		return 2
	}
	if err := dcgm.Init(); err != nil {
		fmt.Fprintf(os.Stderr, "dcgm.Init: %v\n", err)
		return 1
	}
	defer func() {
		if err := dcgm.ShutDown(); err != nil {
			fmt.Fprintf(os.Stderr, "dcgm.ShutDown: %v\n", err)
			exitCode = 1
		}
	}()
	count, err := dcgm.NumMonitorDevices()
	if err != nil || *device >= count {
		fmt.Fprintf(os.Stderr, "设备不可用：device=%d count=%d error=%v\n", *device, count, err)
		return 1
	}
	host, _ := os.Hostname()
	fmt.Printf("host=%s go=%s GOMAXPROCS=%d device=%d profile=%s tasks=%d rounds=%d warmup=%d\n",
		host, runtime.Version(), runtime.GOMAXPROCS(0), *device, *profile, len(tasks), *rounds, *warmup)
	if maps, err := os.ReadFile("/proc/self/maps"); err == nil {
		seen := make(map[string]bool)
		for _, line := range strings.Split(string(maps), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 6 {
				continue
			}
			path := fields[5]
			if (strings.Contains(path, "librocm_smi64.so") || strings.Contains(path, "libhydmi.so")) && !seen[path] {
				fmt.Printf("loaded_library=%s\n", path)
				seen[path] = true
			}
		}
	}
	for i := 0; i < *warmup; i++ {
		for _, parallel := range []bool{false, true} {
			results, _ := collect(tasks, parallel)
			for j, r := range results {
				if r.err != nil {
					fmt.Printf("warmup=%d parallel=%t %s ERROR: %v\n", i+1, parallel, tasks[j].name, r.err)
				}
			}
		}
	}
	for round := 1; round <= *rounds; round++ {
		var serial, parallel []result
		var serialTime, parallelTime time.Duration
		order := "serial,parallel"
		if round%2 == 1 {
			serial, serialTime = collect(tasks, false)
			parallel, parallelTime = collect(tasks, true)
		} else {
			order = "parallel,serial"
			parallel, parallelTime = collect(tasks, true)
			serial, serialTime = collect(tasks, false)
		}
		fmt.Printf("\nround=%d order=%s\n", round, order)
		failures := printResults("serial", serial, tasks, serialTime)
		failures += printResults("parallel", parallel, tasks, parallelTime)
		if failures != 0 {
			fmt.Printf("comparison=INVALID errors=%d（失败调用不用于判断加速）\n", failures)
			exitCode = 1
			continue
		}
		fmt.Printf("speedup=%.3fx saved_ms=%.6f reduction=%.2f%%\n",
			float64(serialTime)/float64(parallelTime), float64(serialTime-parallelTime)/float64(time.Millisecond),
			100*(1-float64(parallelTime)/float64(serialTime)))
	}
	return exitCode
}

func main() { os.Exit(run()) }
