# DCU DCGM 下一阶段开发规划：对照 NVIDIA DCGM 4.8.0

2026-12-23 · 前期调研 · [可筛选的功能评估、底层接口与源码索引](DCGM对标与下一阶段开发清单-20261223.xlsx)

**调研请先读 [NVIDIA 全功能调研与 DCU 对齐评估](NVIDIA-DCGM全功能调研与DCU对齐评估-20261223.md)**。该文以 NVIDIA 4.8.0 为主线，逐项评估 12 类、134 项能力。本文保留 DCU 底层证据和候选开发方案，21 项建议不是已确认的版本范围。

## 1. 建议先定的三件事

**第一阶段先让不同调用方拿到同一张卡、同一时间窗、能解释的结果。** 当前 DCGM 能查设备、采指标、设策略、跑诊断，问题集中在这些能力怎样组合。例：运维同时开温度和带宽监控，同进程对同一实体的后一次 Watch 会替换前一次；查询 PCIe 总量、发送、接收会发起三次采样，三列可能来自不同时间窗。先解决身份、兼容性、采样共享和失败语义，才有可靠的历史、告警和作业报表。

**第二阶段围绕三个用户问题交付。** ① 这张卡现在适不适合接新作业，依据是什么？② 训练慢时，瓶颈在计算、显存、卡间还是跨机？③ 作业结束后，能否查到峰值显存、异常时间和受影响的设备？对应交付健康事件、分级诊断和作业统计；优先做只读建议，自动恢复另立项。

**同时向底层团队要两类证据。** 第一类是已有接口在哪些卡、驱动和权限组合下能读，单位和采样窗是什么；第二类是目前缺少的端口错误、可靠事件流、性能计数器和分区归属。先约 BW 测试机和驱动窗口，不让这条线阻塞纯软件工作。

| 判定 | 如何使用 |
|---|---|
| 可做 | 现有代码、操作系统或已有读取链足以开始开发；仍要做回归和实卡验收。 |
| 验证 | 有头文件、导出符号、工具或文档，但指定卡和版本的可用性未证实。先做小样。 |
| 协同 | 需要驱动、DTK、硬件、固件、调度或平台团队提供语义、接口或测试环境。 |
| 专属 | NVIDIA 特有的对象或协议不在 DCU 上原样交付。相同运维目标可有本地方案。 |
| 待证 | 资料不足以判断物理能力。只有 SKU 规格或硬件团队确认不存在，才对该卡标为“不适用”。 |

表格中 01–21 对应 Excel 开发清单。建议 **01–06 作为首个里程碑，14–17 先行调研**。其余按依赖进入后续版本。未按人数估工期，避免把等硬件和接口的时间算成纯开发时间。

## 2. 对照基线与架构

| 对象 | 核对版本与入口 | 结论边界 |
|---|---|---|
| [NVIDIA/DCGM](https://github.com/NVIDIA/DCGM/tree/1af5aebcfd6ba86c99088ef3d3cb3c8041b36c54) | master，4.8.0，`1af5aebcfd6b`；[本机入口](/home/chengdm/nvidia-dcgm/DCGM) | C API、主机引擎、缓存、模块、dcgmi、NVVS、测试。公开字段或插件入口不保证所有实现、厂商工具、每代卡均可用。 |
| [NVIDIA/go-dcgm](https://github.com/NVIDIA/go-dcgm/tree/53a164a78541af1d42c37d1655d810455911d627) | main，v1.4802.1，`53a164a78541`；[本机入口](/home/chengdm/nvidia-dcgm/go-dcgm) | `hack/versions.env` 对应 DCGM 4.8.0 包修订 2。是 CGO 绑定、会话管理、值转换和示例；REST 是样例，Exporter 是独立项目。两个仓库不重复计算能力。 |
| [DCU 原项目](../pkg/dcgm/) | master，`ab9f54cce5f0` 加当日工作区；含 api.go、device_info.go、structs.go 等未提交变化 | 按实有文件检查，不推定已发布。共享登记关键文件较旧；graphify 不可用，采用导航、源码和头文件核查。 |
| worker-200 | hycu `6.4.0-V1.7.5`；两张卡 device/subsystem 均为 `0x6210`，项目表对应 K100_AI；KFD 两计算节点 `gfx_target_version=90208`；DTK 指向 `/opt/dtk-26.04` | sysfs、文件与动态符号只读核查。磁盘库为 librocm_smi64.so.2.8、libhydmi.so.1.5、libhydmi_mig.so.1.3；不是已加载库证明，未做压力、故障注入、写卡或跨机测试。 |

两仓库为默认分支浅克隆，实际位于 `/public/chengdm/nvidia-dcgm/{DCGM,go-dcgm}`，同级入口 `/home/chengdm/nvidia-dcgm` 指向该共享目录。下文 N = NVIDIA/DCGM，G = NVIDIA/go-dcgm 的 pkg/dcgm，D = 本项目 pkg/dcgm。

- **NVIDIA**：[Go Init](/public/chengdm/nvidia-dcgm/go-dcgm/pkg/dcgm/api.go:19) 支持 Embedded（进程内）、Standalone（连接已有服务）、StartHostengine（应用拉起并回收独立子进程）。后两种都使用独立引擎。引擎维护实体、字段、订阅、缓存和模块，依赖 NVML 等底层组件。可参考 [C 入口](/public/chengdm/nvidia-dcgm/DCGM/dcgmlib/dcgm_agent.h)、[缓存实现](/public/chengdm/nvidia-dcgm/DCGM/dcgmlib/src/DcgmCacheManager.cpp)。
- **DCU**：Go 包直接封装 RSMI、DMI、hydmi_mig，也读 sysfs/KFD、调用 hy-smi 和专项工具；[CLI](../pkg/cmd/cli/) 和 [HTTP](../pkg/service/router/router.go) 暴露部分功能。各进程直接 import Go 包时，各有自己的内存。先完善进程内采样，后验证可选节点服务，保留现有直接调用。无须先重写 C++ 引擎。

## 3. 功能矩阵：按使用场景拆分

### 3.1 数据与管理

| NVIDIA 功能及核查入口 | DCU 当前实际路径 | 差距、开发判断与任务 |
|---|---|---|
| 引擎生命周期、嵌入/远端连接、版本查询，N dcgm_agent.h、G hostengine.go | Init/ShutDown，Gin 服务，CLI，各自初始化 | **可做 01/13**：就绪状态、库路径与版本、重连和快照协议；驱动 attach/detach 不直接套用，需另证上下文释放。 |
| 模块状态、禁用列表、日志级别、CPU/内存自审计，N modules/introspect | 日志和具体 API，未见等价模块控制面 | **可做 06**：分采集器报运行状态、失败率、耗时、内存与积压，支持停用可选采集。 |
| 发现、支持设备与设备属性，G GetDeviceIdentity/GetDeviceInfo | GetDeviceInfo、DeviceInfos、DevTypeID、DevSubsystemId、GetDeviceId、GetDeviceUniqueId | **可做 02**：分离芯片 SN、板 SN、Unique ID、BDF、运行索引；保留原始值、来源和缺失原因。 |
| 多实体和父子层级，N dcgm_fields.h 中 DCGM_FE_* | D group.go 已有多类枚举，field_values.go 实际分发 HCU/VHCU | **可做 02/03，协同 19**：给链路、实例建立稳定键；CPU/网卡按需扩展，不以枚举代表已采集。 |
| Group 与 Field Group 增删查，G GroupAllGPUs、FieldGroupCreate | D group.go、field_group.go 和 HTTP 均有 | **已有，补 02/04**：组成员变更与订阅同步、并发和错误回滚，重排后验证不会选错卡。 |
| 字段类型、单位、值状态和实体适用性，G fields.go、value_state.go | FieldMeta 只有 ID、名称、实体层级，样本主要 float64、时间戳和 Err | **可做 03**：整数计数、字符串、单位、窗口、状态、来源、父卡继承。保留旧 ABI 和字段号。 |
| Watch/Unwatch、更新与共享缓存，N DcgmCacheManager.cpp | D field_group.go:322/345/418，默认 3 秒、2 样本；单实体一 watcher | **可做 04**：独立订阅句柄、合并可共享采集、上限和背压，慢调用不占读锁。 |
| 当前值、增量历史、统计摘要，G GetValuesSince、GetFieldSummary | 已有单/多实体 Latest，内部保存样本；未见同级公开历史/摘要 API | **可做 07**：时间范围、增量游标、缺口和摘要；不在进程内做无限历史库。 |
| 普通监控与 dmon、profile | D api.go 独立 getter 丰富；CLI dmon、idmon、profile 走不同集合 | **可做 03**：统一目录及元数据，CLI/HTTP/Exporter 按需选择；避免外部重复拼接。 |
| PID 信息、WatchPidFields，G process_info.go | ProcessInfoByPid、ProcessInfoByDevice、ProcessHCUInfo，含 PID、设备关系、显存、部分 CU 信息 | **可做 10，验证 14**：保留时间序列和进程启动时间；短进程、容器命名空间、退出后计数要另证。 |
| 作业 Start/Stop/GetStats/Remove，G job_stats.go | 可拼接设备组、进程和指标，未见完整作业生命周期 | **可做 10，协同 19**：先统计指定设备在时间段内的表现；精确到 PID/实例的用量另立约束。 |
| 目标配置/当前配置、Enforce、功率档，G ConfigGet/Set/Enforce | D device_config.go 保存和应用功率上限、性能级别、超频、低功耗和延时；另有时钟、风扇 API | **可做 12**：组级只读差异、范围、权限、操作结果；写后回读与恢复另验。配置文件当前用 DvInd，重排应拒绝错误回放。 |
| 兼容性和测试注入，N nvml-injection、G CreateFakeEntities/InjectFieldValue | D 测试、[原生桩](../samples/tests/deviceinfos/testdata/native_stub.c)、诊断结果解析 | **可做 06**：统一可回放样本与虚拟实体；软件模拟区别于真实 InjectRasError，常规 CI 只用前者。 |

### 3.2 健康、治理、互联与虚拟化

| NVIDIA 功能及核查入口 | DCU 当前实际路径 | 差距、开发判断与任务 |
|---|---|---|
| 后台健康监控与分组事件，N modules/health/DcgmHealthWatch.cpp | D health.go 有 NUMA、PCIe、功率、显存、温度、性能、ECC、使用率；HCUHealthCheck 另调 hy-smi --healthcheck | **可做 08**：区分瞬时巡检、持续监控和调度意见。返回首次/末次、证据值、严重度和恢复条件；无法采集不算健康。 |
| XID、恢复建议、驱动及互联事件 | ShowEvents/PrintEventList、D process_info.go:265、FdrHistory | **可做 08，协同 15**：先把已有通知结构化、可取消、可去重。头文件有 VMFAULT、温度节流、复位前后等，未证明包含完整 XID；FdrHistory 读 pp_gfx_limit_info，不是通用事件档案。 |
| 纠错、坏页、行修复和不可修复状态 | EccStatus、EccBlocksInfo、MemBankEccInfo、MemoryReservedPages、GetHyUMCStatus | **可做 08，待证 20**：区分 CE/UE、页状态、bank 和重启周期；XID 有记录失败不等于能查行修复次数或备行余量。 |
| 传统策略、字段策略、违规订阅/历史，G policy.go，N dcgmPolicy* | D policy.go 保存坏页、温度、功率、ECC、PCIe 规则，CLI handleReg 轮询，HTTP 查/执行 | **可做 05/08**：检测错误和真实违规分开；规则支持持续时间、滞回、冷却、抑制、历史与订阅。先关动作路径做回放。 |
| 拓扑、设备组亲和、按拓扑选卡，G SelectGPUsByTopology | DiscoverInterconnectTopology、GetPhysicalLinkTopology、IsP2PAccessible、NUMA、权重和跳数 | **可做 11**：输入候选、卡数、约束，返回排序理由；经调度方评估后使用。权重、物理条数、跳数及实测速率分开。 |
| NVLink 端口状态、流量、错误、P2P | XhclLinkStates、DumpXhclRemoteBdfids、XHCLBandwidth、HSLErrorStatus、GetHyLinkStatus | **验证 14，协同 16**：按本地端口、远端、方向建模；问清重放、CRC、重训、降速、计数清零和口径，不能直接照搬 NVLink。 |
| NVSwitch/SXID、Fabric、ConnectX、CPU/Core、IMEX | HswFwVersion、HYSWITCH 拓扑、部分 NUMA；未见统一交换端口、网卡和 CPU 实体采集 | **协同 16/18**：先补 HySwitch 和主机/网卡关联。ConnectX 取决于装机网卡，CPU 指标可对接主机监控；IMEX 为 NVIDIA 专属。 |
| MIG GI/CI 层级、vGPU 属性与会话 | D mig.go 链 hydmi_mig，MigInfos、MIGConfigs、实例属性/容量；DMI 另有 CreateVDevices、Start/Stop、更新/销毁和资源余量 | **已有，协同 19**：分别登记 vHCU 和 GI/CI；父卡温度、时钟注明继承。需逐 SKU 验证物理隔离和实例计数，不能等同 NVIDIA MIG/vGPU 授权。 |
| 功率平滑、原因累计、运行模式、InfoROM 等 | DevThrottleFlags、GfxBoostInfo、功率档位、低功耗、VbiosVersion、ShowFwInfo 等 | **验证 14，待证 20**：瞬时原因位不代表累计时间，版本号不能充当固件校验结果。NVIDIA 原生配置模式不照搬。 |

**优先消除一个动作风险。** [judgePolicyConditions](../pkg/dcgm/policy.go:168) 对 DB/采集错误和真实超限均可返回非空 error，部分错误还返回索引 0。[handleReg](../pkg/cmd/cli/policy.go:343) 遇到非空 error 后进入动作分支，[takePolicyAction](../pkg/dcgm/policy.go:257) 支持按配置复位。静态上存在误动作路径，实际是否执行取决于后续读库和策略，未在设备上触发。建议结果拆为“违规列表、采集错误、判定状态”，只有已确认违规且通过独立授权和目标复核才允许进入动作阶段。测试只接假执行器。

### 3.3 主动诊断与性能分析

| NVIDIA 能力 | DCU 起点 | 下一步 |
|---|---|---|
| NVVS 软件、上下文、内存与 PCIe 检查，N nvvs/plugin_src | [runDiag](../pkg/dcgm/diag.go:22) L1 包含显存/ECC、PCI 地址、功率、软件版本和兼容；L2 增加 PCIe 能力检查和显存带宽任务 | **可做 09**：单列环境预检、HIP 上下文小样、忙卡保护；能力查询、主动压测分开报告。 |
| targetedstress、targetedpower、memtest、nvbandwidth、diagnostic | L3 加 PCIe、XHCL、GEMM；L4 加 MemtestCL 和 EDPp；另有 [TargetPower](../pkg/dcgm/power.go:175)，不能视为已纳入所有级别 | **可做 09**：复用 hip-stream、gemmPerf、现有适配器；缺二进制、解析为空、未执行、取消、结果不达标分别报告。按卡型、拓扑、DTK 和测试尺寸建立基线。 |
| 诊断运行/停止、结果字段与错误元数据 | [HTTP 已有启动、状态、停止](../pkg/service/router/router.go:173)；D diag.go 有全局停止标志、结构化结果 | **可做 09**：按任务 ID 取消到子进程，逐卡互斥、超时、日志上限、错误码和复测条件；多任务互不误停。不把“发出停止请求”当作已退出。 |
| nccl_tests、多节点诊断，N modules/mndiag、G RunMultiNodeDiagnostic | 本机已有 PCIe、XHCL 和 GEMM 路径；未找到同层多节点编排 | **验证 18**：HIP P2P→单机 RCCL AllReduce/AllGather→双机多进程；记录正确性、消息尺寸、带宽、慢 rank、网卡和拓扑。MPI/启动器、RDMA、权限由集群侧配合。 |
| CPU SDC、厂商 EUD 等 | 本地 EDPp 记录 ECC、内存、计算错误；不能据此等同 CPU 静默错误测试或厂商深度诊断 | **协同 09/20**：先查 HyQual 可复用项、调用授权、版本、机型和结果格式；CPU 可靠性另接工具，压力通过不证明无 SDC。 |
| 性能组枚举、暂停/恢复，N dcgmProf*、dcgmproftester | D profile.go / field_const.go 只有 3 组 6 项：利用率、SCLK、显存占比和 PCIe 三项；型号排除表目前为空 | **可做 03；协同 17**：列出已证实的常驻指标，独立处理离线 PMC 和互斥组。N modules/profiling 只有构建与结构入口，不能由此推定底层算法完整开源。 |

## 4. 字段优先级与底层语义

[DCU 字段表](../pkg/dcgm/field_const.go) 是 18 个 HCU 字段和 4 个 vHCU 字段。N [dcgm_fields.h](/home/chengdm/nvidia-dcgm/DCGM/dcgmlib/dcgm_fields.h) 按十进制直接定义、去未知值和 ID 范围标记、排除别名后共 762 个不同编号，含弃用项和大量端口展开项。**这两个数字不能计算覆盖率**：DCU 有许多独立 API，N 的字段宏也不代表任一卡能采。Excel 的字段页是按名称初筛的追溯索引，下面才是重点语义对照。

| NVIDIA 代表字段（省略 DCGM_FI_） | DCU 已有数据源 | 下一步与误用边界 |
|---|---|---|
| DEV_GPU_UTIL_RATIO 1613；旧 DEV_GPU_UTIL 203 | HCU_UTILIZATION_RATE → HCUUse → DMI busy；DevBusyPercent 另一路；HCUSampledUsage → rsmi_dev_hcu_util_get | busy 与指定窗口内整卡活跃采样占比分列。保留 % 与 0–1 区别；不知道窗口就注明未知。 |
| PROF_GR_ENGINE_UTIL_RATIO 1001、SM_UTIL_RATIO 1002、SM_OCCUPANCY_RATIO 1003 | HCUCuUsage、HCUCUSampledUsage、HCUWaveSampledUsage、HCUSEUsage | 整卡忙、瞬时活跃 CU、窗口内平均活跃 CU、Wave 驻留、各 SE 活跃分开。N 的 SM 周期与 warp 定义不同，不能换名等价；Wave 占用也不等于算力利用率。 |
| PROF_TENSOR_UTIL_RATIO 1004、FP16/32/64 与矩阵流水线 | DTK rocprofiler、架构相关事件、可控 GEMM | 先离线用计算/访存/空闲对照验证事件和计数周期。需要总周期、活跃周期、复用比例及分母定义；没有就只给原始事件或专项测试结果。 |
| DEV_FB_CAPACITY_BYTES、FB_USED_BYTES、FB_FREE_BYTES、FB_RESERVED_BYTES | MemoryTotal、MemoryUsed、MemoryAvailable、DeviceInfos、DeviceRemainingInfo | 总量、已用、估算可用、可分配给虚拟卡的余量分列；差值不能充当驱动保留显存。遵守 [DMI 总量决策](project_notes/decisions.md)。 |
| DEV_MEMORY_UTIL_RATIO 1614、PROF_DRAM_UTIL_RATIO 1005 | HCU_MEMORY_PERCENT、UMCBandwidth、DFBandwidth | 容量占比、流量速率、接口收发活跃周期是三件事。优先出读写速率，DRAM 活跃比例需要新的计数依据。 |
| PROF_PCIE_TX/RX_BYTES_PER_SECOND 1009/1010、DEV_PCIE_REPLAY_TOTAL 202 | PcieBw、DevPciBandwidth、ShowPcieReplayCount、sysfs current/max_link_* | 分开运行吞吐、协商能力、累计重放。沿用现有转换并补单位证据；同卡同窗三列一次读；不把链路档位当实测速率。 |
| NVLink 每链路 TX/RX、错误、状态 | XHCLBandwidth、XhclLinkStates、HSLErrorStatus | HSL 原名发布，标注方向基准、端口、远端类型、窗口。链路缺记录为未知，不推断断链。 |
| DEV_BOARD_POWER_WATTS、GPU_ENERGY_JOULES_TOTAL、功率限制 | Power、MaxPower、DevPowerCapRange、ShowEnergy | MaxPower 读当前 cap，并非额定峰值。能量先暴露原始计数、分辨率、时间戳，再核范围、回绕、清零和单位；共享卡能量不能直接归给 PID。 |
| 温度、降频、风扇、时钟 | Temperature、BoardTemperature、MemoryTemperature、DevThrottleFlags、HCUClk、HCUMclk、FanSpeedInfo | 明确传感器位置、当前/上限、MHz/Hz、板卡/机箱管理边界。无风扇的被动散热卡应返回不适用，不应报 0 转故障。 |
| DEV_XID_ERROR 230、ECC、PAGE_RETIRED、ROW_REMAP | 海光 XID 文档、ECC、坏页、RAS 能力查询候选 | 编码必须带来源和版本；CE/UE 与 SBE/DBE 不机械对应，计数回退时另起周期；事件关联保留原始证据。 |
| 虚拟实例温度、占用、显存 | [getVhcuFieldValue](../pkg/dcgm/field_values.go:91) 的时钟和温度读父卡，VPercent 与 VMemoryUsed 来自 DMI | 值标注 physical / inherited / instance；按父卡聚合时消除重复。 |

**首批登记建议**：不改原 22 个 ID；优先登记 HCU/CU/Wave 采样、显存温度、内存时钟、降频原因、分模块 CE/UE、坏页、Replay、UMC/XHCL 读写与链路状态。先解决标量和状态，再做分模块、分通道、分端口的维度上限。默认采集列表另定，避免一注册就全量开启。

**采集和查询约定**：

1. 订阅按“实体＋数据源＋参数＋窗口”判定能否共用。PCIe 收发和合计共享一个结果，DF 三列同理；10 ms 和 1 s 的测量不混用。订阅请求间隔与底层测量窗口分别记录。
2. 每次记录开始、结束、原始时间戳、值、单位、状态和来源。区分正常零值、未订阅、尚无样本、过期、无权限、不支持、运行失败、设备消失。当前 [DevBusyPercent](../pkg/dcgm/api.go:4280) 丢弃原生错误；新路径须保留错误，单改展示层无法恢复。
3. 快照读取不等待慢采样；同卡先串行，按驱动规定限制并发。若 CGO 无法取消，超时只标过期，不无限派生 goroutine；必要时隔离到受控工作进程。历史有期限和样本数双上限，累计计数和瞬时值使用不同统计规则。
4. [项目既有采样记录](knowledge/concepts/dcgm/DCGM_CallLatencyAndSamplingWindows.md) 中 PcieBw 单次约 1 秒，HCU/CU/Wave 可传采样窗，UMC/XHCL 在 Exporter 有 10 ms 调用。历史记录用于选样，不作为本次性能承诺。项目指令列出的 3 份旧 PCIe 文档及 Init 校验文档在当前目录缺失，未据猜测改写公式。

## 5. 哪些由卡决定，哪些由底层决定

### 5.1 建议测试矩阵

| 对象 | 判断依据 | 要验证什么 |
|---|---|---|
| 本机 K100_AI 双卡 | worker-200 两张 0x6210，KFD 名 kongminge，项目表与 gfx928 路线可交叉核对 | 先做无负载、混合负载、双订阅、进程退出、缺权限、旧库兼容。不能代表 BW、八卡或交换网络。 |
| Z100/Z100L、K100 及变体 | 项目型号表、profile 逻辑和旧驱动兼容需求；未在本次节点观察到 | 选实际存量客户组合，验证缺符号、缺传感器、单卡无互联、旧 DTK 工具退出。 |
| BW150 直连与分组拓扑 | 项目历史 [HSL 案例](knowledge/concepts/dcgm/topology/DiscoverInterconnectTopology_WeightRules.md)；不同机器的可见链路记录曾不同 | 验 state 原值、远端 BDF、组内与跨组 P2P、NUMA 和缺记录。HSL 条数不是跳数；不以权重替代物理带宽。 |
| BW1000 模组 / BW200 单元 | 产品资料说明模组包含 8 个 BW200 单元，采用 HSL + HySwitch | 实测域成员、交换路径、不同运行索引、端口计数。当前 HYSWITCH 权重 N−1，不能认作两卡间物理直连条数。 |
| BW1100、其他 64 系列及 BMZ/NMZ 对照 | [EDPp 后端](../pkg/dcgm/edpp.go) 有 gfx936、gfx938 路径，按系列和 DevTypeID 选择 | 分别核实后端、固件、功耗门槛、计数器和 ABI，不能从 gfx 推导所有板级功能。 |
| BW100、BW10、其他衍生 SKU、混插、虚拟化环境 | XID 适用表和项目识别表提供候选，未获全量支持表 | 分别取 Device ID、Subsystem ID、DMI 名称、gfx、板型、库版本。先做逐卡只读能力发现，再决定启用项。 |

**型号核对的一个反例**：XID v2.2.2 适用表中 BW1000、BW150 都列 6320；项目另有子系统名称表，EDPp 用的是系列/设备判定。AITER 的调优别名、gfx 架构、PCI 标识、模组和商品名不能合并成一列。产品材料、固件或代码不一致时保留来源，让驱动团队确认，不以第 0 卡推断全机。

### 5.2 明确不做与待证项

- **不能按 NVIDIA 原样做**：NVML/CUDA 运行时属性、SM/warp/Tensor 特定流水线口径、NVLink/NVSwitch 协议计数器、IMEX、NVIDIA vGPU 许可证、原厂 EUD。对应目标分别采用 DTK/HIP、CU/Wave/矩阵事件、HSL/HySwitch、DMI、HyQual 或厂商诊断。绝不复用数字相同的错误码或填假值。
- **由实物配置决定**：没有 HySwitch 的直连机没有交换芯片端口；未安装对应 NIC 时没有该 NIC 的遥测；不带独立风扇/媒体单元的卡不存在该单元的本卡值。先核实具体 SKU 和部署，机箱风扇可另找 BMC。
- **目前无法断言所有 DCU 都做不了**：显存行修复余量、逐引擎活跃周期、分区独立 ECC/功耗、媒体编解码利用率、功率平滑、片间一致性链路、板级功率分域。无导出、未授权、设备不支持、没有硬件是四种结论。要求按型号、驱动、固件提供能力表后再定范围。

## 6. 提交给底层团队的接口清单

以下是**建议的联调要求**，不是宣称已有接口全部可用。Excel 列出的 19 项在本机 RSMI 文件均有动态定义符号；16 项在 D 顶层非测试 Go 文件未匹配直接 `C.函数名(` 调用。头文件声明、动态导出、设备实际支持、容器可读、可上线是不同门槛。先对现有接口做只读验证，未满足时再请底层开发。

| 优先 | 对接方与现有线索 | 需交付或确认 | DCGM 侧验证 |
|---|---|---|---|
| P0 | 驱动/RSMI：supported_func_iterator、metrics_header_info_get、版本和状态 | 每个可选接口的最低驱动、SKU、结构大小/版本、错误码、线程安全、容器权限。提供带输出大小或清晰版本约束的 metrics API | 核对库路径、SONAME、头文件和 ABI；对缺库在加载前检查，对缺可选符号按字段降级。不能用 metrics header 单独证明 C 输出结构大小安全。 |
| P0 | 驱动/DMI：serial_number_get_v1、board_serial_number_get、unique_id_get_v2、guid_get | 芯片、板、节点或实例唯一性，重启、驱动切换、混插和设备更换语义 | [25 包历史对照](knowledge/concepts/dcgm/SN_DriverMatrix_20261216.md) 显示 SN 分支随版本变化。保留旧 GetDeviceId；新身份结构分列，重复时拒绝静默合并。 |
| P0 | 驱动/测试：历史 [接口变更说明](DCU驱动接口变更及协同改进建议.md) | 旧/新头文件和配套库，隔离测试节点与换驱动窗口 | 历史记录中旧结构 1832 B、新结构 4544 B；用于兼容回归，不推定当前版本仍有问题。7 个可选符号探测也不覆盖启动前缺库与 ABI。 |
| P1 | RSMI：rsmi_dev_pcie_bandwidth_get、activity_metric_get、energy_count_get | delay 单位、方向、实际窗口、阻塞与精度、累计计数分辨率和复位条件；争取时间戳一致的批量快照 | 区分 pci_bandwidth_get（能力）、pci_throughput_get（当前路径）及 pcie_bandwidth_get（新候选）。用单向/双向拷贝对照，未验前不替换。 |
| P1 | 驱动/RAS：event_notification_*、ras_feature_info_get、XID/SXID | 独立事件序号、时间、来源、物理/实例 ID、PID/PASID、严重度、丢失/重放、恢复范围和版本字典 | 先接现有通知与授权日志样例，按来源去重；核 HSL UE、坏页、链路丢失。无日志权限明确降级。 |
| P1 | 互联团队：xhcl_link_remote_dev_type_get、xhcl_pod_sn_get、rsmi_topo_get_p2p_status | 端口映射、状态枚举、对端设备、预期/实际宽度和速率、端口错误与计数重置、HySwitch 管理路径 | 直连、经交换、跨 NUMA、残缺表分别验证；[拓扑代码](../pkg/dcgm/api.go:3887) Hops 初值为 0，不能拿初值认作实测。 |
| P1 | 驱动/虚拟化：proc_usage_get、compute_process_info_by_pid_get_v2、DMI | 已有 GPUUsageRate 与按 PID 查询 CU 的分母及窗口区别；进程结束后保留、PID 复用、实例 ID 与独立账本 | 两进程共享、进程跨卡、短作业、容器 PID、vHCU 与 GI/CI 分开测；无法归因时只报告整卡。 |
| P2 | DTK/芯片：rocprofiler_iterate_counters、rocprofiler_query_counter_info、每架构事件列表 | 哪些可在不重放、不注入应用时持续采集，哪些需独占；事件冲突、复用、时钟和工具共存 | 本机 metrics.xml 有 gfx928、gfx936 配置，未由该文件确认 gfx938。先逐卡枚举再测；不把其他厂商架构的事件表照搬。 |
| P2 | DTK/集群：RCCL、HIP、rocBLAS、HyQual | 支持矩阵、工具机读输出、可分发条件、拓扑绑定、网络配置与结果校验 | 核对本机有 librccl、librocblas、librocprofiler64；库存在不代表完整测试器和跨节点运行条件已齐。 |

## 7. 版本拆分与验收

| 阶段 | 建议输出 | 放行标准 |
|---|---|---|
| M0 · 冻结基线（01/02/05/06） | 原生库、头文件、型号清单，兼容报告，身份冲突样例，安全的策略回放 | 缺库、缺符号、不支持、无权限、设备丢失分得开；两卡同板 SN 不合并；采集失败时假动作调用为 0。 |
| M1 · 可信采集（03/04/06/07） | 版本化字段目录、订阅句柄、采样快照、历史分页和采集器自监控 | 原 22 项保留 ID；两个订阅可独立退出；同窗 PCIe 三字段底层只调用 1 次；慢采期间能读旧快照并看到年龄；过期、无数据和 0 可区分。 |
| M2 · 健康、诊断、统计（08–13） | 健康事件查询、单卡诊断任务、作业报告、选卡与配置差异建议，Exporter 小范围对照 | 用错误样例重放去重与恢复；取消一项不影响另一项；作业能追到设备、样本及缺测区间；拓扑缺失明确提示；按实测决定是否接节点服务。 |
| 并行验证 → M3（14–20） | RSMI 支持表、XID/HSL 事件样例、计数器清单、RCCL 报告、分区统计 | 每项提供至少一套成功组合和一条不支持/降级证据，写清适用范围。计数器若须重放则只进离线诊断；无归属证据则停止在整卡统计。 |
| 21 · 不排期 | NVIDIA 专属能力边界 | 只以业务目标纳入本地替代能力，不把厂商协议同名作为验收项。 |

**建议首个演示**：两个客户端分别订阅卡 0 的温度和 PCIe，再加入一个相同 PCIe 窗口的读者。展示共享采集次数、收发同窗、最后成功时间和有效期；撤掉一个读者后其余读者持续收到结果。用桩让底层返回不支持、超时和错误，确认快照有原因、健康显示未知、策略不执行动作。这个演示能同时检验 01、03、04、05、06。

**衡量改进**：同节点同负载固定采样窗口，对比当前直接读、进程内共享、节点服务三种路径，报告每轮原生调用次数、读延迟 P50/P95/P99、样本年龄、缺测率、CPU/RSS、应用吞吐变化。建议分别跑单读者与多读者、短窗口与慢接口组合；快照读取变快但样本变旧不算通过。并发上限由版本回归决定，沿用 [Exporter 既有验证边界](/public/chengdm/k8s/hcu-exporter/docs/project_notes/index.md)。

**下游影响**：

- [Exporter](/public/chengdm/k8s/hcu-exporter/cmd/hcu-exporter/main.go:353) 直接用 HCUSampledUsage，[扩展指标](/public/chengdm/k8s/hcu-exporter/cmd/hcu-exporter/metrics_extra.go:209) 用 UMCBandwidth。先比较值、采样窗、缺测、名称和标签数量，再评估服务切换。
- [Device Plugin](/public/chengdm/k8s/k8s-hcu-device-plugin/internal/pkg/plugin/plugin.go:198) 调 HCUHealthCheck；[Label Node](/public/chengdm/k8s/k8s-hcu-label-node/cmd/main.go:95) 取首卡。身份或健康改变需验证资源数量、设备分配和混插标签；不让一次超时直接触发移除。
- 三方 go.mod 当时分别声明 v3.0.0、v3.0.2、v3.0.2。交付时逐一核查模块解析、选中源码、二进制、镜像、Operator 配置、Pod imageID 和实际库。更新 HTTP 服务不能自动替换进程内 Go 包。

**需协调资源**：一套旧库和一套新库、K100_AI 双卡、BW150 直连、BW1000 交换、BW1100 新卡，以及能做双机 RCCL 的节点对。按 [既有协同记录](DCU驱动接口变更及协同改进建议.md)，BW 环境换驱动权限曾受限，需由平台提供隔离机、受控维护窗口或指定人员临时 root。普通只读与容器受限场景保留为独立验收组。

## 8. 知识库检索依据与边界

本次实际调用 dcu-rag-kb 的 MCP `query`。默认 HTTP 调用超时，使用同一现有容器里的 stdio MCP，完成下列七个主题。XID、Rocprofiler 使用正常重排；其余五组在独立查询进程中关闭重排，按命中文档回看原文。未改常驻服务。以下为内部评审用来源定位，不复制厂商原始资料。

| 检索主题 | MCP 命中及复核位置 | 能证明什么，仍缺什么 |
|---|---|---|
| XID、RAS、坏页 | [DCU XID v2.2.2](/public/chengdm/.dcu-ai/geak_dcu/mcp_tools/rag-mcp/knowledge-base/amd-knowledge-base/best-practices/debugging/DCU_XID_v2.2.2.md)，表 1-1、错误格式、RAS 章节 | 有适用型号和错误分类，如 16 HSL UE、121/122 记录失败、160 PCIe 失联。没有证明 RSMI 完整投递、每卡有余量计数或自动恢复。 |
| 计数器 | [DTK 26.04 Rocprofiler API 开发手册](/public/chengdm/.dcu-ai/geak_dcu/mcp_tools/rag-mcp/knowledge-base/amd-knowledge-base/layer-2-compute-stack/hip/DTK_26.04_Rocprofiler_API开发手册.md)，9.7–9.9；[本地工具说明](knowledge/guides/dtk/profiling/DTK_ProfilingTools.md) | 可枚举计数器和查询信息；不能保证所有架构都能后台常驻采集。 |
| BW 产品和互联 | [DCU BW 产品特性介绍](/public/chengdm/.dcu-ai/geak_dcu/mcp_tools/rag-mcp/knowledge-base/amd-knowledge-base/layer-1-hardware/amd-gpu-arch/DCU_BW产品特性介绍.md)，BW200、BW1000 规格；hyqual-user-guide | 证明模组层级与互联形态；不证明运行端口质量、单向吞吐或导出 API。 |
| 虚拟化 | [hy-smi-api-mapping](/public/chengdm/.dcu-ai/geak_dcu/mcp_tools/rag-mcp/knowledge-base/amd-knowledge-base/layer-6-extended/hygon-extend/toolchain/hy-smi-api-mapping.md)，DMI virtual 与 MIG 的边界 | 两套库、对象和 ABI 分开；不是逐型号隔离声明。 |
| 诊断 | [HyQual v3.0.7 用户手册](/public/chengdm/.dcu-ai/geak_dcu/mcp_tools/rag-mcp/knowledge-base/amd-knowledge-base/layer-6-extended/hygon-extend/HyQual-v3.0.7_用户手册.md)，测试项目、PCIe、HSL、显存、GEMM、FOM、EDPp | 可作为诊断候选和基准对照；需另核机型、阈值、工具版本及集成方式。 |
| RCCL | [DTK 26.04 RCCL 库使用手册](/public/chengdm/.dcu-ai/geak_dcu/mcp_tools/rag-mcp/knowledge-base/amd-knowledge-base/layer-3-libraries/communications/DTK_26.04_RCCL库使用手册.md)、[本地 RCCL 接口](knowledge/concepts/dtk/libraries/RCCL_API.md) | 有集合通信原语；不是现成的 DCGM 跨机诊断服务。 |
| RSMI 与利用率 | [hy-smi 功能对应链接库函数](/public/chengdm/.dcu-ai/geak_dcu/mcp_tools/rag-mcp/knowledge-base/amd-knowledge-base/layer-6-extended/hygon-extend/hy-smi功能对应链接库函数.md)、[项目采样语义](knowledge/concepts/dcgm/SMI_508_NewInterfaces_CLI_v2.md)、[Go 到原生接口](../hcuinfo/api.go接口-RSMI调用-底层文件映射.md) | 核对 hcu_util、cu_util 及命令窗口；不得把特定版本窗口推广给所有 API。 |

补充检索：按 find-skills 查询 skills.sh 榜单及 `skills find dcgm`，结果主要是 NVIDIA 排障、Exporter 和推理观测，没有找到可替代本项目底层对照的专用技能。未安装外部技能。Excel 中的公开函数为源文件级索引，不代表编译后全部可调用；计划中的每项支持结论须以目标环境输出升级证据等级。
