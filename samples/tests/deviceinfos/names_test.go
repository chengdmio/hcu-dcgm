// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package deviceinfos_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

// 覆盖真实 Go/Cgo 转换：移除任一目标函数的归一化调用即应失败。
// 原生查询替身只存在于子进程，不执行 Init、不访问真实硬件。
func TestDeviceNamesNativeNormalization(t *testing.T) {
	if os.Getenv("DCGM_NAME_NORMALIZATION_CHILD") != "1" {
		library := filepath.Join(t.TempDir(), "names_stub.so")
		build := exec.Command("gcc", "-shared", "-fPIC", "-Wall", "-Wextra", "-Werror",
			"-I../../../pkg/dcgm/include", "testdata/native_stub.c", "-o", library)
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build fixture: %v\n%s", err, output)
		}
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, executable, "-test.run=^TestDeviceNamesNativeNormalization$", "-test.v")
		child.Env = append(os.Environ(), "LD_PRELOAD="+library, "DCGM_NAME_NORMALIZATION_CHILD=1")
		output, err := child.CombinedOutput()
		t.Logf("native normalization regression:\n%s", output)
		if err != nil {
			t.Fatalf("normalization subprocess: %v", err)
		}
		return
	}

	t.Setenv("DCGM_DEVICEINFOS_VDEVICES", "1")
	t.Setenv("DCGM_DEVICEINFOS_FAIL_INDEX", "-1")
	t.Setenv("DCGM_DEVICEINFOS_ZERO_INDEX", "-1")
	for _, tc := range []struct{ raw, want string }{
		{"BW200, UBB BW1000", "BW200"},
		{"BW1000 64G", "BW1000"},
		{"BW1000 64G, UBB", "BW1000"},
		{"K100_AI", "K100_AI"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Setenv("DCGM_DEVICEINFOS_NAME", tc.raw)
			t.Run("GetDeviceInfo", func(t *testing.T) {
				info, err := dcgm.GetDeviceInfo(1)
				if err != nil {
					t.Fatal(err)
				}
				if info.Name != tc.want {
					t.Errorf("Name=%q; want %q", info.Name, tc.want)
				}
				if info.DeviceID != 1 || info.ComputeUnitCount != 120 || info.GlobalMemSize != 68702699520 {
					t.Errorf("non-name device fields changed: %+v", info)
				}
			})
			t.Run("VDeviceSingleInfo", func(t *testing.T) {
				info, err := dcgm.VDeviceSingleInfo(1)
				if err != nil {
					t.Fatal(err)
				}
				if info.Name != tc.want || info.SubsystemTypeName != tc.want {
					t.Errorf("Name=%q SubsystemTypeName=%q; want %q", info.Name, info.SubsystemTypeName, tc.want)
				}
				if info.DvInd != 1 || info.VComputeUnitCount != 8 || info.VMemoryTotal != 1073741824 || info.VMemoryUsed != 268435456 || info.ContainerID != 1234 {
					t.Errorf("non-name virtual fields changed: %+v", info)
				}
			})
			t.Run("VDeviceInfos", func(t *testing.T) {
				infos, err := dcgm.VDeviceInfos()
				if err != nil || len(infos) != 2 {
					t.Fatalf("infos=%+v error=%v; want two virtual devices", infos, err)
				}
				for _, info := range infos {
					if info.Name != tc.want || info.SubsystemTypeName != tc.want {
						t.Errorf("device=%d Name=%q SubsystemTypeName=%q; want %q", info.DvInd, info.Name, info.SubsystemTypeName, tc.want)
					}
				}
			})
		})
	}
	t.Setenv("DCGM_DEVICEINFOS_FAIL_INDEX", "1")
	if _, err := dcgm.GetDeviceInfo(1); err == nil {
		t.Error("GetDeviceInfo swallowed native query failure")
	}
	if info, err := dcgm.VDeviceSingleInfo(99); err == nil || info.SubsystemTypeName != "" {
		t.Errorf("nonexistent virtual device: %+v, %v", info, err)
	}
}
