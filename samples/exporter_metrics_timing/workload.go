// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

type task struct {
	ID      string       `json:"id"`
	API     string       `json:"api"`
	Metrics []string     `json:"metrics"`
	Run     func() error `json:"-"`
}

func read1[T any](get func(int) (T, error), device int) func() error {
	return func() error { _, err := get(device); return err }
}

func read2[A, B, T any](get func(A, B) (T, error), a A, b B) func() error {
	return func() error { _, err := get(a, b); return err }
}

// This is an API-workload replay of the reviewed Exporter source, not its
// Prometheus/Kubernetes pipeline. Preserve both shared calls and repeated calls.
func workload(devices []dcgm.DeviceInfo, virtuals []dcgm.VDeviceInfo, sampleMS int) []task {
	var tasks []task
	add := func(scope, api, metrics string, run func() error) {
		tasks = append(tasks, task{fmt.Sprintf("%s/%03d", scope, len(tasks)), api, strings.Fields(metrics), run})
	}
	for _, device := range devices {
		baseStart := len(tasks)
		i := device.DvInd
		scope := fmt.Sprintf("device/%d", i)
		put := func(api, metrics string, run func() error) { add(scope, api, metrics, run) }
		// main.go hcuFunctionMap, in source order. Repeated calls are intentional.
		put("Temperature", "hcu_temp", read1(dcgm.Temperature, i))
		put("Power", "hcu_power_usage", read1(dcgm.Power, i))
		put("MaxPower", "hcu_powercap", read1(dcgm.MaxPower, i))
		put("HCUUse", "hcu_utilizationrate", read1(dcgm.HCUUse, i))
		put("MemoryUsed", "hcu_usedmemory_bytes", read1(dcgm.MemoryUsed, i))
		put("MemoryTotal", "hcu_memorycap_bytes", read1(dcgm.MemoryTotal, i))
		put("HCUClk", "hcu_sclk", read1(dcgm.HCUClk, i))
		put("HCUMclk", "hcu_mclk", read1(dcgm.HCUMclk, i))
		put("GetDeviceInfo", "hcu_compute_unit_count", read1(dcgm.GetDeviceInfo, i))
		remaining := func() error { _, _, err := dcgm.DeviceRemainingInfo(i); return err }
		put("DeviceRemainingInfo", "hcu_compute_unit_remaining_count", remaining)
		put("DeviceRemainingInfo", "hcu_memory_remaining", remaining)
		for _, metric := range []string{"hcu_df_bw_read", "hcu_df_bw_write", "hcu_df_bw_read_write"} {
			put("DFBandwidth(ALL)", metric, read2(dcgm.DFBandwidth, i, dcgm.RSMI_DF_BW_TYPE_ALL))
		}
		put("VDeviceByDvInd", "vhcu_count", func() error { _, _, err := dcgm.VDeviceByDvInd(i); return err })
		put("HCUCuUsage", "hcu_cu_usage", read1(dcgm.HCUCuUsage, i))
		put("HCUSampledUsage", "hcu_sampled_usage", read2(dcgm.HCUSampledUsage, i, sampleMS))
		put("MemoryTemperature", "hcu_temp_mem", read1(dcgm.MemoryTemperature, i))
		put("BoardTemperature", "hcu_temp_board", read1(dcgm.BoardTemperature, i))
		put("DevGfxClockMax", "hcu_sclk_max", read1(dcgm.DevGfxClockMax, i))
		put("DevMemClockMax", "hcu_mclk_max", read1(dcgm.DevMemClockMax, i))
		put("MemoryAvailable", "hcu_available_memory_bytes", read1(dcgm.MemoryAvailable, i))
		put("DevMemOverdriveLevelGet", "hcu_memory_overdrive", read1(dcgm.DevMemOverdriveLevelGet, i))
		put("DevFanRpms", "hcu_fan_rpm", read1(dcgm.DevFanRpms, i))
		put("MemoryPercent", "hcu_vram_percent", read1(dcgm.MemoryPercent, i))
		put("DevBusyPercent", "hcu_util_percent", read1(dcgm.DevBusyPercent, i))
		put("HSLErrorStatus", "hcu_xhcl_error_status", read1(dcgm.HSLErrorStatus, i))
		for n, metric := range []dcgm.RSMITemperatureMetric{dcgm.RSMI_TEMP_CURRENT, dcgm.RSMI_TEMP_CRITICAL, dcgm.RSMI_TEMP_EMERGENCY} {
			put(fmt.Sprintf("GetTempByMetric(%d)", metric), []string{"hcu_temp_edge_current", "hcu_temp_edge_critical", "hcu_temp_edge_emergency"}[n], read2(dcgm.GetTempByMetric, i, metric))
		}
		put("DevOverdriveLevelGet", "hcu_overdrive", read1(dcgm.DevOverdriveLevelGet, i))
		put("EccEnabled", "hcu_ecc_enabled", read1(dcgm.EccEnabled, i))
		put("ShowVoltage", "hcu_voltage_mv", func() error { _, err := dcgm.ShowVoltage([]int{i}); return err })
		put("EncryptionVMStatus", "hcu_encrypted_status", func() error { _, err := dcgm.EncryptionVMStatus(); return err })
		put("DevNodeId", "hcu_node_id", read1(dcgm.DevNodeId, i))
		// metrics_loop.go special cases: ECC/Hylink repeat per family; these
		// PCIe/CU/Wave families instead share one result each in the Exporter.
		for _, metric := range []string{"hcu_ce_count", "hcu_ue_count", "hcu_ce_count_total", "hcu_ue_count_total"} {
			put("EccBlocksInfo", metric, read1(dcgm.EccBlocksInfo, i))
		}
		for _, metric := range []string{"hcu_hylink_send", "hcu_hylink_recv", "hcu_hylink_send_recv"} {
			put("HyLinkStatusByHcuId", metric, read1(dcgm.HyLinkStatusByHcuId, i))
		}
		put("HCUSEUsage", "hcu_se_usage", read1(dcgm.HCUSEUsage, i))
		put("PcieBw", "hcu_pciebw_mb hcu_pcie_receive_mb hcu_pcie_sent_mb", read1(dcgm.PcieBw, i))
		put("HCUCUSampledUsage", "hcu_cu_sampled_usage hcu_cu_util", read2(dcgm.HCUCUSampledUsage, i, sampleMS))
		put("HCUWaveSampledUsage", "hcu_wave_sampled_usage hcu_wave_util", read2(dcgm.HCUWaveSampledUsage, i, sampleMS))
		orderByMetric(tasks[baseStart:])
		// metrics_extra.go: retain the same sensor/memory/link fan-out.
		put("GetDeviceTemperatureInfo", "hcu_sensor_temp", read1(dcgm.GetDeviceTemperatureInfo, i))
		for _, sensor := range []int{0, 1, 2, 11} {
			for n, metric := range []dcgm.RSMITemperatureMetric{dcgm.RSMI_TEMP_MAX, dcgm.RSMI_TEMP_CRITICAL} {
				sensor, metric := sensor, metric
				put(fmt.Sprintf("GetTempBySensor(%d,%d)", sensor, metric), []string{"hcu_sensor_temp_max", "hcu_sensor_temp_critical"}[n], func() error { _, err := dcgm.GetTempBySensor(i, sensor, metric); return err })
			}
		}
		put("DevThrottleFlags", "hcu_throttle", read1(dcgm.DevThrottleFlags, i))
		put("XhclLinkStates", "hcu_xhcl_link_up hcu_xhcl_link_state", read1(dcgm.XhclLinkStates, i))
		for _, dst := range devices {
			if dst.DvInd != i {
				put(fmt.Sprintf("IsP2PAccessible(%d,%d)", i, dst.DvInd), "hcu_link_accessible", read2(dcgm.IsP2PAccessible, i, dst.DvInd))
			}
		}
		put("MemBankEccInfo", "hcu_membank_ecc", read1(dcgm.MemBankEccInfo, i))
		put("UMCBandwidth(32,10)", "hcu_umc_bw_read hcu_umc_bw_write hcu_umc_bw_read_write hcu_umc_chan_bw_read hcu_umc_chan_bw_write hcu_umc_chan_bw_read_write", func() error { _, err := dcgm.UMCBandwidth(i, dcgm.MAX_UMC_CHAN_NUM, 10); return err })
		put("DevPciBandwidth", "hcu_pcie_width hcu_pcie_clock", read1(dcgm.DevPciBandwidth, i))
		put("ShowPcieReplayCount", "hcu_pcie_replay_count", func() error { _, err := dcgm.ShowPcieReplayCount([]int{i}); return err })
		put("PerfLevel", "hcu_perf_level", read1(dcgm.PerfLevel, i))
		put("FanSpeedInfo", "hcu_fan_level hcu_fan_percent", func() error { _, _, err := dcgm.FanSpeedInfo(i); return err })
		put("DevPowerCapRange", "hcu_powercap_range_max hcu_powercap_range_min", func() error { _, _, err := dcgm.DevPowerCapRange(i); return err })
		for _, memType := range []string{"vram", "vis_vram", "gtt"} {
			memType := memType
			put("MemInfo("+memType+")", "hcu_meminfo_used_bytes hcu_meminfo_total_bytes", func() error { _, _, err := dcgm.MemInfo(i, memType); return err })
		}
		put("MemoryReservedPages", "hcu_bad_pages", read1(dcgm.MemoryReservedPages, i))
		put("EccBlocksInfo", "hcu_ras_block_enabled", read1(dcgm.EccBlocksInfo, i))
		// One scheduling unit, keeping the original recv-then-send dependency.
		put("XHCLBandwidth(recv,send,10)", "hcu_xhcl_bw", func() error {
			_, recvErr := dcgm.XHCLBandwidth(i, 0xff, 0, 10)
			_, sendErr := dcgm.XHCLBandwidth(i, 0xff, 1, 10)
			return errors.Join(recvErr, sendErr)
		})
		put("ShowNumaTopology", "hcu_numa_node hcu_numa_affinity", func() error { _, err := dcgm.ShowNumaTopology([]int{i}); return err })
	}
	add("global", "HCUHealthCheck", "hcu_health_status", func() error { _, err := dcgm.HCUHealthCheck(); return err })
	add("global", "ProcessHCUInfo", "hcu_process_vram_used_bytes hcu_process_sdma_used hcu_process_cu_occupancy hcu_process_pasid hcu_process_hcu_percent hcu_process_vram_usage_rate", func() error { _, err := dcgm.ProcessHCUInfo(); return err })
	for _, virtual := range virtuals {
		v := virtual
		scope := fmt.Sprintf("virtual/%d/device/%d", v.VdvInd, v.DvInd)
		add(scope, "Temperature", "vhcu_temp", read1(dcgm.Temperature, v.DvInd))
		add(scope, "HCUClk", "vhcu_sclk", read1(dcgm.HCUClk, v.DvInd))
		add(scope, "VDevBusyPercent", "vhcu_utilizationrate", read1(dcgm.VDevBusyPercent, v.VdvInd))
		add(scope, "VDeviceSingleInfo", "vhcu_usedmemory_bytes", read1(dcgm.VDeviceSingleInfo, v.VdvInd))
		add(scope, "VDeviceSingleInfo", "vhcu_usedmemory_percent", read1(dcgm.VDeviceSingleInfo, v.VdvInd))
		// buildVHCULabels queries this once per virtual device during export.
		add(scope, "GetDeviceId(label)", "", read1(dcgm.GetDeviceId, v.DvInd))
	}
	return tasks
}
