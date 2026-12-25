/*
 * SPDX-License-Identifier: Apache-2.0
 * Copyright (c) 2026 Hygon Information Technology Co., Ltd.
 */
package main

/*
#cgo CFLAGS: -I${SRCDIR}/../../pkg/dcgm/include
#cgo LDFLAGS: -ldl
#include "rocm_smi.h"
#include "driver_caps.h"

// 所有接口从同一份 RSMI 库解析，避免把新版本的符号变成启动依赖。
typedef __typeof__(&rsmi_dev_serial_number_get) serial_fn;

typedef struct {
	__typeof__(&rsmi_init) init;
	__typeof__(&rsmi_shut_down) shutdown;
	__typeof__(&rsmi_num_monitor_devices) count;
	serial_fn serial;
	serial_fn serial_v1;
	__typeof__(&rsmi_dev_unique_id_get) unique_id;
} rsmi_api;

static int load_rsmi(rsmi_api *api) {
	api->init = dcgm_lookup_symbol("rsmi_init");
	api->shutdown = dcgm_lookup_symbol("rsmi_shut_down");
	api->count = dcgm_lookup_symbol("rsmi_num_monitor_devices");
	api->serial = dcgm_lookup_symbol("rsmi_dev_serial_number_get");
	api->serial_v1 = dcgm_lookup_symbol("rsmi_dev_serial_number_get_v1");
	api->unique_id = dcgm_lookup_symbol("rsmi_dev_unique_id_get");
	return api->init && api->shutdown && api->count && api->serial;
}

static rsmi_status_t init_rsmi(rsmi_api *api) { return api->init(0); }
static rsmi_status_t shutdown_rsmi(rsmi_api *api) { return api->shutdown(); }
static rsmi_status_t count_devices(rsmi_api *api, uint32_t *count) { return api->count(count); }

static rsmi_status_t read_serial(serial_fn fn, uint32_t index, char *buf, uint32_t len) {
	return fn(index, buf, len);
}

static rsmi_status_t read_unique_id(rsmi_api *api, uint32_t index, uint64_t *id) {
	return api->unique_id(index, id);
}
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

func readSerial(fn C.serial_fn, index C.uint32_t, name string) string {
	// 旧驱动没有 _v1 时留空，不用普通 SN 代替原始芯片 SN。
	if fn == nil {
		return ""
	}
	var buf [256]C.char
	status := C.read_serial(fn, index, &buf[0], C.uint32_t(len(buf)))
	if status != C.RSMI_STATUS_SUCCESS {
		fmt.Fprintf(os.Stderr, "device[%d] %s: status=%d\n", index, name, status)
		return ""
	}
	buf[len(buf)-1] = 0
	return C.GoString(&buf[0])
}

func printSerials(name string, fn C.serial_fn, count C.uint32_t) {
	fmt.Println(name)
	for i := C.uint32_t(0); i < count; i++ {
		fmt.Printf("device[%d]: %s\n", i, readSerial(fn, i, name))
	}
}

func printUniqueIDs(api *C.rsmi_api, count C.uint32_t) {
	fmt.Println("rsmi_dev_unique_id_get")
	for i := C.uint32_t(0); i < count; i++ {
		var id C.uint64_t
		value := ""
		if api.unique_id != nil && C.read_unique_id(api, i, &id) == C.RSMI_STATUS_SUCCESS {
			// 与 DCGM GetDeviceUniqueId 格式一致，保留驱动成功返回的零值。
			value = fmt.Sprintf("0x%016x", uint64(id))
		}
		fmt.Printf("device[%d]: %s\n", i, value)
	}
}

func printDCGMUniqueIDs(api *C.rsmi_api, count C.uint32_t) {
	fmt.Println("dcgm.GetDeviceUniqueId")
	for i := C.uint32_t(0); i < count; i++ {
		value := ""
		// DCGM 直接调用 RSMI 符号。先检查库是否支持，再独立查询并原样打印。
		if api.unique_id != nil {
			value, _ = dcgm.GetDeviceUniqueId(int(i))
		}
		fmt.Printf("device[%d]: %s\n", i, value)
	}
}

func printBoardSerials() {
	const pattern = "/sys/class/drm/card*/device/board_serial_number"
	fmt.Println("board_serial_number")
	// 按 cat 的顺序原样输出，跳过不存在或不可读的节点。
	paths, _ := filepath.Glob(pattern)
	for _, path := range paths {
		if data, err := os.ReadFile(path); err == nil {
			os.Stdout.Write(data)
		}
	}
}

func run() error {
	var api C.rsmi_api
	if C.load_rsmi(&api) == 0 {
		return fmt.Errorf("无法加载 librocm_smi64.so 或缺少必需的 RSMI 接口")
	}
	if status := C.init_rsmi(&api); status != C.RSMI_STATUS_SUCCESS {
		return fmt.Errorf("rsmi_init: status=%d", status)
	}
	defer C.shutdown_rsmi(&api)

	var count C.uint32_t
	if status := C.count_devices(&api, &count); status != C.RSMI_STATUS_SUCCESS {
		return fmt.Errorf("rsmi_num_monitor_devices: status=%d", status)
	}
	fmt.Printf("NumMonitorDevices: %d\n", count)
	printSerials("rsmi_dev_serial_number_get", api.serial, count)
	fmt.Println("--------------------------------")
	printSerials("rsmi_dev_serial_number_get_v1", api.serial_v1, count)
	fmt.Println("--------------------------------")
	printUniqueIDs(&api, count)
	fmt.Println("--------------------------------")
	printDCGMUniqueIDs(&api, count)
	fmt.Println("--------------------------------")
	printBoardSerials()
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
