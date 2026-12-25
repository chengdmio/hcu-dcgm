// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"fmt"
	"strings"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

// 只观测真实返回值，不把所有 Name 字段都当作卡型号，也不以逗号判失败。
var auditAPIs = []string{
	"GetDeviceInfo", "DevName", "DevSubsystemName", "ShowProductName",
	"GetDeviceByDvInd", "AllDeviceInfos", "VDeviceSingleInfo", "VDeviceInfos",
	"CardSeriesList", "NormalizeCardSeriesName", "DeviceGetAttributesByIndex",
	"DevBrand", "DevVendorName", "DevVramVendor", "ShowMemVendor",
	"DeviceGetGpuInstanceProfileInfo", "GpuInstanceGetComputeInstanceProfileInfo",
	"ComputeInstanceProfileInfoList", "Compatible",
}

func observeName(device int, field, name string) {
	fmt.Printf("OBSERVE device=%d field=%s name=%q has_comma=%t\n", device, field, name, strings.Contains(name, ","))
}

// 返回 handled=false 时，由原有检查执行该接口；这里只追加原来没有覆盖的查询。
func auditNames(api string, ids []int) (handled bool, code int) {
	handled = true
	queryError := func(id int, err error) {
		fmt.Printf("QUERY_ERROR device=%d api=%s error=%v\n", id, api, err)
		code = 1
	}
	switch api {
	case "DevSubsystemName", "DevBrand", "DevVendorName", "DevVramVendor":
		getters := map[string]func(int) (string, error){
			"DevSubsystemName": dcgm.DevSubsystemName, "DevBrand": dcgm.DevBrand,
			"DevVendorName": dcgm.DevVendorName, "DevVramVendor": dcgm.DevVramVendor,
		}
		for _, id := range ids {
			name, err := getters[api](id)
			observeName(id, api, name)
			if err != nil {
				queryError(id, err)
			}
		}
	case "ShowProductName":
		infos, err := dcgm.ShowProductName(ids)
		if err != nil {
			queryError(-1, err)
		}
		if len(infos) != len(ids) {
			queryError(-1, fmt.Errorf("returned %d rows, expected %d", len(infos), len(ids)))
		}
		for _, info := range infos {
			observeName(info.DeviceID, "CardSeries", info.CardSeries)
			observeName(info.DeviceID, "CardModel", info.CardModel)
			observeName(info.DeviceID, "CardVendor", info.CardVendor)
		}
	case "ShowMemVendor":
		infos, err := dcgm.ShowMemVendor(ids)
		if err != nil {
			queryError(-1, err)
		}
		for _, info := range infos {
			observeName(info.DeviceID, "Vendor", info.Vendor)
		}
	case "CardSeriesList":
		infos, err := dcgm.CardSeriesList()
		if err != nil {
			queryError(-1, err)
		}
		for _, info := range infos {
			observeName(info.DvInd, "SeriesName", info.SeriesName)
		}
	case "NormalizeCardSeriesName":
		version, err := dcgm.Version(dcgm.RSMISwCompFirst)
		fmt.Printf("driver_version=%q error=%v\n", version, err)
		if err != nil {
			queryError(-1, err)
		}
		for _, input := range []string{"K100_AI", "BW200, UBB BW1000"} {
			fmt.Printf("input=%q output=%q（辅助函数的人工输入，非设备返回）\n", input, dcgm.NormalizeCardSeriesName(input))
		}
	case "DeviceGetAttributesByIndex":
		count := 0
		for _, id := range ids {
			_, existing, err := dcgm.AvailableMigDeviceIds(id)
			fmt.Printf("device=%d existing_mig_ids=%v error=%v\n", id, existing, err)
			if err != nil {
				queryError(id, err)
				continue
			}
			if len(existing) == 0 {
				// 未枚举到实例时只探测索引0的getter错误；不把它当成存在的实例。
				info, probeErr := dcgm.DeviceGetAttributesByIndex(id, 0)
				fmt.Printf("DIRECT_PROBE device=%d mig_index=0（未确认实例存在）name=%q error=%v\n", id, info.Name, probeErr)
			}
			for _, migID := range existing {
				info, err := dcgm.DeviceGetAttributesByIndex(id, migID)
				if err != nil {
					queryError(id, err)
					continue
				}
				count++
				observeName(id, fmt.Sprintf("MIG[%d].Name", migID), info.Name)
			}
		}
		if count == 0 && code == 0 {
			return true, 3
		}
	case "DeviceGetGpuInstanceProfileInfo", "GpuInstanceGetComputeInstanceProfileInfo", "ComputeInstanceProfileInfoList":
		count := 0
		for _, id := range ids {
			// 本项目头文件中 GPU/compute profile 均为 0..3，仅查询，不创建实例。
			for profile := uint32(0); profile < 4; profile++ {
				if api == "DeviceGetGpuInstanceProfileInfo" {
					info, err := dcgm.DeviceGetGpuInstanceProfileInfo(id, profile)
					if err != nil {
						queryError(id, fmt.Errorf("profile=%d: %w", profile, err))
						continue
					}
					count++
					observeName(id, fmt.Sprintf("GPUProfile[%d].Name", profile), info.Name)
					continue
				}
				if api == "ComputeInstanceProfileInfoList" {
					for compute := uint32(0); compute < 4; compute++ {
						infos, err := dcgm.ComputeInstanceProfileInfoList(id, profile, compute, 0)
						if err != nil {
							queryError(id, fmt.Errorf("GPU_profile=%d CI_profile=%d: %w", profile, compute, err))
						}
						for _, info := range infos {
							count++
							observeName(id, fmt.Sprintf("ComputeProfiles[GPU=%d,CI=%d].Name", profile, compute), info.Name)
						}
					}
					continue
				}
				instances, err := dcgm.DeviceGetGpuInstancesInfo(id, profile)
				fmt.Printf("device=%d GPU_profile=%d existing_instances=%v error=%v\n", id, profile, instances, err)
				if err != nil {
					queryError(id, err)
					if profile == 0 {
						info, probeErr := dcgm.GpuInstanceGetComputeInstanceProfileInfo(id, 0, 0, 0)
						fmt.Printf("DIRECT_PROBE device=%d GI=0 CI_profile=0（未确认实例存在）name=%q error=%v\n", id, info.Name, probeErr)
					}
					continue
				}
				for compute := uint32(0); compute < 4; compute++ {
					for _, instance := range instances {
						info, err := dcgm.GpuInstanceGetComputeInstanceProfileInfo(id, instance.ID, compute, 0)
						if err != nil {
							queryError(id, err)
							continue
						}
						count++
						observeName(id, fmt.Sprintf("ComputeProfile[GI=%d,CI=%d].Name", instance.ID, compute), info.Name)
					}
				}
			}
		}
		if count == 0 && code == 0 {
			return true, 3
		}
	case "Compatible":
		for _, model := range []string{"K100_AI", "BW200", "BW200, UBB BW1000"} {
			result, err := dcgm.Compatible(model, "6.3.30", "26.04")
			fmt.Printf("人工输入 model=%q returned_CardModel=%q error=%v\n", model, result.CardModel, err)
			if (err != nil) != strings.Contains(model, ",") {
				code = 1
			}
		}
	default:
		return false, 0
	}
	return
}
