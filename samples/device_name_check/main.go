// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0

// 只读验证名称相关 Go API；每个 API 在独立进程运行，避免原生库崩溃中断整轮检查。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

var apis = []string{
	"NormalizeDevTypeName", "GetDeviceInfo", "DevName", "DevTypeName",
	"DeviceInfos", "GetDeviceByDvInd", "AllDeviceInfos", "CollectDeviceMetrics",
	"VDeviceInfos", "VDeviceSingleInfo",
}

func main() {
	api := flag.String("api", "all", "all（归一化检查）、audit（真实名称分类）或单个接口名")
	device := flag.Int("device", -1, "物理卡索引；-1 检查全部卡，聚合 API 仍查询全机")
	timeout := flag.Duration("timeout", 180*time.Second, "每个接口子进程的超时时间，包含 Init")
	child := flag.Bool("child", false, "内部参数：直接执行单个接口")
	_ = flag.Set("logtostderr", "true")
	flag.Parse()
	if *device < -1 || *timeout <= 0 || (*api != "all" && *api != "audit" && !contains(apis, *api) && !contains(auditAPIs, *api)) || (*child && (*api == "all" || *api == "audit")) {
		flag.Usage()
		os.Exit(2)
	}
	if *child {
		code := run(*api, *device)
		os.Exit(code) // run 返回前已执行 ShutDown。
	}
	selected := apis
	if *api == "audit" {
		selected = auditAPIs
	} else if *api != "all" {
		selected = []string{*api}
	}
	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	passed, failed, skipped := 0, 0, 0
	for _, name := range selected {
		fmt.Printf("\n=== %s ===\n", name)
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		cmd := exec.CommandContext(ctx, executable, "-child", "-api", name, "-device", strconv.Itoa(*device), "-logtostderr")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		start := time.Now()
		err := cmd.Run()
		timedOut := ctx.Err() != nil
		cancel()
		switch {
		case err == nil:
			passed++
			fmt.Printf("RESULT %s PASS elapsed=%s\n", name, time.Since(start).Round(time.Millisecond))
		case !timedOut && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 3:
			skipped++
			fmt.Printf("RESULT %s SKIP（没有可查询的现有实例，未取得名称）\n", name)
		default:
			failed++
			fmt.Printf("RESULT %s FAIL timeout=%t error=%v\n", name, timedOut, err)
		}
	}
	fmt.Printf("\nSUMMARY PASS=%d FAIL=%d SKIP=%d\n", passed, failed, skipped)
	if failed > 0 {
		os.Exit(1)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func run(api string, device int) (code int) {
	fixture := os.Getenv("DCGM_NAMECHECK_FIXTURE_NAME")
	if fixture != "" {
		fmt.Printf("FIXTURE: DMI 名称替换为 %q（仅当前测试进程）\n", fixture)
	}
	if api == "NormalizeDevTypeName" {
		// 固定期望值直接调用真实函数，不依赖当前设备恰好返回带逗号的名称。
		for _, tc := range [][2]string{
			{"BW200, UBB BW1000", "BW200"},
			{"UBB BW1000, extra", "UBB"},
			{"BW200, UBB, extra", "BW200"},
			{"BW200", "BW200"}, {"UBB BW1000", "UBB"},
			{"BW200 , extra", "BW200"},
			{"BW1000 64G", "BW1000"},
			{"BW1000 64G, UBB", "BW1000"},
			{"BW1000,64G UBB", "BW1000"},
			{"BW1000  64G", "BW1000"},
			{"", ""}, {",extra", ""},
		} {
			got := dcgm.NormalizeDevTypeName(tc[0])
			fmt.Printf("input=%q got=%q want=%q\n", tc[0], got, tc[1])
			if got != tc[1] {
				code = 1
			}
		}
		return
	}
	if err := dcgm.Init(); err != nil {
		fmt.Printf("FAIL Init: %v\n", err)
		return 1
	}
	defer func() {
		if err := dcgm.ShutDown(); err != nil {
			fmt.Printf("FAIL ShutDown: %v\n", err)
			code = 1
		}
	}()
	n, err := dcgm.NumMonitorDevices()
	if err != nil || n <= 0 || device >= n {
		fmt.Printf("FAIL NumMonitorDevices count=%d error=%v selected=%d\n", n, err, device)
		return 1
	}
	ids := make([]int, 0, n)
	for i := 0; i < n; i++ {
		if device == -1 || device == i {
			ids = append(ids, i)
		}
	}
	fmt.Printf("device_count=%d selected=%v\n", n, ids)
	if handled, result := auditNames(api, ids); handled {
		return result
	}
	seen := make(map[int]bool)
	// 无注入时与同卡 GetDeviceInfo 基准比较；注入时从已知输入独立计算期望。
	check := func(id int, field, got string) {
		if device != -1 && id != device {
			return
		}
		seen[id] = true
		baseline, err := dcgm.GetDeviceInfo(id)
		if err != nil {
			fmt.Printf("FAIL device=%d baseline GetDeviceInfo: %v\n", id, err)
			code = 1
			return
		}
		want := baseline.Name
		if fixture != "" {
			want, _, _ = strings.Cut(fixture, ",")
			want, _, _ = strings.Cut(want, " ")
		}
		ok := id >= 0 && id < n && want != "" && got == want && !strings.ContainsAny(got, ", ") && baseline.Name == want
		fmt.Printf("device=%d field=%s baseline=%q got=%q want=%q ok=%t\n", id, field, baseline.Name, got, want, ok)
		if !ok {
			code = 1
		}
	}
	checkPhysical := func(info dcgm.PhysicalDeviceInfo) {
		check(info.Device.DvInd, "Device.DevTypeName", info.Device.DevTypeName)
		check(info.Device.DvInd, "Device.SubsystemTypeName", info.Device.SubsystemTypeName)
		for _, virtual := range info.VirtualDevices {
			check(virtual.DvInd, fmt.Sprintf("VirtualDevices[%d].Name", virtual.VdvInd), virtual.Name)
			check(virtual.DvInd, fmt.Sprintf("VirtualDevices[%d].SubsystemTypeName", virtual.VdvInd), virtual.SubsystemTypeName)
		}
	}
	switch api {
	case "GetDeviceInfo", "DevName", "DevTypeName", "GetDeviceByDvInd":
		for _, id := range ids {
			seen[id] = true
			switch api {
			case "GetDeviceInfo":
				var info dcgm.DMIDeviceInfo
				info, err = dcgm.GetDeviceInfo(id)
				fmt.Printf("device=%d DMI_model=%q CU=%d\n", id, info.Name, info.ComputeUnitCount)
				if err == nil {
					check(id, "GetDeviceInfo.Name", info.Name)
				}
			case "DevName":
				var name string
				name, err = dcgm.DevName(id)
				fmt.Printf("device=%d raw_RSMI=%q has_comma=%t\n", id, name, strings.Contains(name, ","))
				if err == nil && name == "" {
					err = fmt.Errorf("empty raw RSMI name")
				}
			case "DevTypeName":
				var name string
				name, _, err = dcgm.DevTypeName(id)
				if err == nil {
					check(id, "DevTypeName", name)
				}
			case "GetDeviceByDvInd":
				var info dcgm.PhysicalDeviceInfo
				info, err = dcgm.GetDeviceByDvInd(id)
				if err == nil {
					if info.Device.DvInd != id {
						code = 1
						fmt.Printf("FAIL requested=%d returned=%d\n", id, info.Device.DvInd)
					}
					checkPhysical(info)
				}
			}
			if err != nil {
				fmt.Printf("FAIL device=%d %s: %v\n", id, api, err)
				code = 1
			}
		}
	case "DeviceInfos":
		var infos []dcgm.DeviceInfo
		infos, err = dcgm.DeviceInfos()
		for _, info := range infos {
			check(info.DvInd, "DevTypeName", info.DevTypeName)
			check(info.DvInd, "SubsystemTypeName", info.SubsystemTypeName)
		}
	case "AllDeviceInfos":
		var infos []dcgm.PhysicalDeviceInfo
		infos, err = dcgm.AllDeviceInfos()
		for _, info := range infos {
			checkPhysical(info)
		}
	case "CollectDeviceMetrics":
		var infos []dcgm.MonitorInfo
		infos, err = dcgm.CollectDeviceMetrics()
		for _, info := range infos {
			check(info.MinorNumber, "SubSystemName", info.SubSystemName)
		}
	case "VDeviceInfos", "VDeviceSingleInfo":
		// 仅查询已经存在的虚拟卡；枚举为空时明确跳过，不创建虚拟卡。
		var infos []dcgm.VDeviceInfo
		infos, err = dcgm.VDeviceInfos()
		selected := 0
		for _, info := range infos {
			if device != -1 && info.DvInd != device {
				continue
			}
			selected++
			fmt.Printf("existing_vdevice=%d physical_device=%d\n", info.VdvInd, info.DvInd)
			if api == "VDeviceSingleInfo" {
				info, err = dcgm.VDeviceSingleInfo(info.VdvInd)
				if err != nil {
					break
				}
			}
			check(info.DvInd, "VDevice.Name", info.Name)
			check(info.DvInd, "VDevice.SubsystemTypeName", info.SubsystemTypeName)
		}
		if err != nil {
			fmt.Printf("FAIL %s: %v\n", api, err)
			return 1
		}
		if selected == 0 {
			return 3
		}
		return code
	}
	if err != nil {
		fmt.Printf("FAIL %s: %v\n", api, err)
		code = 1
	}
	for _, id := range ids {
		if !seen[id] {
			fmt.Printf("FAIL missing device=%d\n", id)
			code = 1
		}
	}
	return
}
