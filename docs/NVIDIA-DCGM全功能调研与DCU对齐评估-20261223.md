# NVIDIA DCGM 4.8.0 功能全景与 DCU 对齐评估

2026-12-23 · 调研稿，供产品、驱动、DTK、测试和平台团队评审。先看 NVIDIA 提供哪些能力，再决定 DCU 要不要做。**建议对齐业务能力与可验证结果，不要求命令名、函数名、数字 ID 或硬件实现相同。**

[Excel：功能评估、命令、接口、字段与文档索引](DCGM对标与下一阶段开发清单-20261223.xlsx) · [DCU 现状、卡型与驱动协同细节](DCU-DCGM对标NVIDIA及下一阶段开发规划-20261223.md)

## 一、先讲清三种接入方式

[官方 Go 指南](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html)和 [go-dcgm Init](/public/chengdm/nvidia-dcgm/go-dcgm/pkg/dcgm/api.go:19) 都列出 **三种接入方式**。判断标准是引擎在哪里、由谁启动、谁负责收尾。Host Engine 是保存实体、订阅、样本和管理状态的进程内组件或独立进程。

| 模式 | 启动、连接与退出 | 适合的场景 | DCU 现状与对齐建议 |
|---|---|---|---|
| **Embedded** | 应用在自己进程内启动引擎，无须另起服务；最后一次释放时停止嵌入引擎。 | 单一采集代理、轻量工具。可省进程间通信，但原生库故障影响应用，不同进程不能自动共享缓存。 | **保留直调、优先补齐会话**。现有 Go 直接初始化底层库，具备类似使用体验；补引用计数、共享采集和错误隔离。 |
| **Standalone** | 管理员或平台先启动 nv-hostengine。客户端连接已有进程，自己退出只断开连接。既可以本机，也可以远端。 | 同一节点的 Exporter、CLI、运维工具需要复用历史和统一状态。 | **优先对齐**。已有 HTTP 服务，但各 Go 调用方仍各自采集。先让 SDK 和 CLI 可选连接同一节点服务，验两个客户端同时读、断开和重连。 |
| **StartHostengine** | 应用自己找到并启动 nv-hostengine 子进程，用私有 Unix socket 连接；失败回滚，最后一次释放时只回收自己启动的进程与临时目录。 | 临时诊断、需要独立进程隔离且没有常驻服务的节点。每个调用方都拉起一套会增加资源开销。 | **有条件对齐**。未见等价托管入口。先验证无服务运行、原生库隔离价值、与常驻采集互斥、异常退出及无残留；不作为常规 Exporter 默认模式。 |

三种配置不能在同一个 Go 全局会话中自由切换。当前 Go 的首次 Init 建立会话，后续合法 Init 引用已有会话；cleanup 仅释放一次引用。[模式分派](/public/chengdm/nvidia-dcgm/go-dcgm/pkg/dcgm/admin.go:101) · [子进程管理](/public/chengdm/nvidia-dcgm/go-dcgm/pkg/dcgm/hostengine_owner.go:77)

还应分清三个维度：

- **引擎形态**只有进程内和独立进程两类。后两种 Go 接入都使用独立进程，区别在管理权。[官方架构](https://docs.nvidia.com/datacenter/dcgm/latest/about.html)
- **执行方式**是 AUTO 或 MANUAL。前者后台采样和策略管理，后者由调用方按时刷新字段、触发策略。普通 Go Embedded 默认用 AUTO。[C 枚举](/public/chengdm/nvidia-dcgm/DCGM/dcgmlib/dcgm_structs.h:331)
- **交付与部署**包括包、systemd 服务、容器和 Kubernetes。网络可用 TCP、本地 Unix socket 或受支持的 VSOCK。Exporter 的 Helm/Operator 安装是另一层。DCU [部署说明](2%20HCU-DCGM部署.md)、[DaemonSet/Service](../deployment/hcu-dcgm-k8s.yaml)、[HTTP 实现](../pkg/service/main.go:26) 证明有多种交付入口，不证明存在上述三种 SDK 生命周期。

## 二、范围和评审方法

以 [NVIDIA/DCGM 1af5aebc](https://github.com/NVIDIA/DCGM/tree/1af5aebcfd6ba86c99088ef3d3cb3c8041b36c54) 和 [go-dcgm v1.4802.1](https://github.com/NVIDIA/go-dcgm/tree/53a164a78541af1d42c37d1655d810455911d627) 为版本基线，结合 [官方目录](https://docs.nvidia.com/datacenter/dcgm/latest/) 和 [4.8.0 发布说明](https://docs.nvidia.com/datacenter/dcgm/latest/release-notes/changelog.html)。文档 latest 会更新，具体版本以这两份源码为准。DCU 用 /home/chengdm/dcgm-dcu 的 ab9f54cce5f0 加当日未提交内容；/public/chengdm/dcu-dcgm 是另一个有本地修改的同步副本，未用它替代原项目。

**134 项是本轮按用户场景拆分的评审单元，不是 NVIDIA 官方功能总数。** 逐项记录现状、取舍、依据和触发条件。不以现有 DCU 能力作筛选，也不把多个版本的函数、每个端口和 CLI 别名计成独立功能。

| 建议 | 项数 | 如何决定 |
|---|---:|---|
| 优先 | 52 | 应对齐。关系到基础可用性、正确性或关键运维流程；不表示同时开发。 |
| 保留 | 5 | DCU 已有适合的路径，保留并补回归，不要求改成 NVIDIA 结构。 |
| 替代 | 16 | 对齐用途，使用 HSL、HySwitch、DMI、DTK 或平台已有能力，重新定义口径。 |
| 按需 | 27 | 有明确使用者再做，优先复用现有平台与服务。 |
| 条件 | 31 | 必须先取得硬件、接口、部署条件或业务需求证据；不满足则当前版本不做。 |
| 不对齐 | 3 | 不提供 NVIDIA 原生对象或厂商认证；涉及其他功能中的厂商特有子项也在各行注明。 |

现状：**已有**表示有核心路径，并非全参数等价；**部分**表示有可复用起点；**未见**表示本轮源码范围没有定位到相应能力；**待证**表示需要查平台、具体 SKU 或运行时；**专属**指 NVIDIA 原生语义。未做硬件支持率推算，未将某个 SKU 的缺失推广到所有 DCU。

**DCU 未见对应实现的 36 项**：10 项建议优先对齐、6 项建议做本地替代、8 项按需求决定、12 项需要先核条件。其余 98 项包括部分实现、待证和厂商专属，不能算做已经支持。可在 Excel “全功能评估”中筛选“DCU 现状＝未见”复核。

| 未见且优先评审的 10 项 | 向使用方确认的价值 |
|---|---|
| A05 会话引用、A07 本机套接字、K02 服务开销 | 让不同组件共享同一份节点采样，能独立退出并看见共享成本。 |
| B07 离线状态清理、C06 增量历史、C09 XID 摘要 | 掉卡时不再把旧值当成实时数据，事后能查到异常前后的时间线。 |
| F01 作业前启用采集、F03 作业生命周期、F05 故障归属 | 作业退出后仍能回答哪些设备参与、在哪段时间发生异常。 |
| H10 通用字段策略 | 新增指标后可以配置告警条件，减少反复修改固定规则代码。 |

## 三、逐项清单

### A · 部署、接入与会话（18 项）

DCU 核对入口：pkg/dcgm/api.go:32、pkg/service/main.go:26、deployment/hcu-dcgm-k8s.yaml、pkg/dcgm/driver_caps.go。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [A01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html) | Embedded：应用进程内启动引擎并共享其状态 | 部分 | **优先** | Go 直接 Init 调 RSMI/DMI；补统一缓存、生命周期与资源释放，保留无服务使用。 |
| [A02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html) | Standalone：客户端连接已有独立引擎，退出只断开 | 部分 | **优先** | 有 Gin 服务，Go 包/CLI 没有等价统一客户端。先让两客户端共用同一份节点采样。 |
| [A03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html) | StartHostengine：应用拉起、连接并回收自己的独立子进程 | 未见 | **条件** | 临时诊断、原生库隔离有价值；在有进程隔离需求且能避免重复采集时做，不能误停系统服务。 |
| [A04](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 自动更新与手动推进：后台轮询或调用方触发刷新和策略判断 | 部分 | **按需** | 已有定时 Watch 和直接读取；补明确刷新边界、完成与超时，适配调度器的周期。 |
| [A05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html) | 多次初始化引用计数、最后一次释放、旧会话清理失效 | 未见 | **优先** | Init/ShutDown 不是调用方持有的会话；插件重初始化时要防止另一使用者被提前关闭。 |
| [A06](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/nv-hostengine.html) | TCP、IPv4/IPv6 与远端主机选择 | 部分 | **按需** | HTTP 已能监听地址；补超时、重连、身份和版本协商，复用协议即可。 |
| [A07](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/nv-hostengine.html) | Unix domain socket 本机连接 | 未见 | **优先** | 便于节点内服务限定访问范围，先验证容器挂载、断连、权限和路径长度。 |
| [A08](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/nv-hostengine.html) | VSOCK 连接虚机与主机 | 未见 | **条件** | 仅虚机跨边界管理需要；先确认平台支持、CID 和授权范围。 |
| [A09](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/nv-hostengine.html) | 前台、守护进程、PID 文件与停止；systemd 单元和覆盖配置 | 部分 | **按需** | 已有服务和安装脚本；补启动状态、优雅退出、配置优先级、失败重启验收。 |
| [A10](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/nv-hostengine.html) | 服务账户、工作目录、子任务执行身份 | 部分 | **优先** | HTTP 进程与诊断工具共用环境；将只读采集权限与控制、诊断权限分开。 |
| [A11](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/index.html) | 会话/连接退出时清理或保留组、字段订阅等状态 | 部分 | **优先** | 本地数据库和内存 watcher 生命周期不一致；定义拥有者、断连回收和服务重启规则。 |
| [A12](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html) | 主机引擎握手、健康、版本、运行环境与已加载库路径 | 部分 | **优先** | 已有驱动和 DTK 版本；补服务就绪、原生库定位、协商能力，避免把存活误判为可采。 |
| [A13](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html) | 运行库按需加载、可选符号、版本协商与结构版本 | 部分 | **优先** | driver_caps.go 探测 7 项；补启动前依赖预检和 ABI 范围，旧库仅停用不兼容能力。 |
| [A14](https://docs.nvidia.com/datacenter/dcgm/latest/learn/getting-started-for-application-developers/index.html) | 标准 C/C++ 接入、头文件和 SDK 样例 | 未见 | **条件** | 现有 CGO 是下游调用 C；有非 Go 客户才设计稳定 C ABI，优先协议客户端。 |
| [A15](https://docs.nvidia.com/datacenter/dcgm/latest/about.html) | Python 绑定与管理脚本 | 未见 | **按需** | 有 HTTP 与 Go；先给巡检、调度提供 Python 客户端，避免复制底层绑定。 |
| [A16](https://docs.nvidia.com/datacenter/dcgm/latest/reference/go-dcgm.html) | Go 类型化 SDK、示例、REST 示例 | 部分 | **优先** | DCU 有正式 HTTP 和 Go；为会话、状态与错误提供一致示例。无需重复建设 REST 样例服务。 |
| [A17](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/index.html) | 命令行公共约定：帮助、版本、实体选择、远端、JSON、退出码 | 部分 | **优先** | Cobra 已有多条命令，补跨命令一致的结构化输出、退出码、服务地址和兼容规格。 |
| [A18](https://docs.nvidia.com/datacenter/dcgm/latest/installation.html) | 按运行时与平台拆分安装包、开发文件、诊断依赖与升级检查 | 部分 | **按需** | 已有 run、容器和 K8s；按驱动/DTK/架构出兼容表，工具缺失时保留基础查询。 |

### B · 设备发现、状态与分组（14 项）

DCU 核对入口：pkg/dcgm/group.go、field_group.go、mig.go、api.go:4493、structs.go。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [B01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-discovery.html) | 枚举全部、受支持、非活动设备与数量 | 部分 | **优先** | NumMonitorDevices、DeviceCount 已有；区分发现、就绪、失联、权限受限。 |
| [B02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-discovery.html) | 设备身份与版本：UUID、板 SN、索引、PCI BDF、型号、厂商、固件、芯片架构 | 部分 | **优先** | 已有多个 getter；拆芯片与板标识、稳定 ID 和临时编号，避免同板多芯片合并。 |
| [B03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-discovery.html) | 详细属性：功率范围、时钟对、散热阈值、显存、工作负载档位 | 部分 | **按需** | 暴露传感器、可用档位与允许值，逐型号报告缺失项，不能照搬时钟组合。 |
| [B04](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/entities-and-groups.html) | 有类型的实体：GPU、vGPU、GI、CI、交换、链路、CPU、核、网卡及全局字段 | 部分 | **优先** | group.go 枚举多类，统一 getter 仅 HCU/VHCU；明确父子、适用域与稳定键。 |
| [B05](https://docs.nvidia.com/datacenter/dcgm/latest/learn/dcgm-detached-gpus.html) | 零设备启动、监听设备增加或移除、刷新清单 | 未见 | **条件** | Init 有设备计数重试；需验证 RSMI/DMI 重枚举、容器设备映射和驱动通知。 |
| [B06](https://docs.nvidia.com/datacenter/dcgm/latest/learn/dcgm-detached-gpus.html) | 驱动 detach/attach：释放管理库后重新接入，服务可继续存活 | 未见 | **条件** | 不能靠简单 Shutdown/Init 保证；需驱动提供停采、句柄失效、再初始化契约。 |
| [B07](https://docs.nvidia.com/datacenter/dcgm/latest/learn/dcgm-detached-gpus.html) | 设备离线后的 ID、组、订阅、配置、健康、诊断有效性 | 未见 | **优先** | 先实现掉卡识别、旧值作废、停止动作与重连重验；无需等待真正热插拔。 |
| [B08](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-group.html) | 实体组 CRUD、默认组、空组、重叠组与成员增删 | 已有 | **保留** | D group.go 已有核心操作；补成员重排和空组回归，不必重做。 |
| [B09](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-group.html) | 异构组、链路成员、UUID/层级/通配选择器及默认交换机组 | 部分 | **按需** | 组已能带类型；补选择器和逐操作能力校验，交换机组等有硬件时再启用。 |
| [B10](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-fieldgroup.html) | 字段组创建、查询、列出、删除、复用 | 已有 | **保留** | field_group.go 和 REST 已有；保证引用中的字段组可安全清理。 |
| [B11](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-discovery.html) | MIG 模式、GI/CI 层级、属性、资源及重配后的再发现 | 部分 | **替代** | hydmi_mig 和 MigInfos 可用作入口，按实际隔离粒度建模，区分父卡和实例属性。 |
| [B12](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/vgpu.html) | vGPU 可支持/可创建类型、活动实例及占用 | 部分 | **替代** | DMI vdevice 有资源余量与生命周期；补类型约束、宿主机与虚拟设备关联。 |
| [B13](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/vgpu.html) | vGPU 关联 VM、来宾驱动、许可证、编码与帧捕获会话 | 待证 | **条件** | VM 关联需虚拟化平台；许可证和 NVIDIA 专有捕获协议不移植，媒体需 SKU 证据。 |
| [B14](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | MIG 实体创建/删除测试接口与实例独立遥测 | 部分 | **条件** | 区分测试头接口与生产 API；不把创建 vHCU 当作 GI/CI 重配置，先证实父子计数归属。 |

### C · 字段、订阅、缓存与查询（12 项）

DCU 核对入口：pkg/dcgm/field_const.go、field_group.go:322、field_values.go、pkg/cmd/cli/dmon.go。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [C01](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/fields-and-watches.html) | 字段 ID、标签互查、类型、单位、作用域、实体适用性和旧别名 | 部分 | **优先** | 目录仅 22 个 ID；先为独立 API 登记元数据和版本，旧编号不变。 |
| [C02](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/fields-and-watches.html) | 数值、字符串、二进制、时间戳和空值状态 | 部分 | **优先** | float64 和 Err 不足以保留大整数与各种缺值；区分零、权限、不支持、过期和丢卡。 |
| [C03](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/fields-and-watches.html) | 单实体、多实体、设备组、字段组 Watch/Unwatch | 部分 | **优先** | 已有 Watch 系列；按订阅句柄独立撤销，后订阅不能覆盖前者。 |
| [C04](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/fields-and-watches.html) | 共享采集、不同频率合并、保留期限与样本数上限 | 部分 | **优先** | 已有上限，单实体单 watcher；同卡同窗 PCIe/DF 各合并一次，参数不同的采样分开。 |
| [C05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 主动刷新、首样本、缓存最新值与实时读取 | 部分 | **优先** | Latest 和直调各自存在；区分缓存命中、强制读、未就绪、过期，快照不等慢接口。 |
| [C06](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 增量游标、单字段多样本、区间取值与回调遍历 | 未见 | **优先** | 内部样本可复用；限制时间范围，报告过期游标、重启和采样缺口。 |
| [C07](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 按实体、时间段取摘要：最值、平均、计数、差量等 | 未见 | **按需** | 先定义瞬时量和累计量各自允许的运算，覆盖重置及无效样本。 |
| [C08](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-dmon.html) | dmon 周期监控、列字段、组/实体过滤、间隔、次数 | 已有 | **保留** | 已有 dmon 和额外 idmon；规范参数单位、缺测展示和跨进程一致性。 |
| [C09](https://docs.nvidia.com/datacenter/dcgm/latest/release-notes/changelog.html) | dmon --summary -e 230：按保留期显示 XID 历史和 JSON | 未见 | **优先** | 4.8 新增。用海光事件 ID 和时间游标输出，不承诺重启后仍有内存历史。 |
| [C10](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-test.html) | 采集暂停与恢复、清理缓存、检查采样内部信息 | 未见 | **按需** | 全局操作只限隔离维护；常规用户只看缓存年龄、读次数、订阅者和积压。 |
| [C11](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 设备级错误队列及批量返回的部分成功 | 部分 | **优先** | FieldValue.Err 与配置 issues 已有；补失败实体、字段、错误码、来源和是否可重试。 |
| [C12](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 程序化错误元数据、严重度、分类与消息模板 | 部分 | **优先** | 已有 RSMI 原生错误包装；建稳定 DCU 错误字典，保留驱动原码。 |

### D · 监控指标、性能分析与负载验证（15 项）

DCU 核对入口：pkg/dcgm/api.go、profile.go、device_info.go、field_const.go:75、pkg/cmd/cli/idmon.go。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [D01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | 核心、显存、应用时钟、性能状态与时钟事件 | 部分 | **优先** | HCUClk、HCUMclk、PerfLevel、DevThrottleFlags 有基础；分当前值、目标与限因。 |
| [D02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | 功率、功率上限、能源累计与功率域 | 部分 | **优先** | Power、MaxPower、ShowEnergy；补原始分辨率、重启分代与芯片/板卡作用域。 |
| [D03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | 供电平滑、预设、斜率、电路寿命和模块功率 | 待证 | **条件** | 需板卡电源固件给出实际支持项；不能用平均功率反推。 |
| [D04](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | 温度、裕量、风扇、节流原因及各原因累计时长 | 部分 | **按需** | 多传感器、风扇、原因位已有；累计时长需要独立计时器，机箱风扇对接 BMC。 |
| [D05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | 显存容量、占用、空闲、保留、BAR1 与内存活跃率 | 部分 | **优先** | 可补齐容量目录；驱动保留、可见窗口和活动时间分别求证，不互相代替。 |
| [D06](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/profiling.html) | GPU 引擎忙、SM 活跃、warp 驻留 | 部分 | **替代** | HCU、CU、Wave、SE 可表达本地活动；按时间窗与分母独立命名。 |
| [D07](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/profiling.html) | Tensor、FP64/32/16、整数、矩阵分管线活动和周期 | 待证 | **条件** | DTK 枚举事件后用可控算子对照；无周期分母时只发布原始事件。 |
| [D08](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/profiling.html) | DRAM 活动、主机/对端缓存、显存与互联访存 | 部分 | **条件** | UMC/DF 是速率，需芯片提供活跃周期与缓存事件。 |
| [D09](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | PCIe 协商速率/宽度、双向吞吐、累计字节、Replay 和纠错 | 部分 | **优先** | 已有能力与吞吐接口；补单位、时间窗、回绕及 AER 归属，拆分方向。 |
| [D10](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | 视频编码、解码、JPEG、光流、帧缓冲捕获 | 待证 | **条件** | 先核物理单元及运行时；仅在有对应引擎和客户需求时做，不模拟 NVIDIA 会话。 |
| [D11](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/profiling.html) | 按架构枚举可并采的性能组、冲突和计数器复用 | 部分 | **条件** | profile.go 静态组不能表达真实 PMC 冲突；需 DTK 每代架构清单及并发验证。 |
| [D12](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-profile.html) | 性能采集暂停/恢复、与外部分析器共存 | 未见 | **条件** | 有独占计数器时提供租约和恢复；不暂停普通健康采集。 |
| [D13](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/profiling.html) | MIG 性能统计与切片所占资源归一化 | 待证 | **条件** | 先验证 GI/CI 或 vHCU 独立计数器和分母，父卡值不做按比例分摊。 |
| [D14](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmproftester.html) | dcgmproftester 主动负载、目标值、容差、同步、多字段报告 | 未见 | **替代** | 用 HIP/rocBLAS/拷贝生成可控负载，验证采集趋势和扰动；不能仅验证工具能启动。 |
| [D15](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/dcgm-cpu-monitoring.html) | CPU 与 CPU Core 利用率、温度、功率、时钟和层级 | 未见 | **替代** | 优先复用 Linux/主机监控并关联 NUMA；Grace 专有指标不移植。 |

### E · 拓扑、互联与适配器（10 项）

DCU 核对入口：pkg/dcgm/api.go:3842、physical_topology.go、topology.go、hsl_status.go。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [E01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-topo.html) | 单卡和组拓扑、CPU 亲和、NUMA、最差路径 | 部分 | **优先** | 已有 DiscoverInterconnectTopology 和物理拓扑；补组摘要、可信度与有依据的跳数。 |
| [E02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 按拓扑和健康选择指定数量 GPU | 未见 | **按需** | 复用候选集、链路、NUMA 和健康结果给出排序理由，实际分配仍归调度器。 |
| [E03](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/topology-and-links.html) | P2P 状态、方向与访问类型 | 部分 | **优先** | IsP2PAccessible 先配合 HIP 互访验证；可访问不保证带宽达标。 |
| [E04](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-nvlink.html) | NVLink 端口状态、对端、实体 ID、方向流量、速率、计数 | 部分 | **替代** | 用 HSL/XHCL 状态、远端 BDF 和带宽，按物理端口记录；权重不当作链路数。 |
| [E05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-nvlink.html) | 链路 CRC、重放、恢复、FEC、包错、拥塞和历史 | 待证 | **条件** | HSLErrorStatus 不能覆盖所有细项；需端口错误字典、位宽、周期与清零条件。 |
| [E06](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/nvswitch.html) | NVSwitch 设备/端口发现、流量、温度、电压、电流、错误 | 部分 | **替代** | 已有 HswFwVersion 和拓扑；找 HySwitch 管理接口，分交换芯片和端口。 |
| [E07](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/nvswitch.html) | Fabric 域、成员、管理服务、clique 与交换事件 | 部分 | **条件** | 确认互联域和管理服务信息来源；海光 SXID 独立字典，不能通用套码。 |
| [E08](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/nvswitch.html) | ConnectX 网卡发现、端口遥测、状态、错误与健康 | 未见 | **条件** | 取决于实际 NIC；优先与 RDMA/网卡监控协作，绑定 BDF、NUMA 和作业。 |
| [E09](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | C2C 一致性链路、跨域拓扑属性 | 待证 | **条件** | 需要平台结构图和物理计数器；不能拿 PCIe 或 HSL 充当。 |
| [E10](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-health.html) | NVIDIA IMEX 域和守护进程专项健康 | 专属 | **不对齐** | 仅 NVIDIA 原服务有此状态；若 DCU 有同类跨节点内存服务，以本地服务建模。 |

### F · 作业与进程（6 项）

DCU 核对入口：pkg/dcgm/process_info.go:69、api.go、pkg/cmd/cli/process.go。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [F01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-stats.html) | 按组启用统计采集，设采样和保留期限 | 未见 | **优先** | 现有 PID 是查询接口；需在作业启动前订阅并明确覆盖起点。 |
| [F02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-stats.html) | 按 PID 汇总生命周期、参与设备、冲突进程、显存峰值 | 部分 | **优先** | ProcessInfoByPid 有使用卡列表；补进程启动时间、容器 PID 与退出后保留。 |
| [F03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-stats.html) | 作业 ID、组、开始、停止、查询、移除单项和全部 | 未见 | **优先** | 为调度器前后置操作提供幂等接口，分设备时间窗与真实进程归属。 |
| [F04](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/process-and-job-statistics.html) | 作业总览和逐卡功率、能量、时钟、活跃率、显存、PCIe 摘要 | 未见 | **按需** | 先做独占设备时段；共享卡不给虚假按进程能耗，报告有效样本数。 |
| [F05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-stats.html) | ECC、PCIe、XID、限速与健康事件关联作业 | 未见 | **优先** | 以实体、时间和可信进程标识关联；相关不等于该作业导致故障。 |
| [F06](https://docs.nvidia.com/datacenter/dcgm/latest/learn/core-services/process-and-job-statistics.html) | 调度 prologue/epilogue、统计留存与外部导出 | 未见 | **按需** | 节点只保留有界数据，跨节点和长期报表交给作业平台，非计费账本。 |

### G · 配置与约束（8 项）

DCU 核对入口：pkg/dcgm/device_config.go:128、api.go、pkg/service/router/router.go:276。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [G01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | 读取当前、目标和不支持状态，按组设置、重新应用与清除目标 | 部分 | **优先** | Save/LoadDeviceConfig 为快照；先做身份校验和只读差异，清除目标不等于回滚设备。 |
| [G02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | 功率上限设置和默认值、实际生效值、允许范围 | 部分 | **按需** | 已有 DevPowerCapSet/Reset/Range；补请求值和实际生效值及失败原因。 |
| [G03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | 应用时钟对、性能档选择 | 部分 | **替代** | 用本地时钟范围、确定性和性能等级实现管控，验证组合是否受支持。 |
| [G04](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | ECC 模式配置 | 待证 | **条件** | 已有 EccEnabled 与 SetRasFeature，不等于 ECC 模式开关；确认可逆性、重启和作用域。 |
| [G05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | 同步 Boost 与组内时钟协调 | 待证 | **条件** | 单卡 GfxBoostInfo/SetGfxBoostLevel 不能保证组内同步，要求硬件说明。 |
| [G06](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | 计算模式：默认、禁止、独占进程 | 待证 | **条件** | 调度独占与设备拒绝第二个进程不同；需要驱动执行保证。 |
| [G07](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | 工作负载功率档位查询、追加、清除、覆盖 | 部分 | **替代** | 用 DevPowerProfilePresetsGet 等核实本地档位、支持掩码和冲突优先级。 |
| [G08](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | NVIDIA persistence、CUDA 可见设备、CC 与 InfoROM 专属表示 | 专属 | **不对齐** | 不仿制原标志；DCU 驱动常驻、可见性、加密 VM、固件完整性需各自接口。 |

### H · 健康、事件与策略（15 项）

DCU 核对入口：pkg/dcgm/health.go:237、policy.go:168、process_info.go:265、pkg/cmd/cli/policy.go:343。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [H01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-health.html) | 组级被动健康监视：支持项、设置、查询、清除、周期、保留 | 部分 | **优先** | 已有配置和即时巡检；补长期订阅与按组生命周期，采样不足显示未知。 |
| [H02](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/health-monitoring.html) | 健康聚合与 incident：严重度、实体、证据、建议 | 部分 | **优先** | HealthCheckById 和 hy-smi --healthcheck 两路结果保留来源，区分警告、失效和缺测。 |
| [H03](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/health-monitoring.html) | PCIe 健康：重放、链路及阈值 | 部分 | **优先** | 从累计数和带宽快照扩展到区间增量、协商降级、回绕和重置。 |
| [H04](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/health-monitoring.html) | 显存健康：ECC、坏页、不可修复、行修复与备行余量 | 部分 | **优先** | 先接 CE/UE、坏页和记录失败；备行和修复状态需要新增硬件证据。 |
| [H05](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/health-monitoring.html) | 热/功率异常与持续降频 | 部分 | **优先** | 已有阈值、节流位；补持续时间、复位边界和传感器异常。 |
| [H06](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/health-monitoring.html) | 驱动失联、致命 XID、设备恢复建议 | 部分 | **优先** | 已有事件查询；补海光 XID 版本、序号、去重、失联确认和建议，不默认自动复位。 |
| [H07](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-health.html) | 互联与平台健康：链路、交换致命/非致命、网卡、CPU | 部分 | **条件** | 按 HSL、HySwitch、NIC 和主机来源分别准入，单卡无该设备标不适用。 |
| [H08](https://docs.nvidia.com/datacenter/dcgm/latest/reference/error-thresholds.html) | 后台健康与主动诊断共用的阈值文件、校验和覆盖顺序 | 部分 | **优先** | 4.8 新增阈值配置。统一 health 与 diag 的单位、型号、版本和非法值处理。 |
| [H09](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-policy.html) | 传统组策略：双位错、PCIe、坏页、温度、功率、NVLink、XID | 部分 | **保留** | 已有前五类本地近似规则；区分阈值违规与采集错误，链路和 XID 走本地字典。 |
| [H10](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-policy.html) | 字段策略：选择数值字段、比较运算或值变化、按实体限流 | 未见 | **优先** | 固定条件扩展为通用规则；超限、变化、丢样和计数重置分开。 |
| [H11](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-policy.html) | 规则创建、查询、修改、启禁、删除、全卡/实体/UUID 选择 | 部分 | **优先** | 已有每卡固定策略；补独立策略 ID、目标解析和生命周期。 |
| [H12](https://docs.nvidia.com/datacenter/dcgm/latest/release-notes/changelog.html) | YAML 策略导入、schema、持久化与重新加载 | 部分 | **按需** | 已有 bbolt；导入前预览替换范围、校验整批、失败保留旧配置。 |
| [H13](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-policy.html) | 控制台、回调、文件通知；注册、注销、慢订阅者丢弃计数 | 部分 | **优先** | CLI 轮询不等于通知流；提供可取消的结构化事件，暴露丢失和限流。 |
| [H14](https://docs.nvidia.com/datacenter/dcgm/latest/release-notes/changelog.html) | 违规历史、按时间查询、轮询、JSON Lines 文件轮转 | 未见 | **按需** | 限制保留空间与权限，区分违规持久化和仅缓存的 XID。 |
| [H15](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-api/index.html) | 自动触发与手动策略评估、外部处置联动 | 部分 | **优先** | JudgePolicyConditions 与 TakePolicyAction 分离；错误分支不得执行动作，处置由调度或运维决定。 |

### I · 单机诊断：套件、测试与结果（18 项）

DCU 核对入口：pkg/dcgm/diag.go:324、power.go:175、edpp.go、gemmperf.go、memtestcl.go、thermal.go。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [I01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-diag.html) | quick/medium/long/xlong 和 production_testing、按名组合 | 部分 | **优先** | DCU L1–L4 构成不同；提供逐项清单、只读等级和生产筛检场景，不承诺同级等价。 |
| [I02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-diag.html) | 选实体/组、预期数量、参数、迭代、超时、心跳、提前结束、停止 | 部分 | **优先** | 已有同步/异步和全局停止；补按任务和设备隔离、忙卡保护、超时清理。 |
| [I03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/configuration.html) | 按 SKU 设插件参数、配置覆盖、错误码忽略与降频掩码 | 部分 | **按需** | 有部分测试配置；保存实际参数及每项忽略原因，不能把跳过算通过。 |
| [I04](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/software.html) | 软件部署检查：驱动、库、设备访问、环境、进程、硬件状态 | 部分 | **优先** | L1 有版本、兼容、ECC 等；补容器权限、设备映射、动态库和冲突进程。 |
| [I05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/context-create.html) | context_create：分配计算上下文并清理 | 未见 | **替代** | 只读查询成功不代表 HIP 上下文可建；作为独立短测，确认不会干扰忙卡。 |
| [I06](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/memory.html) | memory：显存分配、写读校验、L1 缓存专项 | 部分 | **条件** | 显存压力可复用；片上缓存测试需 DTK、芯片团队提供可控校验方法。 |
| [I07](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/pcie.html) | pcie：主机↔设备、卡↔卡、并发、延迟、P2P 开关、链路与错误 | 部分 | **优先** | 已有 PCIe、XHCL 工具；补固定/非固定页、方向矩阵、NUMA 绑定与错误增量。 |
| [I08](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/diagnostic.html) | diagnostic：持续矩阵计算及结果校验 | 部分 | **替代** | 用本地 GEMM 校验正确性与稳定性；只看吞吐不能证明无静默错误。 |
| [I09](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/memory-bandwidth.html) | memory_bandwidth：本地显存吞吐与基线 | 已有 | **保留** | hip-stream 已有；规范数据规模、读写方向、带宽单位和合格线。 |
| [I10](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/targeted-stress.html) | targeted_stress：维持目标计算负载 | 部分 | **按需** | TargetStressTestResult 已有；补是否达到目标、持续时长、波动与错误。 |
| [I11](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/targeted-power.html) | targeted_power：驱动到目标功率并判断达标 | 部分 | **按需** | TargetPower 可复用；验证 SKU、散热、工具和停止条件后纳入套件。 |
| [I12](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/nvbandwidth.html) | nvbandwidth：外部工具执行传输测试与矩阵校验 | 部分 | **替代** | 复用本地带宽工具和 HyQual，核对测试拓扑、单位与输出版本。 |
| [I13](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/memtest.html) | memtest：可选显存数据图案与循环 | 部分 | **按需** | 有 MemtestCL；拆图案、覆盖空间、迭代和错误位置，验证新卡运行支持。 |
| [I14](https://docs.nvidia.com/datacenter/dcgm/latest/reference/diagnostics/plugins/pulse-test.html) | pulse_test：快速变化的负载与供电瞬态 | 待证 | **条件** | EDPp 名称相近不能判等价；确认波形、采样精度、板卡和电源边界。 |
| [I15](https://github.com/NVIDIA/DCGM/blob/1af5aebcfd6ba86c99088ef3d3cb3c8041b36c54/nvvs/plugin_src/CMakeLists.txt) | NCCL Tests 插件与集合通信结果字段 | 未见 | **替代** | 有源码插件入口；以 RCCL 校验数据正确性和通信退化，区别于跨机整套编排。 |
| [I16](https://github.com/NVIDIA/DCGM/blob/1af5aebcfd6ba86c99088ef3d3cb3c8041b36c54/nvvs/plugin_src/CMakeLists.txt) | CPU SDC 插件：主机静默数据损坏测试 | 未见 | **条件** | 另接 CPU 团队工具，DCU EDPp 不代表 CPU 检测；需平台适配。 |
| [I17](https://docs.nvidia.com/datacenter/dcgm/latest/reference/field-identifiers.html) | EUD、CPU EUD、NIC EUD 等厂商专项结果入口 | 专属 | **不对齐** | 有字段或接入点不等于包含测试程序；接海光或对应厂商结果，不承诺原厂认证能力。 |
| [I18](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-diag.html) | 结构化结果、错误码、隔离建议、日志、失败统计和退出状态 | 部分 | **优先** | 已有 DiagResults；区分工具异常、无样本、未执行、豁免和硬件失败，记录复测条件。 |

### J · 跨节点诊断（5 项）

DCU 核对入口：pkg/dcgm/diag.go、pkg/service/router/api.go:3688、docs/knowledge/concepts/dtk/libraries/RCCL_API.md。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [J01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-mndiag.html) | mndiag 主机清单/文件、每机 GPU 选择、协调节点与执行身份 | 未见 | **条件** | 需要集群分配、服务账户、MPI/启动器和节点权限；由编排侧分配，DCGM 执行。 |
| [J02](https://docs.nvidia.com/datacenter/dcgm/latest/learn/modules/dcgm-multinode-diagnostics.html) | 多机任务状态、心跳、停止、超时、清理和各节点结果 | 未见 | **按需** | 先定义状态协议、日志索引和退出与测试结果分离，再接集群执行。 |
| [J03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/multi-node-diagnostics/mnubergemm.html) | mnubergemm：脉冲 GEMM、拷贝和集合通信混合，含 ubergemm2 后端 | 未见 | **替代** | 用 rocBLAS、HIP、RCCL 模拟混合压力，排查仅并发时出现的问题。 |
| [J04](https://docs.nvidia.com/datacenter/dcgm/latest/reference/multi-node-diagnostics/mnnvbandwidth.html) | mnnvbandwidth：跨机远端显存读写矩阵与逐对定位 | 待证 | **条件** | 需确认跨机 peer memory 路径；仅有 RDMA 或 AllReduce 不能宣称等价。 |
| [J05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/multi-node-diagnostics/nvloom.html) | nvloom：多卡、多机架、汇聚、组播、拥塞和延迟负载 | 未见 | **条件** | 仅大集群有价值，确认交换网络和拓扑能力后选场景；优先常规两机通信。 |

### K · 运行维护、模块与测试（5 项）

DCU 核对入口：pkg/service/main.go、pkg/dcgm/driver_caps.go、samples/tests/deviceinfos/testdata/native_stub.c。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [K01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-modules.html) | Core 常驻、模块按需加载、列状态、启动/运行期禁用 | 未见 | **替代** | 用采集器能力开关、状态和依赖隔离，不为形式一致引入动态模块框架。 |
| [K02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-introspect.html) | introspect：主机引擎 CPU 和内存占用 | 未见 | **优先** | 导出进程 CPU/RSS、队列积压、耗时与样本年龄，给共享服务设置预算。 |
| [K03](https://docs.nvidia.com/datacenter/dcgm/latest/learn/debugging-and-troubleshooting.html) | 日志级别、目标、文件与轮转、诊断和底层日志、挂起排查 | 部分 | **按需** | 已有 glog；补动态级别、请求关联、受限证据包和慢调用定位。 |
| [K04](https://docs.nvidia.com/datacenter/dcgm/latest/learn/dcgm-error-injection.html) | 软件字段注入、虚拟实体、模拟链路、NVML 回放 | 部分 | **替代** | 复用原生桩和录制数据，隔离测试进程；与真实 RAS 注入严格区分。 |
| [K05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-test.html) | 测试接口：清 XID 历史、vGPU 配置、后端查询、模块重载标记 | 未见 | **条件** | 只复用能验证本地行为的测试辅助能力，不将测试头直接承诺为生产接口。 |

### L · 独立 Exporter 和平台集成（非 DCGM 核心）（8 项）

DCU 核对入口：/public/chengdm/k8s/hcu-exporter/cmd/hcu-exporter/main.go、metrics_extra.go；deployment/hcu-dcgm-k8s.yaml。

| 编号 | NVIDIA 功能（点编号查依据） | DCU | 建议 | 对齐理由或先决条件 |
|---|---|---|---|---|
| [L01](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgm-exporter.html) | 嵌入或连接共享引擎、Prometheus 指标与采集/抓取周期 | 部分 | **优先** | HCU Exporter 已直调 Go；并行比较接服务后的值、时效和开销，只选一个主数据源。 |
| [L02](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-exporter-metrics.html) | 默认/可选指标集、CSV/ConfigMap、实体过滤、标签和采集成本 | 部分 | **按需** | 现有 GaugeVec 和采集循环；增加按能力选择、配置验证、维度预算与去重。 |
| [L03](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgm-exporter.html) | PodResources、Pod UID/标签白名单、资源名、虚拟 GPU 和 DRA 关联 | 部分 | **按需** | 已有 kubelet socket 路径；分别确认资源分配来源、动态分配与重建后映射。 |
| [L04](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgm-exporter.html) | 容器运行时与 HPC 作业目录标签、非 Kubernetes 工作负载 | 待证 | **条件** | 调度和容器运行时提供稳定映射；不得从卡上 PID 猜租户或作业。 |
| [L05](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-exporter-metrics.html) | Exporter 自有窗口计数、累计、健康、P2P、设备绑定变化 | 部分 | **按需** | 按事件序号和重启边界聚合；Prometheus 特有指标由 Exporter 维护。 |
| [L06](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgm-exporter.html) | 接口监听与超时、Web 配置、日志、性能调试和诊断转储 | 待证 | **按需** | 按部署权限、留存限额和运维需求评估；不放入公共设备库。 |
| [L07](https://docs.nvidia.com/datacenter/dcgm/latest/installation/install-dcgm-exporter.html) | 包、systemd、容器、Helm、Operator、ServiceMonitor 接入 | 部分 | **按需** | 现有 DCGM DaemonSet/Service 与 Exporter 独立；部署和抓取分别验收。 |
| [L08](https://github.com/NVIDIA/DCGM/tree/1af5aebcfd6ba86c99088ef3d3cb3c8041b36c54/testing/python3) | 示例与第三方数据输出：collectd、Fluentd、Telegraf | 未见 | **条件** | N testing/python3 有相应脚本，非核心服务承诺；有客户需要再通过外部适配器做。 |

## 四、反查：还有没有整类漏项

### 4.1 引擎模块

[模块枚举](/public/chengdm/nvidia-dcgm/DCGM/dcgmlib/dcgm_structs.h:4512) 包含常驻 Core 和 10 个独立模块。按需加载不保证平台支持，也不能由源码目录断定二进制齐备。

| ID | NVIDIA 模块与职责 | 评估编号 |
|---:|---|---|
| 0 | Core：会话、实体、字段、缓存、拓扑与统计 | A、B、C、E、F |
| 1 | NvSwitch：含交换机、链路和 ConnectX | E04–E08 |
| 2 | VGPU：虚拟机及虚拟 GPU 观测 | B12–B13 |
| 3 | Introspect：引擎自身开销 | K02 |
| 4 | Health：被动健康 | H01–H08 |
| 5 | Policy：规则、通知与违规 | H09–H15 |
| 6 | Config：配置目标与执行 | G01–G07 |
| 7 | Diag：单机主动诊断 | I01–I18 |
| 8 | Profiling：性能计数器 | D06–D14 |
| 9 | Sysmon：CPU 与核心 | D15 |
| 10 | MnDiag：多节点诊断 | J01–J05 |

### 4.2 命令入口

[dcgmi 注册表](/public/chengdm/nvidia-dcgm/DCGM/dcgmi/CommandLineParser.cpp:290) 的 17 个子系统如下；另有全局帮助和版本。右侧编号为关联评估，部分能力需通过 API 使用，并非全部是该子命令的选项。独立程序 nv-hostengine、dcgmproftester、dcgm-exporter 见 A、D、L。

| 子系统 | DCU 对应入口或差距 | 关联评估 |
|---|---|---|
| [discovery](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-discovery.html) | discovery、all-device-infos | B01、B02、B03、B04、B11、D15 |
| [group](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-group.html) | group | B08、B09、A11 |
| [fieldgroup](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-fieldgroup.html) | fieldgroup | B10、C01 |
| [config](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-config.html) | Go/HTTP 配置能力，未见同名 CLI | G01、G02、G03、G04、G05、G06、G07 |
| [policy](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-policy.html) | policy；固定条件 | H09、H10、H11、H12、H13、H14、H15 |
| [health](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-health.html) | health；另有 hy-smi 健康链路 | H01、H02、H03、H04、H05、H06、H07、H08 |
| [diag](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-diag.html) | diag；等级内容不同 | I01、I02、I03、I04、I05、I06、I07、I08、I09、I10、I11、I12、I13、I14、I15、I16、I17、I18 |
| [mndiag](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-mndiag.html) | 未见统一跨机编排 | J01、J02、J03、J04、J05 |
| [stats](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-stats.html) | process 查进程，无完整 Job 生命周期 | F01、F02、F03、F04、F05、F06 |
| [topo](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-topo.html) | topo；选卡另看 API | E01、E02 |
| [introspect](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-introspect.html) | 未见对应子命令 | K02 |
| [nvlink](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-nvlink.html) | topo、HSL/XHCL API | E03、E04、E05、E06 |
| [dmon](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-dmon.html) | dmon、idmon | C08、C09 |
| [modules](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-modules.html) | 未见模块控制子命令 | K01 |
| [profile](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-profile.html) | profile；仅静态组 | D11、D12 |
| [set](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-set.html) | 有日志等分散配置，无统一引擎控制 | K03、B06 |
| [test](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgmi/dcgmi-test.html) | 测试桩；不等于内部注入命令 | C10、K04、K05 |

### 4.3 版本与可用性边界

- 4.8.0 新增可校验的硬件错误阈值、策略文件通知历史与轮转、XID 缓存摘要、部分基础单位字段及跨节点负载更新。dmon 的 --summary 和配套 --json 以 [源码](/public/chengdm/nvidia-dcgm/DCGM/dcgmi/CommandLineParser.cpp:3353) 与发布说明为准。XID 摘要依赖保留期；重启清空，不等于持久事件库。
- [diag 参数检查](/public/chengdm/nvidia-dcgm/DCGM/dcgmi/CommandLineParser.cpp:2747) 明确拒绝 debugLogFile、statspath 和 train；注释中的 view、abort 不算可用选项。test 子系统有注册，顶层帮助受 DEBUG 条件影响。注入只用于可控测试环境。
- Quick 为软件检查；Medium 增加 memory、pcie；Long 增加计算、显存带宽、目标负载与功率等；Xlong 再加 memtest、pulse_test。production_testing 按三级生产测试行为，非第五级。context_create 是按名运行。各测试依赖 SKU、权限和实际插件。源码另有 nccl_tests、cpu_sdc；EUD 等结果字段不证明包含可执行程序。
- 例如 DCU L2 已有显存带宽任务，L3 有 PCIe/XHCL/GEMM，L4 有 MemtestCL/EDPp。不能凭 L1–L4 标签认定覆盖相同；EDPp 也不能自动认作 pulse_test。

### 4.4 接口、字段与核对边界

Excel 附表从 6 个 C 头文件（dcgm_agent、dcgm_fields、dcgm_errors、dcgm_helpers、dcgm_test_apis、dcgm_multinode_internal）按 DCGM_PUBLIC_API 提取去重名称 146 个，和 dcgmlib.linux_def 的 154 个不同列名合并为 **155 个待核名称**，并非 155 个稳定 API。头文件与导出脚本不一致的注入名称单独标注，不以此推断运行库符号。Go 按 pkg/dcgm 非 _test.go 顶层公开函数 148 个和公开方法 31 个定位；含辅助函数和测试用途，不代表逐一 C/Go 对等。

字段按 762 个直接十进制编号索引，排除范围标记、未知项及别名，包含弃用项和大量端口展开；按族路由评估，不是每个 SKU 的实测清单。17 个子系统的 181 条参数声明按固定源码的 TCLAP 具名参数提取，跨命令同名会重复计数，排除注释、明确退役参数和框架自动帮助。官方目录页用作查漏索引，不把下载页面视为逐段实验验证。

本次覆盖这两个版本的公开功能、主要工具、测试辅助与官方关联集成；没有对闭源硬件实现、运行时才能枚举的插件或第三方所有版本作完整性承诺。未构建或启动 NVIDIA/DCU 服务，未改设备状态。下次补证优先核实零设备启动与重新枚举、分区计数、性能事件可并采性、跨机 peer memory 以及新卡固件对传感器和 RAS 的支持。
