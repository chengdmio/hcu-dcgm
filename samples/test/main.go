/*
 * SPDX-License-Identifier: Apache-2.0
 * Copyright (c) 2026 Hygon Information Technology Co., Ltd.
 */
package main

import (
	"flag"
	"fmt"

	"github.com/golang/glog"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

func main() {
	flag.Parse()
	defer glog.Flush()

	if err := dcgm.Init(); err != nil {
		glog.Errorf("init dcgm failed: %v", err)
		return
	}
	defer func() {
		if err := dcgm.ShutDown(); err != nil {
			glog.Errorf("shutdown dcgm failed: %v", err)
		}
	}()

	num, err := dcgm.NumMonitorDevices()
	if err != nil {
		glog.Errorf("get monitor number failed: %v", err)
		return
	}
	glog.Infof("card num: %d", num)

	// for i := 0; i < num; i++ {
	// 	testMemoryUsed(i)
	// }

	testDeviceInfos()
}

// testDeviceInfos 测试 dcgm.DeviceInfos()：
//
// 一次性返回所有物理设备的静态信息列表（设备索引、序列号、型号、PCI 总线号、
// 显存总量、功率上限、计算单元数、虚拟卡数量），失败时返回错误。
// 内部依次调用 RSMI/DMI：rsmi_dev_id_get、dmi_get_device_info、dmi_get_v_device_info 等。
func testDeviceInfos() {
	fmt.Println()
	fmt.Println("===== DeviceInfos demo =====")

	deviceInfos, err := dcgm.DeviceInfos()
	if err != nil {
		fmt.Printf("[DeviceInfos] ERROR: %v\n", err)
		return
	}

	fmt.Printf("[DeviceInfos] OK, device count: %d\n", len(deviceInfos))
	for _, info := range deviceInfos {
		fmt.Println()
		fmt.Printf("----- device %d -----\n", info.DvInd)
		fmt.Printf("  DeviceId:         %s\n", info.DeviceId)
		fmt.Printf("  DevType:          %s\n", info.DevType)
		fmt.Printf("  DevTypeName:      %s\n", info.DevTypeName)
		fmt.Printf("  SubsystemTypeId:  %s\n", info.SubsystemTypeId)
		fmt.Printf("  SubsystemTypeName:%s\n", info.SubsystemTypeName)
		fmt.Printf("  PciBusNumber:     %s\n", info.PciBusNumber)
		fmt.Printf("  PowerTotal:       %.2f W\n", info.PowerTotal)
		fmt.Printf("  MemoryTotal:      %.0f bytes (%.2f GiB)\n", info.MemoryTotal, info.MemoryTotal/1024/1024/1024)
		fmt.Printf("  ComputeUnit:      %.0f\n", info.ComputeUnit)
		fmt.Printf("  VDeviceCount:     %d\n", info.VDeviceCount)
	}
}

// testMemoryUsed 测试 dcgm.MemoryUsed(dvInd)：
//
// 调用 RSMI `rsmi_dev_memory_usage_get(dvInd, RSMI_MEM_TYPE_FIRST)`，
// 返回设备当前显存使用量（字节），失败时返回错误。
func testMemoryUsed(dvInd int) {
	fmt.Println()
	fmt.Printf("===== device %d =====\n", dvInd)

	memoryUsed, err := dcgm.MemoryUsed(dvInd)
	if err != nil {
		fmt.Printf("[MemoryUsed] device=%d ERROR: %v\n", dvInd, err)
		return
	}

	fmt.Printf("[MemoryUsed] device=%d OK\n", dvInd)
	fmt.Printf("  MemoryUsed: %.0f bytes\n", memoryUsed)
	fmt.Printf("  MemoryUsed: %.2f MiB\n", memoryUsed/1024/1024)
	fmt.Printf("  MemoryUsed: %.2f GiB\n", memoryUsed/1024/1024/1024)
}

// testDeviceInfoVsMemoryTotal 对比打印两个接口的结果（旧 demo，暂时注释保留）：
//  1. dmiGetDeviceInfo(dvInd) —— DMI 接口，返回 DMIDeviceInfo（含 ComputeUnitCount、
//     GlobalMemSize、UsageMemSize 等）。pkg/dcgm 内为未导出函数，这里通过导出包装
//     dcgm.GetDeviceInfo(dvInd) 调用。
//  2. rsmiDevMemoryTotalGet(dvInd, RSMI_MEM_TYPE_FIRST) —— RSMI 接口，返回显存总量。
//     同样为未导出函数，通过导出包装 dcgm.MemoryTotal(dvInd) 调用
//     （内部即 rsmiDevMemoryTotalGet(dvInd, RSMI_MEM_TYPE_FIRST)）。
//
// func testDeviceInfoVsMemoryTotal(dvInd int) {
// 	fmt.Println()
// 	fmt.Printf("===== device %d =====\n", dvInd)
//
// 	// 1. dmiGetDeviceInfo(dvInd)
// 	info, err := dcgm.GetDeviceInfo(dvInd)
// 	if err != nil {
// 		fmt.Printf("[dmiGetDeviceInfo] device=%d ERROR: %v\n", dvInd, err)
// 	} else {
// 		fmt.Printf("[dmiGetDeviceInfo] device=%d OK\n", dvInd)
// 		fmt.Printf("  Name:              %s\n", info.Name)
// 		fmt.Printf("  DeviceID:          %d\n", info.DeviceID)
// 		fmt.Printf("  ComputeUnitCount:  %d\n", info.ComputeUnitCount)
// 		fmt.Printf("  GlobalMemSize:     %d bytes\n", info.GlobalMemSize)
// 		fmt.Printf("  UsageMemSize:      %d bytes\n", info.UsageMemSize)
// 	}
//
// 	// 2. rsmiDevMemoryTotalGet(dvInd, RSMI_MEM_TYPE_FIRST)
// 	memTotal, err := dcgm.MemoryTotal(dvInd)
// 	if err != nil {
// 		fmt.Printf("[rsmiDevMemoryTotalGet] device=%d ERROR: %v\n", dvInd, err)
// 	} else {
// 		fmt.Printf("[rsmiDevMemoryTotalGet] device=%d OK\n", dvInd)
// 		fmt.Printf("  MemoryTotal (RSMI_MEM_TYPE_FIRST): %.0f bytes\n", memTotal)
// 	}
// }

// 以下为原 samples/test 中与本次对比验证无关的代码，暂时注释保留。

// testDiscoverInterconnectTopology 打印设备互联拓扑矩阵。
//
// func testDiscoverInterconnectTopology() {
// 	fmt.Println("===== DiscoverInterconnectTopology demo =====")
//
// 	matrix, err := dcgm.DiscoverInterconnectTopology()
// 	if err != nil {
// 		fmt.Printf("DiscoverInterconnectTopology ERROR: %v\n", err)
// 		return
// 	}
// 	fmt.Printf("HCU count: %d\n", matrix.DeviceCount)
// 	if matrix.DeviceCount == 0 {
// 		fmt.Println("No HCU devices found.")
// 		return
// 	}
//
// 	// 行为源设备，列为目标设备；单元格直接展示接口返回的链路类型和权重。
// 	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
// 	fmt.Fprint(w, "src/dst")
// 	for dst := 0; dst < matrix.DeviceCount; dst++ {
// 		fmt.Fprintf(w, "\tHCU%d", dst)
// 	}
// 	fmt.Fprintln(w)
// 	for src := 0; src < matrix.DeviceCount; src++ {
// 		fmt.Fprintf(w, "HCU%d", src)
// 		for dst := 0; dst < matrix.DeviceCount; dst++ {
// 			if src == dst {
// 				fmt.Fprint(w, "\tX")
// 				continue
// 			}
// 			link := matrix.Matrix[src][dst]
// 			fmt.Fprintf(w, "\t%s(%d)", link.LinkType, link.Weight)
// 		}
// 		fmt.Fprintln(w)
// 	}
// 	if err := w.Flush(); err != nil {
// 		glog.Errorf("print interconnect topology matrix failed: %v", err)
// 	}
// 	fmt.Println("Rows: source HCU; columns: destination HCU; cells: LinkType(Weight); X: self.")
// }

// 进程信息查询（原 main 逻辑，与本次对比验证无关）。
//
// processes, err := dcgm.ProcessHCUInfo()
// if err != nil {
// 	// ProcessHCUInfo 可能返回部分成功结果；先记录错误，继续打印已有结果。
// 	glog.Errorf("get process info failed: %v", err)
// }
//
// for _, process := range processes {
// 	glog.Infof("process id: %d, gpu index: %v", process.ProcessID, process.MinorNumbers)
// }

// 以下为更早版本的设备指标测试，继续保持注释。

// import "C"
// import (
// 	"fmt"
//
// 	"github.com/goccy/go-json"
//
// 	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
// )
//
// func oldDeviceMetricsDemo() {
// 	fmt.Println("===== DevGpuMetricsInfo demo =====")
// 	fmt.Println("Testing devices: 0, 1")
//
// 	if err := dcgm.Init(); err != nil {
// 		fmt.Printf("dcgm.Init ERROR: %v\n", err)
// 		return
// 	}
// 	defer func() {
// 		if err := dcgm.ShutDown(); err != nil {
// 			fmt.Printf("dcgm.ShutDown ERROR: %v\n", err)
// 		}
// 	}()
//
// 	for _, dvInd := range []int{0, 1} {
// 		testDevThrottleFlags(dvInd)
// 		testDevGpuMetricsInfo(dvInd)
// 	}
//
// 	fmt.Println("===== DCGM demo finished =====")
// }
//
// func testDevGpuMetricsInfo(dvInd int) {
// 	fmt.Println()
// 	fmt.Printf("[DevGpuMetricsInfo] device=%d\n", dvInd)
// 	fmt.Println("  RSMI: rsmi_dev_gpu_metrics_info_get")
//
// 	metrics, err := dcgm.DevGpuMetricsInfo(dvInd)
// 	if err != nil {
// 		fmt.Printf("  RESULT: ERROR: %v\n", err)
// 		return
// 	}
//
// 	data, err := json.MarshalIndent(metrics, "  ", "  ")
// 	if err != nil {
// 		fmt.Printf("  RESULT: received metrics, JSON serialization failed: %v\n", err)
// 		return
// 	}
//
// 	fmt.Println("  RESULT: OK")
// 	fmt.Println(string(data))
// }
//
// func testDevThrottleFlags(dvInd int) {
// 	fmt.Println()
// 	fmt.Printf("[DevThrottleFlags] device=%d\n", dvInd)
// 	fmt.Println("  RSMI: rsmi_dev_gpu_metrics_info_get")
//
// 	flags, err := dcgm.DevThrottleFlags(dvInd)
// 	if err != nil {
// 		fmt.Printf("  RESULT: ERROR: %v\n", err)
// 		return
// 	}
//
// 	data, err := json.MarshalIndent(flags, "  ", "  ")
// 	if err != nil {
// 		fmt.Printf("  RESULT: received flags, JSON serialization failed: %v\n", err)
// 		return
// 	}
//
// 	fmt.Println("  RESULT: OK")
// 	fmt.Println(string(data))
// }
