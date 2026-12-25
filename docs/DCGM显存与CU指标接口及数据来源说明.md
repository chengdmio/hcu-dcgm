# DCGM 显存与 CU 指标接口及数据来源说明

本文说明 DCGM 显存与计算单元（CU）相关查询接口的 Go 调用入口、C 接口、库内处理逻辑及最终数据来源，供接口开发、监控指标接入和问题排查使用。

Go 调用关系按 2026-11-18 的项目工作区源码核对；库内实现依据已分析的 RSMI/DMI 动态库及截至 2026-11-17 保存的运行时证据。本文记录现有实现，不涉及接口或代码修改。

## 1. 接口与数据来源总览

| 查询内容 | Go 对外接口 | Go 内部包装 | C 接口 | 最终数据来源 |
|---|---|---|---|---|
| 显存总量 | `MemoryTotal` | `rsmiDevMemoryTotalGet` | `rsmi_dev_memory_total_get` | 正常路径读取 DRM sysfs `mem_info_vram_total` |
| 已用显存 | `MemoryUsed` | `rsmiDevMemoryUsageGet` | `rsmi_dev_memory_usage_get` | 正常路径读取 DRM sysfs `mem_info_vram_used` |
| 显存繁忙度 | `MemoryPercent` | `rsmiDevMemoryBusyPercentGet` | `rsmi_dev_memory_busy_percent_get` | 读取 DRM sysfs `mem_busy_percent` |
| GPU 繁忙度 | `DevBusyPercent` | `rsmiDevBusyPercentGet` | `rsmi_dev_busy_percent_get` | 读取 DRM sysfs `gpu_busy_percent` |
| CU 使用率 | `HCUCuUsage` | `rsmiDevCuUsageGet` | `rsmi_dev_cu_usage_get` | 对 `/dev/mkfd` 发 ioctl 获取 wave 信息，再计算活跃 CU 比例 |
| CU 总数 | `DevCuNum` | `rsmiDevCuNumGet` | `rsmi_dev_cu_num_get` | 读取 KFD topology properties，计算 `simd_count / simd_per_cu` |
| DMI 设备 CU 总数 | `GetDeviceInfo` → `ComputeUnitCount` | `dmiGetDeviceInfo` | `dmiGetDeviceInfo` | 非 docker 分支读取初始化缓存；初始化时由 KFD properties 计算 |
| DMI 设备显存总量 | `GetDeviceInfo` → `GlobalMemSize` | `dmiGetDeviceInfo` | `dmiGetDeviceInfo` | 非 docker 分支读取初始化缓存；容量来自 KFD mem_banks 属性 |
| DMI 设备已用显存 | `GetDeviceInfo` → `UsageMemSize` | `dmiGetDeviceInfo` | `dmiGetDeviceInfo` | 非 docker 分支通过 mkfd 查询可用显存，计算总量减可用量 |

前六个 C 接口由 `librocm_smi64` 提供，`dmiGetDeviceInfo` 由 `libhydmi` 提供。显存正常路径以 VRAM 为例，其他内存类型与零值回退见第 4 节。

## 2. 调用层次与数据源分类

```mermaid
flowchart LR
    G["Go 对外接口"] --> W["Go 内部包装 / cgo"]
    W --> R["librocm_smi64"]
    W --> D["libhydmi"]
    R --> S["DRM / KFD sysfs 属性"]
    R --> I["设备 ioctl"]
    D --> C["初始化后的设备信息缓存"]
    S --> C
    D --> I
    D -. "虚拟设备初始化 / 模式分支" .-> V["vdev 配置与虚拟设备信息"]
```

| 数据源类型 | 典型路径或对象 | 含义 |
|---|---|---|
| 驱动导出的属性文件 | `/sys/class/drm/card<drm-card>/device/*`、KFD topology | sysfs 由内核和驱动导出。读取结果是驱动提供的属性或统计值，不是用户编写的配置文件 |
| 驱动查询接口 | `/dev/mkfd`、`/dev/kfd` 的 ioctl | 库通过设备文件描述符向驱动查询结构化数据 |
| 配置文件 | `/etc/vdev/*.conf` | 虚拟设备的资源配置；不能直接解释为物理设备的硬件总资源 |
| 库内缓存 | DMI 初始化后保存的物理设备属性 | 查询从缓存取值，其底层来源仍需追溯到初始化时读取的属性 |

`dvInd` 是 Go/C 接口的设备索引，`drm-card` 是 DRM 卡编号，`kfd-node` 是 KFD 节点编号，三者不能直接视为相同编号。既有两卡验证中，dev0/dev1 分别对应 DRM card1/card2 和 KFD node1/node2；该对应关系仅适用于当时的目标环境。

## 3. Go 与 C 接口声明

### 3.1 Go 对外接口

以下接口均位于 [pkg/dcgm/api.go](../pkg/dcgm/api.go)：

```go
func MemoryTotal(dvInd int) (memoryTotal float64, err error)
func MemoryUsed(dvInd int) (memoryUsed float64, err error)
func MemoryPercent(dvInd int) (busyPercent int, err error)
func DevBusyPercent(dvInd int) (utilizationRate float64, err error)
func HCUCuUsage(dvInd int) (utilizationRate float64, err error)
func DevCuNum(dvInd int) (int, error)
func GetDeviceInfo(dvInd int) (deviceInfo DMIDeviceInfo, err error)
```

| 返回内容 | Go 类型 | 单位 / 口径 |
|---|---|---|
| `MemoryTotal`、`MemoryUsed` | `float64` | 字节；Go 层未换算成 MB、GB 或 GiB |
| `MemoryPercent` | `int` | 显存繁忙百分比，正常范围 0～100 |
| `DevBusyPercent` | `float64` | 驱动提供的 GPU 繁忙百分比，正常范围 0～100 |
| `HCUCuUsage` | `float64` | 活跃 CU 数 / CU 总数 × 100；Go 层保留两位小数 |
| `DevCuNum`、`DMIDeviceInfo.ComputeUnitCount` | `int` | CU 个数 |
| `DMIDeviceInfo.GlobalMemSize`、`UsageMemSize` | `uintptr` | 字节 |

### 3.2 cgo 使用的 C 接口

RSMI 声明来自 [rocm_smi.h](../pkg/dcgm/include/rocm_smi.h)，DMI 声明来自 [dmi_virtual.h](../pkg/dcgm/include/dmi_virtual.h)：

```c
rsmi_status_t rsmi_dev_memory_total_get(
    uint32_t dv_ind, rsmi_memory_type_t mem_type, uint64_t *total);

rsmi_status_t rsmi_dev_memory_usage_get(
    uint32_t dv_ind, rsmi_memory_type_t mem_type, uint64_t *used);

rsmi_status_t rsmi_dev_memory_busy_percent_get(
    uint32_t dv_ind, uint32_t *busy_percent);

rsmi_status_t rsmi_dev_busy_percent_get(
    uint32_t dv_ind, uint32_t *busy_percent);

rsmi_status_t rsmi_dev_cu_usage_get(uint32_t dv_ind, float *percent);

rsmi_status_t rsmi_dev_cu_num_get(uint32_t dv_ind, int *cu_cnt);

dmiStatus dmiGetDeviceInfo(int device_id, dmiDeviceInfo *device_info);
```

C 函数的返回值是状态码，查询结果通过输出指针写回。Go 内部包装将状态码转换为 `error`，再把 C 输出转换为 Go 类型。CU 数量接口在头文件的 C++ 分支声明为 `int&`，本文列出的是 cgo 实际使用的 C 分支 `int*`。

实现定位：显存三个包装与 CU 使用率分别位于 [device_info.go:341](../pkg/dcgm/device_info.go#L341)、[device_info.go:354](../pkg/dcgm/device_info.go#L354)、[device_info.go:367](../pkg/dcgm/device_info.go#L367)、[device_info.go:1119](../pkg/dcgm/device_info.go#L1119)；GPU 繁忙度与 CU 数量位于 [device_status.go:58](../pkg/dcgm/device_status.go#L58)、[device_status.go:401](../pkg/dcgm/device_status.go#L401)；DMI 字段转换位于 [device_info.go:675](../pkg/dcgm/device_info.go#L675)。这些行号对应本次核对的工作区，后续代码变更时应以函数名重新定位。

## 4. 显存容量接口

### 4.1 显存总量：MemoryTotal

```text
MemoryTotal(dvInd)
  → rsmiDevMemoryTotalGet(dvInd, RSMI_MEM_TYPE_FIRST)
  → rsmi_dev_memory_total_get(dv_ind, mem_type, &total)
  → DRM sysfs mem_info_vram_total
```

`RSMI_MEM_TYPE_FIRST` 与 `RSMI_MEM_TYPE_VRAM` 为同一枚举值。C 层返回 `uint64_t` 字节数，内部包装转为 `int64`，对外 `MemoryTotal` 再转为 `float64`，未改变单位。

已分析库通过内部设备属性读取函数选择对应的 sysfs 文件并解析容量。内存类型与文件的对应关系如下，路径前缀均为 `/sys/class/drm/card<drm-card>/device/`：

| 内存类型 | 总量文件 | 已用量文件 |
|---|---|---|
| `VRAM` | `mem_info_vram_total` | `mem_info_vram_used` |
| `VIS_VRAM` | `mem_info_vis_vram_total` | `mem_info_vis_vram_used` |
| `GTT` | `mem_info_gtt_total` | `mem_info_gtt_used` |

**VRAM 零值回退：** 反编译显示，总量读到 0 时调用 `KFDNode::get_total_memory`。该函数读取 `/sys/class/kfd/kfd/topology/nodes/<kfd-node>/mem_banks/<bank>/properties`，解析 `size_in_bytes` 并循环累加。此分支已完成静态分析，尚未通过公共接口强制触发验证；多 bank 的累计结果也未验收。

### 4.2 已用显存：MemoryUsed

```text
MemoryUsed(dvInd)
  → rsmiDevMemoryUsageGet(dvInd, RSMI_MEM_TYPE_FIRST)
  → rsmi_dev_memory_usage_get(dv_ind, mem_type, &used)
  → DRM sysfs mem_info_vram_used
```

正常路径直接读取已用字节数，Go 对外返回 `float64` 字节数。内部包装也支持上表中的 `VIS_VRAM` 和 `GTT`。

**VRAM 零值回退：** 反编译显示，used 读到 0 时通过 `/dev/kfd` ioctl `0xc0104b23` 获取 available，再按 `used = total − available` 计算。读到 0 是该分支的条件，不能将其直接表述为文件读取失败。该回退未在本轮证据中完成运行验证。

### 4.3 组合查询

| Go 接口 | 处理方式 | 返回单位 |
|---|---|---|
| `MemInfo(dvInd, memType)` | 根据 `VRAM`、`VIS_VRAM`、`GTT` 选择类型，依次调用 used 与 total 两个 RSMI 接口 | 两个 `int64` 字节数；返回顺序为 used、total、error |
| `MemoryAvailable(dvInd)` | 分别查询 VRAM total 与 used，然后计算 `total − used` | `int64` 字节数 |

`MemoryAvailable` 是 Go 层的组合计算，不是前述 RSMI 零值回退中的底层 available 查询；两次独立容量读取也不构成原子快照。

## 5. 繁忙度接口

### 5.1 显存繁忙度：MemoryPercent

```text
MemoryPercent(dvInd)
  → rsmiDevMemoryBusyPercentGet(dvInd)
  → rsmi_dev_memory_busy_percent_get(dv_ind, &busy_percent)
  → DRM sysfs mem_busy_percent
```

库读取十进制数并检查上限，正常返回范围为 0～100。该接口返回驱动提供的显存繁忙度；显存容量占用比例则是 `used / total × 100`，两者含义和来源不同。Go 接口名称与部分旧注释中的“内存使用百分比”不足以区分这两个指标，接入时应按本节口径命名。

### 5.2 GPU 繁忙度：DevBusyPercent

```text
DevBusyPercent(dvInd)
  → rsmiDevBusyPercentGet(dvInd)
  → rsmi_dev_busy_percent_get(dv_ind, &busy_percent)
  → DRM sysfs gpu_busy_percent
```

库读取并解析驱动返回值，正常范围为 0～100。Go 层转为 `float64`，未把它重新计算为活跃 CU 比例。本次确认了用户态的取值路径，未继续分析驱动内部的统计公式、采样窗口和刷新周期。

## 6. CU 查询接口

### 6.1 CU 使用率：HCUCuUsage

```text
HCUCuUsage(dvInd)
  → rsmiDevCuUsageGet(dvInd)
  → ensureDevCuUsage()：检查库中是否存在可选符号
  → rsmi_dev_cu_usage_get(dv_ind, &percent)
  → UsageManager::GetCuUse
  → MkfdInterface::GetDevWaveInfo
  → MkfdIoctl：/dev/mkfd，ioctl 0xc0204d11
  → 活跃 CU 数 / GetCuCount 得到的 CU 总数 × 100
```

某个 CU 内存在至少一个活跃 wave 时，该 CU 被计为活跃。该指标描述查询时的 CU 活跃比例，不直接等同于 `gpu_busy_percent` 或显存繁忙度。

Go 层的能力检查通过 `dlopen` / `dlsym` 探测符号；探测成功后，实际取值仍通过直接的 `C.rsmi_dev_cu_usage_get` 调用。符号存在只证明接口入口可找到，不能保证当前设备或运行状态下一定调用成功。

在已分析的库中，计算结果已乘以 100；Go 内部将 `C.float` 转为 `float32`，对外接口转为 `float64` 并保留两位小数，没有再次乘以 100。`device_info.go` 的一处旧注释写作“通常为 0～1”，与该库的既有反编译结论不一致，本文采用已确认的百分数口径。

### 6.2 CU 总数：DevCuNum

```text
DevCuNum(dvInd)
  → rsmiDevCuNumGet(dvInd)
  → rsmi_dev_cu_num_get(dv_ind, &cu_cnt)
  → 构造 UsageManager 并执行 Init
  → MkfdInterface::GetNodeProperties
  → KFD topology properties
  → UsageManager::GetCuCount：simd_count / simd_per_cu
```

库读取 `/sys/devices/virtual/kfd/kfd/topology/nodes/<kfd-node>/properties`，解析 `simd_count` 和 `simd_per_cu`。反编译中的字段写入位置与 `GetCuCount` 的除法操作相互印证。

已保存的两卡验证均为 `simd_count=480`、`simd_per_cu=4`，因此返回 `480 / 4 = 120`。同一节点的 `array_count=8`、`cu_per_simd_array=16` 虽然相乘得到 128，但这不是该库接口使用的计算方式。

独立数量探针每卡调用两次，均重新打开 `/dev/mkfd` 并重读对应 properties，整份跟踪没有 ioctl。这里打开设备文件是库初始化链路的一部分，不能据此判断 CU 数量由 ioctl 返回。

## 7. DMI 设备信息与聚合字段

### 7.1 GetDeviceInfo 的字段映射

```text
GetDeviceInfo(dvInd)
  → dmiGetDeviceInfo(dvInd)             Go 内部包装
  → dmiGetDeviceInfo(device_id, &info)  C 接口
  → Dmvirtual::GetDeviceInfo
```

| C 结构字段 | Go 结构字段 | 非 docker 分支的实现来源 |
|---|---|---|
| `compute_unit_count` | `DMIDeviceInfo.ComputeUnitCount` | 初始化缓存的物理 CU 数，按 KFD `simd_count / simd_per_cu` 计算 |
| `global_mem_size` | `DMIDeviceInfo.GlobalMemSize` | 初始化缓存的物理显存总量，来源于 KFD mem_banks 属性 |
| `usage_mem_size` | `DMIDeviceInfo.UsageMemSize` | 总显存减 `dmkfdGetAvailableMem` 返回的可用量；该查询走 `/dev/mkfd` ioctl `0xc0104d13` |

首次调用经 `pthread_once → dmiInit → Dmvirtual::Init` 触发懒初始化，扫描 KFD 节点并保存设备信息。后续总 CU 和总显存从缓存取值；`usage_mem_size` 仍有运行时查询，因此不能把整个 `GetDeviceInfo` 描述为仅返回静态缓存。

DMI 初始化也会读取 `/etc/vdev/*.conf`。这些配置用于虚拟设备；已分析的 docker 分支从 vdev 读取 cuCount 和 `memLimit << 20`。既有非 docker 验证中，配置里的 `cu_count: 60` 不改变物理接口返回的 120 CU。本文没有容器模式运行证据，不将非 docker 的结果推广到该分支。

### 7.2 上层聚合接口的来源

| Go 聚合接口 / 字段 | 当前实现的取值链路 |
|---|---|
| `DeviceInfos().MemoryTotal` | `GetDeviceInfo().GlobalMemSize`，即 DMI 总显存，转为 `float64` 字节数 |
| `DeviceInfos().ComputeUnit` | `GetDeviceInfo().ComputeUnitCount`，即 DMI CU 总数，转为 `float64` |
| `DeviceStatus().MemoryUsed` | `rsmiDevMemoryUsageGet(..., VRAM)`，即 RSMI 已用显存 |
| `DeviceStatus().UtilizationRate` | `rsmiDevBusyPercentGet`，即 RSMI GPU 繁忙度 |

`MemoryTotal()` 和 `DeviceInfos().MemoryTotal` 虽然都表示总显存，前者直接走 RSMI，后者当前走 DMI。两条路径在既有 K100_AI 验证中数值一致，但库更新后仍需分别核对。

## 8. 调用与结果解释

- 调用方应先完成项目的初始化流程，并使用有效设备索引。本说明未重新验证初始化、设备枚举或虚拟化切换行为。
- `MemoryPercent`、`HCUCuUsage`、`DevCuNum`、`GetDeviceInfo` 会向上传递内部包装的错误。当前 `MemoryTotal`、`MemoryUsed`、`DevBusyPercent` 会丢弃内部查询错误，`DeviceInfos` 未传播 `GetDeviceInfo` 的错误，`DeviceStatus` 也未传播已用显存和 GPU 繁忙度的查询错误；因此这些接口返回 `err == nil` 不能单独证明底层查询成功。
- 查询 API 仍可能打开设备为 O_RDWR，或访问库自己的锁和缓存文件。既有 CU 使用率记录包含 `/dev/shm/rocm_smi_card*` 缓存，不能把查询等同于完全没有文件副作用。
- 本文只解释上述接口。其他时间窗口利用率、虚拟设备忙碌率或命令行展示项，应按各自接口重新确认来源。

## 9. 验证依据与适用范围

### 9.1 已保存的运行结果

验证环境为 worker-200 的两张 K100_AI。以下数值来自已保存的 2026-11-17 交接与证据，本次文档整理没有重新执行硬件探针。

| 验证项 | dev0 | dev1 | 证据含义 |
|---|---:|---:|---|
| RSMI / DMI 总显存 | 68702699520 字节 | 68702699520 字节 | 既有查询结果一致 |
| RSMI 已用显存快照 | 2150400 字节 | 1223200768 字节 | 正常 sysfs 路径；属于当时快照 |
| 显存繁忙度快照 | 0% | 18% | 来自 `mem_busy_percent` |
| GPU 繁忙度快照 | 0% | 99% | 来自 `gpu_busy_percent` |
| CU 总数独立查询 | 两次均为 120 | 两次均为 120 | 四次 ret=0，均读到 480 / 4，未出现 ioctl |
| CU 使用率取数 | wave ioctl 成功 | wave ioctl 成功 | 已观测 `0xc0204d11` 成功；本表不提供未保留的使用率数值 |

### 9.2 库版本与验证边界

库内实现结论限定于下列样本；2026-11-18 整理文档时再次核对，两份文件的 SHA-256 仍与原证据一致：

```text
librocm_smi64.so.2.8
SHA-256: 06d41c9dc311bcfb16ced5c64b82bcab9f43d701656589272e158990a4e6e08b

libhydmi.so.1.5
SHA-256: 158610ab36e5a8a33ab9c87244c24641a6743e48914d0d8a93fe5723b0bf2b2a
```

部署位置为 `/opt/hyhal/lib/`。更换库、驱动、硬件或容器模式后，需重新确认适用性。当前证据能够说明用户态库的数据来源与已执行路径，不能完整恢复原始源码的注释、变量名和设计意图，也未证明驱动内部的统计公式。

尚未完成运行验证的范围包括：显存零值回退、多 mem_bank 累计、DMI docker 分支；偶发首调错误的根因也未诊断。部分内存类型的路径由反编译确认，本表运行数据主要覆盖 VRAM，不能视为所有类型均已实测。

Go 源码可从 [api.go](../pkg/dcgm/api.go)、[device_info.go](../pkg/dcgm/device_info.go)、[device_status.go](../pkg/dcgm/device_status.go)、[driver_caps.go](../pkg/dcgm/driver_caps.go) 及 [structs.go](../pkg/dcgm/structs.go) 追溯。库内实现与原始证据见[指标来源知识文档](knowledge/concepts/dcgm/RSMI_DMI_MetricDataSources.md)、[证据目录与复测说明](project_notes/sessions/2026-11-17-rsmi-dmi-evidence/README.md)及[原始交接](project_notes/session-handoff-20261117-rsmi-dmi-reverse.md)。五个原始 RSMI 指标与 DMI 的早期静态细节来自交接，六份单独保存的反编译记录覆盖 CU 数量、属性解析及显存容量叶子函数。
