/* Copyright (c) 2026 Hygon Information Technology Co., Ltd.
 * SPDX-License-Identifier: Apache-2.0
 * 仅模拟查询返回值；没有初始化、设备查询或设备写入。
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "rocm_smi.h"
#include "dmi_virtual.h"
#include "dmi_mig.h"

static const char *scenario(void) {
    const char *mode = getenv("DCGM_UNSUPPORTED_DEMO_SCENARIO");
    if (!mode || (strcmp(mode, "unsupported") != 0 &&
                  strcmp(mode, "failure") != 0 && strcmp(mode, "success") != 0 &&
                  strcmp(mode, "mixed") != 0)) {
        fprintf(stderr, "Invalid fixture scenario; no device calls were made.\n");
        exit(2);
    }
    return mode;
}

static rsmi_status_t rsmi_result(void) {
    const char *mode = scenario();
    if (strcmp(mode, "success") == 0) return RSMI_STATUS_SUCCESS;
    return strcmp(mode, "failure") == 0 ? RSMI_STATUS_FILE_ERROR : RSMI_STATUS_NOT_SUPPORTED;
}

rsmi_status_t rsmi_dev_id_get(uint32_t device, uint16_t *id) {
    (void)device;
    rsmi_status_t status = rsmi_result();
    *id = status == RSMI_STATUS_SUCCESS ? 0x6210 : 0;
    return status;
}

dmiStatus dmiGetDeviceInfo(int device, dmiDeviceInfo *info) {
    const char *mode = scenario();
    memset(info, 0, sizeof(*info));
    if (strcmp(mode, "success") == 0) {
        strcpy(info->name, "fixture_model");
        info->device_id = device;
        info->compute_unit_count = 120;
        info->global_mem_size = 68719476736ULL;
        return DMI_STATUS_SUCCESS;
    }
    return strcmp(mode, "unsupported") == 0 ? DMI_STATUS_NOT_SUPPORTED : DMI_STATUS_ERROR_NOT_INITIALIZED;
}

rsmi_status_t rsmi_dev_power_profile_presets_get(uint32_t device, uint32_t sensor,
                                               rsmi_power_profile_status_t *info) {
    (void)device;
    (void)sensor;
    memset(info, 0, sizeof(*info));
    rsmi_status_t status = rsmi_result();
    if (status == RSMI_STATUS_SUCCESS) {
        info->current = 1;
        info->available_profiles = 1;
        info->num_profiles = 1;
    }
    return status;
}

rsmi_status_t rsmi_num_monitor_devices(uint32_t *count) {
    *count = 2;
    return RSMI_STATUS_SUCCESS;
}

rsmi_status_t rsmi_dev_df_bandwidth_get(uint32_t device, RSMI_DF_BW_TYPE type,
                                       rsmi_df_bandwidth_info_t *info) {
    (void)device;
    (void)type;
    memset(info, 0, sizeof(*info));
    return rsmi_result();
}

rsmi_status_t rsmi_dev_umc_bandwidth_get(uint32_t device, uint32_t channel, int delay,
                                        rsmi_umc_bandwidth_info_t *info) {
    (void)channel;
    (void)delay;
    memset(info, 0, sizeof(*info));
    info->read_bw[0] = 10;
    if (strcmp(scenario(), "mixed") == 0 && device == 1) return RSMI_STATUS_FILE_ERROR;
    return rsmi_result();
}

rsmi_status_t rsmi_dev_xhcl_bandwidth_get(uint32_t device, uint32_t link, uint8_t direction,
                                         int delay, rsmi_xhcl_bandwidth_info_t *info) {
    (void)device;
    (void)link;
    (void)direction;
    (void)delay;
    memset(info, 0, sizeof(*info));
    return rsmi_result();
}

rsmi_status_t rsmi_dev_memory_reserved_pages_get(uint32_t device, uint32_t *count,
                                               rsmi_retired_page_record_t *records) {
    rsmi_status_t status = rsmi_result();
    // Card 1 exercises the second native call in the unsupported scenario.
    if (!records && device == 1 && status == RSMI_STATUS_NOT_SUPPORTED) {
        *count = 1;
        return RSMI_STATUS_SUCCESS;
    }
    *count = 0;
    return status;
}

rsmi_status_t rsmi_compute_process_info_by_pid_get_v2(uint32_t pid, rsmi_process_info_v2_t *proc) {
    (void)pid;
    memset(proc, 0, sizeof(*proc));
    return rsmi_result();
}

rsmi_status_t rsmi_compute_process_info_get(rsmi_process_info_t *procs, uint32_t *count) {
    *count = rsmi_result() == RSMI_STATUS_SUCCESS ? 0 : 1;
    if (procs && *count != 0) {
        memset(procs, 0, sizeof(*procs));
        procs->process_id = 123;
    }
    return RSMI_STATUS_SUCCESS;
}

rsmi_status_t rsmi_compute_process_info_by_pid_get(uint32_t pid, rsmi_process_info_t *proc) {
    (void)pid;
    memset(proc, 0, sizeof(*proc));
    return rsmi_result();
}

rsmi_status_t rsmi_dev_gpu_clk_freq_get(uint32_t device, rsmi_clk_type_t type,
                                       rsmi_frequencies_t *freq) {
    (void)device;
    (void)type;
    memset(freq, 0, sizeof(*freq));
    freq->num_supported = 1;
    freq->frequency[0] = 1000000000;
    return rsmi_result();
}

nvmlReturn_t nvmlGetSystemMigMode(unsigned int *current_mode, unsigned int *pending_mode) {
    *current_mode = *pending_mode = 0;
    switch (rsmi_result()) {
        case RSMI_STATUS_SUCCESS: return NVML_SUCCESS;
        case RSMI_STATUS_NOT_SUPPORTED: return NVML_ERROR_NOT_SUPPORTED;
        default: return NVML_ERROR_NO_PERMISSION;
    }
}

/* 不替换 rsmi_status_string / dmiGetStatusString，保留本机库的真实错误文本。 */
