/* Copyright (c) 2026 Hygon Information Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 * Query fixtures only: no driver calls, initialization or device writes.
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "rocm_smi.h"
#include "dmi_virtual.h"

rsmi_status_t rsmi_num_monitor_devices(uint32_t *count) {
    *count = 2;
    return RSMI_STATUS_SUCCESS;
}

rsmi_status_t rsmi_dev_pci_id_get(uint32_t device, uint64_t *bdf) {
    *bdf = ((uint64_t)device + 1) << 8;
    return RSMI_STATUS_SUCCESS;
}

rsmi_status_t rsmi_dev_id_get(uint32_t device, uint16_t *id) {
    (void)device;
    *id = 0x6210;
    return RSMI_STATUS_SUCCESS;
}

rsmi_status_t rsmi_dev_subsystem_id_get(uint32_t device, uint16_t *id) {
    return rsmi_dev_id_get(device, id);
}

rsmi_status_t rsmi_dev_serial_number_get(uint32_t device, char *serial, uint32_t len) {
    snprintf(serial, len, "fixture-%u", device);
    return RSMI_STATUS_SUCCESS;
}


rsmi_status_t rsmi_dev_power_cap_get(uint32_t device, uint32_t sensor, uint64_t *power) {
    (void)device;
    (void)sensor;
    *power = 300000000;
    return RSMI_STATUS_SUCCESS;
}

dmiStatus dmiGetDeviceInfo(int device, dmiDeviceInfo *info) {
    const char *fail = getenv("DCGM_DEVICEINFOS_FAIL_INDEX");
    const char *zero = getenv("DCGM_DEVICEINFOS_ZERO_INDEX");
    if (fail && device == atoi(fail)) {
        return DMI_STATUS_ERROR_NOT_INITIALIZED;
    }
    memset(info, 0, sizeof(*info));
    const char *name = getenv("DCGM_DEVICEINFOS_NAME");
    snprintf(info->name, sizeof(info->name), "%s", name ? name : "K100_AI");
    info->device_id = device;
    if (!zero || device != atoi(zero)) {
        info->compute_unit_count = 120;
        info->global_mem_size = 68702699520ULL;
    }
    return DMI_STATUS_SUCCESS;
}

dmiStatus dmiGetVDeviceInfo(int device, dmiDeviceInfo *info) {
    const char *enabled = getenv("DCGM_DEVICEINFOS_VDEVICES");
    if (enabled && *enabled == '1' && device >= 0 && device < 2) {
        const char *name = getenv("DCGM_DEVICEINFOS_NAME");
        memset(info, 0, sizeof(*info));
        snprintf(info->name, sizeof(info->name), "%s", name ? name : "K100_AI");
        info->device_id = device;
        info->compute_unit_count = 8;
        info->global_mem_size = 1073741824ULL;
        info->usage_mem_size = 268435456ULL;
        info->container_id = 1234;
        return DMI_STATUS_SUCCESS;
    }
    return DMI_STATUS_VDEV_NOT_EXIST;
}

dmiStatus dmiGetVDevBusyPercent(int device, int *percent) {
    (void)device;
    *percent = 25;
    return DMI_STATUS_SUCCESS;
}

dmiStatus dmiGetDevBusyPercent(int device, int *percent) {
    return dmiGetVDevBusyPercent(device, percent);
}

dmiStatus dmiGetStatusString(dmiStatus status, const char **message) {
    *message = status == DMI_STATUS_ERROR_NOT_INITIALIZED
        ? "fixture: DMI not initialized" : "fixture: virtual device does not exist";
    return DMI_STATUS_SUCCESS;
}
