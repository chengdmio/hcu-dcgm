// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package main

import "github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"

var metricNames = []string{
	"hcu_temp", "hcu_power_usage", "hcu_usedmemory_bytes", "hcu_memorycap_bytes",
	"hcu_pciebw_mb", "hcu_pcie_receive_mb", "hcu_pcie_sent_mb", "hcu_sampled_usage",
	"hcu_cu_sampled_usage", "hcu_cu_util", "hcu_wave_sampled_usage", "hcu_wave_util",
}

// buildQueries仅在主协程构造任务，构造时不调用设备API。
// 普通查询在此列四项便于阅读；生产接入应保留其余既有查询的全部工作量。
// 完整164任务的性能回放仍使用 ../exporter_metrics_timing，本示例不替代它。
func buildQueries(devices []int, sampleMS int, enabled map[string]bool) []query {
	var queries []query
	for _, device := range devices {
		device := device // 闭包明确绑定当前卡，不能把所有任务都绑定到最后一张卡。
		add := func(api string, slow bool, names []string, run func() (map[string]float64, error)) {
			var selected []string
			for _, name := range names {
				if enabled[name] {
					selected = append(selected, name)
				}
			}
			if len(selected) > 0 {
				queries = append(queries, query{device, api, slow, selected, run})
			}
		}
		// 普通接口示例：温度、功率、已用/总显存仍串行。这里没有新增缓存。
		add("Temperature", false, []string{"hcu_temp"}, scalar(dcgm.Temperature, device, "hcu_temp"))
		add("Power", false, []string{"hcu_power_usage"}, func() (map[string]float64, error) {
			value, err := dcgm.Power(device)
			return map[string]float64{"hcu_power_usage": float64(value)}, err
		})
		add("MemoryUsed", false, []string{"hcu_usedmemory_bytes"}, scalar(dcgm.MemoryUsed, device, "hcu_usedmemory_bytes"))
		add("MemoryTotal", false, []string{"hcu_memorycap_bytes"}, scalar(dcgm.MemoryTotal, device, "hcu_memorycap_bytes"))
		// 慢接口1：PcieBw没有窗口参数，当前原生调用约1秒。
		// 只调用一次，同时供给三个指标；沿用Exporter现有数值拼装方式。
		add("PcieBw", true, []string{"hcu_pciebw_mb", "hcu_pcie_receive_mb", "hcu_pcie_sent_mb"}, func() (map[string]float64, error) {
			value, err := dcgm.PcieBw(device)
			return map[string]float64{
				"hcu_pciebw_mb":       float64(value.Sent + value.Received),
				"hcu_pcie_receive_mb": float64(value.Received),
				"hcu_pcie_sent_mb":    float64(value.Sent),
			}, err
		})
		// 慢接口2～4：窗口原样传sampleMS，默认1000毫秒，不为提速缩短窗口。
		add("HCUSampledUsage", true, []string{"hcu_sampled_usage"}, sampled(dcgm.HCUSampledUsage, device, sampleMS, "hcu_sampled_usage"))
		// 两个CU名称共享同一次查询。Wave同理；不要再调DevCuUtil/DevWaveUtil凑指标。
		add("HCUCUSampledUsage", true, []string{"hcu_cu_sampled_usage", "hcu_cu_util"}, sampled(dcgm.HCUCUSampledUsage, device, sampleMS, "hcu_cu_sampled_usage", "hcu_cu_util"))
		add("HCUWaveSampledUsage", true, []string{"hcu_wave_sampled_usage", "hcu_wave_util"}, sampled(dcgm.HCUWaveSampledUsage, device, sampleMS, "hcu_wave_sampled_usage", "hcu_wave_util"))
		// UMC/XHCL在当前Exporter传10ms，不加到慢池；它们与其余查询按原逻辑串行。
	}
	return queries
}

// 返回闭包，真正执行查询是在collect运行它的时候，构造队列时不会提前采集。
func scalar(get func(int) (float64, error), device int, metric string) func() (map[string]float64, error) {
	return func() (map[string]float64, error) {
		value, err := get(device)
		return map[string]float64{metric: value}, err
	}
}

func sampled(get func(int, int) (float64, error), device, duration int, metrics ...string) func() (map[string]float64, error) {
	return func() (map[string]float64, error) {
		value, err := get(device, duration) // 每个任务恰好调用一次底层getter。
		values := make(map[string]float64, len(metrics))
		for _, metric := range metrics {
			values[metric] = value
		}
		return values, err
	}
}
