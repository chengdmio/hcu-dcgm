# Exporter 全指标查询：串行 / 并行计时 demo

给Exporter开发者参考的中文注释、实际取值与接入步骤见 [最小开发者示例](../exporter_slow_workers/README.md)；本目录继续用于完整工作量的性能复现。

按已审阅 Exporter 当前工作区的 **high 全量 91 个指标族**，重放其 DCGM API 查询工作量。默认串行一次、并行一次，记录枚举、查询及整轮墙钟耗时；原始指标值不导出为 Prometheus。

当前源码包含温度、功耗/电压/风扇、时钟、利用率、显存、PCIe、DF/UMC/Hylink、ECC/RAS、互联、进程、虚拟设备和健康状态。完整名称在 `exporter-source.json`；`-list` 输出每个查询与指标族的对应。当前核对和实测见 [Exporter 项目记录](/public/chengdm/hcu-exporter/hcu-exporter/docs/project_notes/sessions/2026-11-24-metrics-timing/README.md)。

## 仅慢接口使用 4 worker（2026-12-01）

新增 `-mode compare-slow`：对比全串行与“普通查询串行、仅慢查询并行”。两种新模式 `compare-slow`、`slow-parallel` 未指定 `-workers` 时默认 **4**；原有 `parallel` / `both` 默认仍为 16。

只有以下四种独立查询进入慢任务池：

| API | 当前 Exporter 参数 | 涉及指标族 |
| --- | --- | --- |
| `PcieBw` | 无窗口参数；本机原生调用约 1 秒 | `hcu_pciebw_mb`、`hcu_pcie_receive_mb`、`hcu_pcie_sent_mb` |
| `HCUSampledUsage` | `sample-duration-ms`，默认 1000 | `hcu_sampled_usage` |
| `HCUCUSampledUsage` | 同上 | `hcu_cu_sampled_usage`、`hcu_cu_util` |
| `HCUWaveSampledUsage` | 同上 | `hcu_wave_sampled_usage`、`hcu_wave_util` |

两张卡是 **8 个慢任务**；CU / Wave 同义指标共享调用，不重复安排。`DevCuUtil` / `DevWaveUtil` 是其他入口；Exporter 当前 UMC / XHCL 的 delay 为 10ms，均不在池内。

执行方式：先按原相对顺序串行完成其他任务，再用 4 个 Go 工作协程从慢队列取任务；两阶段不重叠。普通任务之间的先后次序保留，慢任务集中到第二阶段，整份结果按原列表顺序输出。这里 4 worker 是一个进程内最多同时执行四个慢任务，不表示四个进程或固定占用四个 CPU 核。

```bash
# 完成下文编译后运行；显式指定4可清楚表达复现参数。
"$TMPDIR/exporter-metrics-timing" -logtostderr -mode compare-slow -workers 4 -sample-ms 1000 -output "$TMPDIR/compare-slow.json"

# 单独只运行局部并行一轮。
"$TMPDIR/exporter-metrics-timing" -logtostderr -mode slow-parallel -workers 4 -sample-ms 1000 -output "$TMPDIR/slow-parallel.json"
```

新增 JSON 字段：`slow_tasks` / `other_tasks` 是两组任务数；`slow_group_ms` / `other_group_ms` 在串行模式是各组任务耗时之和，在局部并行模式是各阶段墙钟时间；全量并行时不输出这两个组耗时。`total_ms` 仍为包含设备枚举的整轮墙钟时间。发生查询错误仍保存报告并退出 1，应核对错误，不能当作全部采集成功。

三轮交替实机对比、逐轮 CPU / RSS / 线程及复现脚本见 [本次报告](/public/chengdm/hcu-exporter/hcu-exporter/docs/project_notes/sessions/2026-12-01-slow-metrics-workers/report.md)。只改 demo，未改生产 Exporter 调度或部署。

## 编译、运行

在项目根目录执行，需要已有 Go 依赖、CGO、HCU 驱动和原生库。此 demo 使用**当前本地 DCGM**。Exporter 在本次环境中正常解析到的依赖是缓存 `v3.0.0`，本结果不代表该旧包或已部署 Exporter 镜像性能。

```bash
findmnt -T /public -o TARGET,SOURCE,FSTYPE
mkdir -p /public/chengdm/.tmp/worker-200/dcgm-exporter-metrics-timing /public/chengdm/.cache/worker-200/dcgm-go-build
export TMPDIR=/public/chengdm/.tmp/worker-200/dcgm-exporter-metrics-timing
export GOTMPDIR="$TMPDIR"
export GOCACHE=/public/chengdm/.cache/worker-200/dcgm-go-build
export GOMODCACHE=/public/chengdm/.cache/worker-200/go-mod
export GOENV=off GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOSUMDB=off GOFLAGS=-mod=readonly
ulimit -c 0
go build -o "$TMPDIR/exporter-metrics-timing" ./samples/exporter_metrics_timing

# 覆盖清单；这里的两张物理卡和一个虚拟设备只是构建查询清单，不调用硬件。
"$TMPDIR/exporter-metrics-timing" -list -output "$TMPDIR/coverage.json"

# 实际枚举所有物理/虚拟设备；串行一次，再以最多16个任务并行一次。
"$TMPDIR/exporter-metrics-timing" -logtostderr -mode both -workers 16 -sample-ms 1000 -output "$TMPDIR/result.json"

# 也可分别运行，便于调换先后顺序；报告使用不同文件名，避免覆盖。
"$TMPDIR/exporter-metrics-timing" -logtostderr -mode parallel -output "$TMPDIR/parallel.json"
"$TMPDIR/exporter-metrics-timing" -logtostderr -mode serial -output "$TMPDIR/serial.json"
```

默认检查 `/public/chengdm/hcu-exporter/hcu-exporter` 的七个已审阅文件 SHA256；源码不同或不在该目录时，用 `-exporter-root` 指定匹配的源码位置。发现差异会拒绝运行，需先重新审阅查询与快照；不要只改哈希绕过覆盖检查。只读查询，不创建/更新/删除 vHCU，不启动服务或压力诊断。

## 时间与覆盖口径

- `discovery_ms`：依次调用 `VDeviceInfos()` 和 `DeviceInfos()`。
- `queries_ms`：随后所有查询任务的墙钟耗时；串行执行相同任务列表，或最多 `-workers` 个任务并行（包括跨卡与同卡）。任务内部的多调用仍按原顺序执行。
- `total_ms`：枚举、构建任务、查询及覆盖统计；不包含初始化/关闭、打印、源码/库指纹采集、设备对账、Pod/Kubernetes 关联、Prometheus 转换/HTTP 输出及 `pulse` 休眠。
- 每张物理卡固定 71 个任务，另对每张其他物理卡加一个 P2P 查询；健康和进程全局各查一次；每个现有虚拟设备 5 个指标任务加一次设备 ID 标签查询。**任务数不是底层 C 调用数或时间序列数**。
- 保留 PCIe 三族、CU 两个别名、Wave 两个别名各自共享一次结果；保留每卡 ECC 五次、Hylink 三次、DF 三次、剩余资源两次重复调用。UMC 六族共享一次调用，sensor/memType/direction 按原实现展开。
- 主采集的指标顺序按当前 high 列表；扩展查询沿用 `metrics_extra.go` 的顺序。并行改变调度，同一组参数和工作量保持一致。动态设备枚举或返回错误变化会让比较标为 INVALID。
- 91 族包含派生值和别名；demo 测量它们所需的取数 API，未重放浮点派生、结果解析与 Gauge 写入。零进程、空链路、无虚拟设备或空结果不能算作所有时间序列均已验收。

## 错误与结果解读

终端及 JSON 保留每个任务的 API、设备/虚拟 ID、关联指标、耗时和错误。串行阶段结束后即保存报告，随后再更新并行阶段；进程超时/崩溃可能只留下已完成阶段。原生查询无通用取消机制，可在外层用 `timeout` 限制运行时间。

- 返回 0：所有调用返回 nil error；1：初始化/枚举/查询/关闭/报告失败；2：参数或源码快照不匹配。
- 即使两边同样失败，也打印实际耗时；只有任务列表和每项返回错误均一致，才给出 `attempted_workload_speedup`。它表示**同一尝试采集工作量的耗时比**，失败轮次不解释成全量采集成功；不同错误或设备变化则不给比值。
- 若没有虚拟设备，五个虚拟指标族列在 `not_run_families`，不会创建临时设备凑覆盖。单物理卡时没有 P2P 目标，同样列为未运行。
- `MemoryUsed`、`MemoryTotal`、`HCUClk`、`HCUMclk`、`DevBusyPercent`、`EccBlocksInfo` 等当前封装会吞掉部分底层错误；其他 API 也可能返回部分/空结果。输出特意写 `returned_nil_error`，不把它等同于数据完整。本 demo 保持调用工作量，未修复这些生产接口。
- 采样窗口在并行模式下重叠，指标取样时刻也随之变化；没有要求动态数值完全相等。耗时改善不证明所有 RSMI 接口无锁，不构成并发安全或多版本性能保证。

本机最终复测（2物理卡、3虚拟设备、164任务、1000ms窗口）：串行 8.635s，并行 1.127s，尝试工作量约 7.66x；两边均有相同 19 项查询错误。完整记录包含错误分类、版本、库指纹和原始报告链接。

## 最小验证

```bash
go test ./samples/exporter_metrics_timing
go test -race ./samples/exporter_metrics_timing
```

覆盖测试验证91族清单无遗漏/多余、共享与重复查询次数、串行顺序、并行实际重叠、错误保留及不一致工作量拒绝比较；不依赖硬件或用 mock 时间断言原生库加速。
