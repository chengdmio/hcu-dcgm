# Exporter 开发者示例：普通查询串行，慢查询共用4 worker

将本目录交给Exporter开发者即可阅读和运行。代码使用真实DCGM getter，演示取值、调度、错误和指标汇总；中文注释说明每个步骤。**接入时保留Exporter全部普通查询，只将下面四种慢查询移到4 worker池。**

[交接包：源码、说明、测试与三轮实测样本](/public/chengdm/hcu-exporter/hcu-exporter/docs/project_notes/sessions/2026-12-01-slow-metrics-workers/exporter-slow-workers-demo-20261201.tar.gz)。

## 文件与阅读顺序

```text
exporter_slow_workers/
├── queries.go          # 指标→API映射；按启用指标构造任务；同义指标共用一次查询
├── scheduler.go        # 普通查询串行→慢查询4 worker→调用协程统一合并真实指标值
├── main.go             # 初始化、枚举、串行/并行对比、逐任务耗时与JSON输出
├── queries_test.go     # 指标选择与共享调用回归
├── scheduler_test.go   # 顺序、并发上限、真实重叠、跨卡结果与错误保留回归
└── README.md           # 运行方式、Exporter接入步骤和慢接口完整口径
```

`query`是“某张卡的一次API查询”；`queryResult`保留卡号、API、耗时、实际指标值和错误。`collect`返回的 `Values` 是 `map[int]map[string]float64`，与当前Exporter物理卡指标容器的形状一致。

为便于理解，本示例每卡列出温度、功率、已用/总显存4个普通查询，另加4个慢查询。两卡共16个任务，产生每卡12个指标名称。**此前164任务、91指标族的完整性能报告来自 [exporter_metrics_timing](../exporter_metrics_timing/README.md)**；本示例的耗时单独记录，不能直接替换原报告的时间或CPU/RSS结论。

## 编译与运行

本目录使用所在DCGM工程的 `go.mod`，需要已安装驱动、CGO与匹配的DMI/RSMI库。可复制整个目录到开发者使用的DCGM工程 `samples/` 下；无需原Exporter源码快照即可运行。应用到Exporter前核对其实际DCGM依赖版本。

在本机DCGM原项目根目录运行；其他环境替换项目路径和可用共享缓存：

```bash
cd /home/chengdm/dcgm-dcu
findmnt -T /public -o TARGET,SOURCE,FSTYPE
mkdir -p /public/chengdm/.tmp/worker-200/dcgm-slow-workers-20261201
export TMPDIR=/public/chengdm/.tmp/worker-200/dcgm-slow-workers-20261201
export GOTMPDIR="$TMPDIR"
export GOCACHE=/public/chengdm/.cache/worker-200/dcgm-go-build
export GOMODCACHE=/public/chengdm/.cache/worker-200/go-mod
export GOENV=off GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=off GOSUMDB=off GOFLAGS=-mod=readonly
ulimit -c 0
go build -o "$TMPDIR/exporter-slow-workers-demo" ./samples/exporter_slow_workers

# 各跑一轮，默认已是4 worker、1000ms；写入真实取值、每任务耗时和整轮耗时。
"$TMPDIR/exporter-slow-workers-demo" -logtostderr -output "$TMPDIR/developer-demo-new.json"

# 各跑三轮，按轮次交替先后顺序；选择新的文件名，保留既有结果。
"$TMPDIR/exporter-slow-workers-demo" -logtostderr -workers 4 -sample-ms 1000 -rounds 3 -output "$TMPDIR/developer-demo-new-three-rounds.json"

# 只开启CU的两个同义指标：每卡仍只有一个HCUCUSampledUsage任务。
"$TMPDIR/exporter-slow-workers-demo" -logtostderr -metrics hcu_cu_sampled_usage,hcu_cu_util
```

终端逐轮输出 `total_ms`、`ordinary_ms`、`slow_ms`，以及每任务的卡号/API/毫秒/实际值/错误。`attempted_workload_speedup` 是串行与局部并行的整轮耗时比，仅在两组任务及错误状态一致时输出；动态温度/利用率数值不要求相等。

计时包括执行任务、调度和合并结果；排除Init、设备枚举、Shutdown、打印、JSON写出和任务构造。串行的分组时间是单任务耗时之和，局部并行的分组时间是各阶段墙钟时间。返回码0表示所有调用返回nil error；查询失败返回1但保留报告；参数错误返回2。部分SDK包装会隐藏原生错误，因此nil error不保证所有原始数据有效。

## Exporter 怎样按此示例接入

当前对应位置为 `cmd/hcu-exporter/metrics_loop.go` 的 `runMetricsCollectLoop`、`collectAllHCUMetrics`、`collectDeviceMetricValues`，以及 `main.go` 的 `hcuFunctionMap`。文件路径相对于Exporter工程。迁移步骤：

1. **按 `metricsList` 选任务。** 对每张卡构造所需慢查询；三个PCIe名称合为一个任务，两个CU名称合为一个任务，两个Wave名称合为一个任务。只有当前指标级别/配置启用任一名称时才安排对应任务。整卡采样另为一个任务。
2. **普通查询保持串行。** 从原串行路径跳过这四组慢查询；其他物理卡、扩展、全局和虚拟卡查询沿用原相对顺序。`hcuFunctionMap` 中的 `hcu_sampled_usage` 原调用，以及PCIe/CU/Wave特殊分支的原调用，不能再执行一次。UMC/XHCL仍留在现有普通路径，不改10ms参数。
3. **一整轮只建立一个慢池。** 等所有普通查询结束，将所有卡的慢任务交给一个4 worker池。不要在每张卡循环里各建一个4 worker池，否则总并发会随卡数扩大，也不是此前测试的调度。每个worker循环取任务，完成一个再取下一个。
4. **worker只返回独立结果。** 像 `scheduler.go` 那样预分配结果槽位，按任务索引写入，或用结果channel回收。不要让多个worker同时写 `metricsHCUCollectMap` / 单卡 `map[string]float64`；Go普通map不支持并发写。
5. **全部完成后统一合并和导出。** `Wait()` 后由采集主协程按卡号合并，再执行既有reset、Prometheus转换/发布与采集完成时间更新。本示例失败任务保留卡号/API/原始错误，跳过失败值，不伪造成功的0；接入时需明确现有错误、旧值和缺失值策略。

目标顺序为：

```text
Init（服务生命周期内）
  → 对账/枚举
  → 其他全部查询串行：物理卡普通/扩展、全局、虚拟卡（保留原相对顺序）
  → 所有卡慢任务共用4 worker：PcieBw、HCU/CU/Wave sampled usage
  → 等待全部结束，按设备合并结果
  → 既有指标发布、采集完成标记与轮间休眠
Shutdown（全部查询结束后）
```

现有 `collectAllHCUMetrics` 在返回后才运行 `collectAllVHCUMetrics`。要严格对齐此前“全部普通任务先串行、慢池后执行”的测试，可以先收集物理卡慢任务但延后调度，在虚拟卡查询完成后运行慢池并合并。若仅在物理卡函数末尾运行慢池，虚拟查询仍串行，但阶段顺序不同，需按实际实现复测。

4个worker是同一进程内4个Go工作协程；不是4个进程、4张卡或固定占用4个CPU核。原生调用期间仍约1秒，提速来自窗口等待重叠；同卡和跨卡查询都在这个全局并发上限内。初始化/关闭不应与这些查询并发。

本次不引入后台缓存/Watch、不改采样窗口或数值公式。原生查询没有通用的中断手段，仅给Go层加context超时不能保证已进入C库的调用停止；如需硬超时或轮次取消，应单独设计，不能超时后放任旧轮查询与新轮重叠。

## “1秒接口”为什么此前说八个

**当前Exporter的四种慢查询，不等于DCGM所有可能耗时1秒的公开接口只有四个。**

| 入口 | 当前Exporter是否纳入这次4 worker | 时间口径 |
| --- | --- | --- |
| `PcieBw` | 是 | 无时间参数；当前两卡实测原生查询约1秒 |
| `HCUSampledUsage` | 是 | 默认传1000ms；可配置窗口 |
| `HCUCUSampledUsage` | 是 | 默认传1000ms；供两个CU名称共享 |
| `HCUWaveSampledUsage` | 是 | 默认传1000ms；供两个Wave名称共享 |
| `DevCuUtil` | 不额外安排 | CU另一入口，同一底层采样；1000ms约1秒为同链路推算，未在本次单独实测 |
| `DevWaveUtil` | 不额外安排 | Wave另一入口，同一底层采样；边界同上 |
| `XHCLBandwidth` | 当前不纳入 | Exporter传10ms；长delay可请求1000/2000/3000ms，但接受范围与长窗口耗时未实测 |
| `UMCBandwidth` | 当前不纳入 | Exporter传10ms；本机不支持，1000ms成功路径未验证，不能承诺必等1秒 |

这就是之前登记的八个直接采集主入口。除此之外，`PcieBwTest`也是同一PCIe调用链的公开入口；`ShowPcieBw`为逐卡批量查询。`GetDeviceByDvInd`、`AllDeviceInfos`、`DeviceStatus` 等组合入口内含PCIe查询，也可能累计1秒或更多。它们都不能作为额外独立慢指标重复安排。

本次复核完整工作量的串行原始JSON：约1秒的独立API确为上述四种，其他任务本机单次最大约79ms；这只是当前库/机器/配置证据，不是所有环境的耗时上界。更完整的别名、组合、Watch、初始化和诊断等待见 [调用耗时与采样窗口表](../../docs/knowledge/concepts/dcgm/DCGM_CallLatencyAndSamplingWindows.md)。

## 验证与已有性能依据

本示例的最小回归验证普通任务原顺序、普通与慢阶段不重叠、所有卡合计最多4慢任务且实际重叠、跨卡结果与错误不丢失、同义指标共享任务与禁用指标不安排任务。完整164任务的既有结论为8.676→2.442秒、平均CPU占整机16核0.33%→1.12%；逐轮CPU/RSS/线程和证据见 [性能报告](/public/chengdm/hcu-exporter/hcu-exporter/docs/project_notes/sessions/2026-12-01-slow-metrics-workers/report.md)。

2026-12-01已在worker-200、2物理卡、1000ms、4 worker下实跑本示例各三轮，6次均16任务、每卡12指标名称、返回错误0，进程退出0；CU/Wave同义指标共享值、PCIe收发与合计映射校验通过：

| 轮次 | 串行查询耗时 | 局部4 worker查询耗时 |
| --- | ---: | ---: |
| 1 | 8.337秒 | 2.110秒 |
| 2 | 8.302秒 | 2.115秒 |
| 3 | 8.318秒 | 2.100秒 |
| 平均 | **8.319秒** | **2.108秒** |

本示例基础/race回归、`go vet`、独立构建及只读代码审查已通过，原完整计时demo回归仍通过。原始JSON、stdout/stderr和源码/二进制指纹保存在 [开发者示例实测证据](/public/chengdm/hcu-exporter/hcu-exporter/docs/project_notes/sessions/2026-12-01-slow-metrics-workers/developer-demo/verification.json)。交接压缩包附带同一份 `evidence/`，拿到其他机器也可查看。此小示例只计时间和取值，本轮未为它另采CPU/RSS。

本示例源码属于DCGM工程，尚未改生产Exporter、部署或提交。采用前以开发者实际使用的DCGM版本、库、卡数和启用指标验证行为与数值。
