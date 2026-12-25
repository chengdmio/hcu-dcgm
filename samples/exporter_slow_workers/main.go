// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0

// 开发者示例：普通指标串行 → 所有卡共用4个worker查询慢指标 → 主协程汇总。
// 从本目录README开始阅读；main.go负责运行，queries.go负责映射，scheduler.go负责调度。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
	"github.com/golang/glog"
)

func run() (code int) {
	workers := flag.Int("workers", 4, "所有卡共用的慢查询worker数")
	sampleMS := flag.Int("sample-ms", 1000, "采样窗口毫秒，沿用Exporter配置")
	rounds := flag.Int("rounds", 1, "串行和局部并行各运行几轮，轮次间交替先后顺序")
	metrics := flag.String("metrics", strings.Join(metricNames, ","), "本轮启用的指标，逗号分隔")
	output := flag.String("output", "", "可选JSON结果路径，优先使用/public共享盘")
	flag.Parse()
	defer glog.Flush()
	if *workers < 1 || *sampleMS < 1 || *rounds < 1 || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "workers、sample-ms、rounds必须为正整数")
		return 2
	}
	enabled := make(map[string]bool)
	for _, name := range strings.Split(*metrics, ",") {
		name = strings.TrimSpace(name)
		known := false
		for _, candidate := range metricNames {
			known = known || name == candidate
		}
		if !known {
			fmt.Fprintln(os.Stderr, "本最小示例未包含指标:", name)
			return 2
		}
		enabled[name] = true
	}
	// Init/枚举/Shutdown均在主协程，不与worker重叠；不计入本示例查询时间。
	if err := dcgm.Init(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := dcgm.ShutDown(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}()
	infos, err := dcgm.DeviceInfos()
	if err != nil || len(infos) == 0 {
		fmt.Fprintf(os.Stderr, "枚举失败或没有设备: %v\n", err)
		return 1
	}
	var devices []int
	for _, info := range infos {
		devices = append(devices, info.DvInd) // 使用实际卡号，不能假设必定是0、1。
	}
	queries := buildQueries(devices, *sampleMS, enabled)
	slow := 0
	for _, q := range queries {
		if q.Slow {
			slow++
		}
	}
	fmt.Printf("devices=%v workers=%d sample_ms=%d slow_tasks=%d ordinary_tasks=%d\n", devices, *workers, *sampleMS, slow, len(queries)-slow)
	var runs []measurement
	for round := 1; round <= *rounds; round++ {
		order := []bool{false, true}
		if round%2 == 0 {
			order = []bool{true, false}
		}
		var pair []measurement
		for _, parallel := range order {
			m := collect(queries, parallel, *workers)
			m.Round = round
			failures := 0
			for _, r := range m.Results {
				if r.Error != "" {
					failures++
					code = 1
				}
			}
			fmt.Printf("round=%d mode=%s total_ms=%.3f ordinary_ms=%.3f slow_ms=%.3f errors=%d\n", round, m.Mode, m.TotalMS, m.OrdinaryMS, m.SlowMS, failures)
			for _, r := range m.Results {
				fmt.Printf("  device=%d api=%s ms=%.3f values=%v error=%q\n", r.Device, r.API, r.MS, r.Values, r.Error)
			}
			pair = append(pair, m)
			runs = append(runs, m)
		}
		// 温度/利用率随时间变化，不能要求串并行的数值相等；比较任务和错误状态。
		if matchingStatus(pair[0].Results, pair[1].Results) {
			serial, parallel := pair[0], pair[1]
			if serial.Mode != "serial" {
				serial, parallel = parallel, serial
			}
			fmt.Printf("round=%d attempted_workload_speedup=%.3fx saved_ms=%.3f\n", round, serial.TotalMS/parallel.TotalMS, serial.TotalMS-parallel.TotalMS)
		} else {
			fmt.Printf("round=%d comparison=INVALID: returned errors differ\n", round)
		}
	}
	if *output != "" {
		data, err := json.MarshalIndent(runs, "", "  ")
		if err == nil {
			err = os.WriteFile(*output, append(data, '\n'), 0644)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return code
}

func matchingStatus(a, b []queryResult) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	for i, r := range a {
		if r.Device != b[i].Device || r.API != b[i].API || r.Error != b[i].Error {
			return false
		}
	}
	return true
}

func main() { os.Exit(run()) }
