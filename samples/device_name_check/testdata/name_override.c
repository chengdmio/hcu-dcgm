/* Copyright (c) 2026 Hygon Information Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 * 测试专用：先调用真实 DMI getter，仅在成功时替换返回结构中的名称。
 * 仅替换成功查询返回的物理卡/虚拟卡名称；保留其他字段，不写入设备配置。
 */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include "dmi_virtual.h"

dmiStatus dmiGetDeviceInfo(int device, dmiDeviceInfo *info) {
    typedef dmiStatus (*getter)(int, dmiDeviceInfo *);
    getter original = (getter)dlsym(RTLD_NEXT, "dmiGetDeviceInfo");
    if (!original) {
        return DMI_STATUS_ERROR_NOT_INITIALIZED;
    }
    dmiStatus status = original(device, info);
    const char *name = getenv("DCGM_NAMECHECK_FIXTURE_NAME");
    if (status == DMI_STATUS_SUCCESS && name && *name) {
        snprintf(info->name, sizeof(info->name), "%s", name);
    }
    return status;
}

// 虚拟卡同样先查真实设备；查询失败时保留原状态，不虚构实例。
dmiStatus dmiGetVDeviceInfo(int device, dmiDeviceInfo *info) {
    typedef dmiStatus (*getter)(int, dmiDeviceInfo *);
    getter original = (getter)dlsym(RTLD_NEXT, "dmiGetVDeviceInfo");
    if (!original) {
        return DMI_STATUS_ERROR_NOT_INITIALIZED;
    }
    dmiStatus status = original(device, info);
    const char *name = getenv("DCGM_NAMECHECK_FIXTURE_NAME");
    if (status == DMI_STATUS_SUCCESS && name && *name) {
        snprintf(info->name, sizeof(info->name), "%s", name);
    }
    return status;
}
