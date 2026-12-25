# DCGM 显存与 CU 指标数据来源概要

以下结论来自已分析的 `librocm_smi64.so.2.8`、`libhydmi.so.1.5` 及既有运行记录。显存以 VRAM 为例，DMI 按非 docker 的物理设备路径说明。

| 指标 | Go 接口 / 字段 | 对应 C 接口 | 对应命令 | 数据来源 |
|---|---|---|---|---|
| 显存总量 | `MemoryTotal()` | `rsmi_dev_memory_total_get` | `hy-smi -d 0 --showmeminfo VRAM` | 正常读取 sysfs `mem_info_vram_total` |
| 已用显存 | `MemoryUsed()` | `rsmi_dev_memory_usage_get` | `hy-smi -d 0 --showmeminfo VRAM` | 正常读取 sysfs `mem_info_vram_used` |
| 显存繁忙度 | `MemoryPercent()` | `rsmi_dev_memory_busy_percent_get` | `cat /sys/class/drm/card<卡号>/device/mem_busy_percent` | 读取 sysfs `mem_busy_percent`，不是显存容量占用比例 |
| GPU 繁忙度 | `DevBusyPercent()` | `rsmi_dev_busy_percent_get` | `cat /sys/class/drm/card<卡号>/device/gpu_busy_percent` | 读取 sysfs `gpu_busy_percent` |
| CU 使用率 | `HCUCuUsage()` | `rsmi_dev_cu_usage_get` | 参考：`hy-smi -d 0 -u` | 对 `/dev/mkfd` 发 ioctl `0xc0204d11` 获取 wave 信息，计算活跃 CU 数 / 总 CU 数 × 100 |
| CU 总数 | `DevCuNum()` | `rsmi_dev_cu_num_get` | `hy-smi -d 0 --showcunum` | 读取 KFD `properties`，计算 `simd_count / simd_per_cu`；既有实测为 480 / 4 = 120 |
| DMI CU 总数 | `GetDeviceInfo().ComputeUnitCount` | `dmiGetDeviceInfo` | `hy-smi virtual -d 0 --show-device-info` | 初始化时读取 KFD `properties` 并计算 CU 数，查询时返回缓存 |
| DMI 显存总量 | `GetDeviceInfo().GlobalMemSize` | `dmiGetDeviceInfo` | `hy-smi virtual -d 0 --show-device-info` | 初始化时读取 KFD `mem_banks/*/properties` 的 `size_in_bytes`，查询时返回缓存 |
| DMI 已用显存 | `GetDeviceInfo().UsageMemSize` | `dmiGetDeviceInfo` | `hy-smi virtual -d 0 --show-device-info` | 对 `/dev/mkfd` 发 ioctl `0xc0104d13` 获取可用显存，再计算总量 − 可用量 |

说明：

- 命令中的 `0` 为物理设备索引示例，`<卡号>` 需替换为实际 DRM 编号；`--showmeminfo VRAM` 同时展示显存总量和已用量。未确认独立同口径 hy-smi 命令的繁忙度指标，列出同来源的 sysfs 读取命令。
- 命令与接口按查询指标对照，不保证调用链完全相同：`-u/--showuse` 可能走 hy-smi 内置 MKFD，因此标为参考；`--showmemuse` 计算 used / total × 100，不能对应 `MemoryPercent()` 的显存繁忙度。
- 表中的 DRM sysfs 文件位于 `/sys/class/drm/card<卡号>/device/`；KFD 属性位于 `/sys/devices/virtual/kfd/kfd/topology/nodes/<节点>/`。这些是驱动导出的属性或统计值，不是用户配置文件；设备索引与上述目录编号需分别映射。
- `/etc/vdev/*.conf` 用于虚拟设备配置，不是上述物理 CU 总数的直接来源。当前 `DeviceInfos()` 中的总显存和总 CU 都取自 DMI，分别对应 `GlobalMemSize` 和 `ComputeUnitCount`。
- VRAM 零值回退属于特殊路径：总量改读 KFD mem_banks；已用量通过 `/dev/kfd` ioctl `0xc0104b23` 查询可用量后计算。这些回退仅有静态分析结论，未完成运行验证。
- 已有运行验证覆盖两张 K100_AI；多 mem_bank 和 DMI docker 分支未实测，驱动内部的繁忙度统计公式及采样窗口也未确认。

调用链、函数原型和原始证据见[详细说明](DCGM显存与CU指标接口及数据来源说明.md)。
