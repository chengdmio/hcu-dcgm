# 单卡指标串行 / 并行计时 demo

用同一张物理卡、相同查询组和参数，对比顺序调用与每项一个 goroutine 的单轮墙钟耗时。只读查询，不启动 DCGM 服务，不进行诊断压力测试或设备配置。

## 编译与运行

在仓库根目录执行。先确认 `/public` 为共享挂载；构建、缓存、运行日志都写共享盘。需要已有 Go 依赖、CGO 编译器、HCU 驱动及 `/opt/hyhal/lib` 原生库。

```bash
findmnt -T /public -o TARGET,SOURCE,FSTYPE
mkdir -p /public/chengdm/.cache/worker-200/dcgm-go-build /public/chengdm/.tmp/worker-200/dcgm-metrics-timing
export GOCACHE=/public/chengdm/.cache/worker-200/dcgm-go-build
export TMPDIR=/public/chengdm/.tmp/worker-200/dcgm-metrics-timing
export GOTMPDIR="$TMPDIR"
go build -o "$TMPDIR/metrics-timing" ./samples/metrics_timing

# 默认单卡：预热一轮，然后串行、并行各测量一次。
"$TMPDIR/metrics-timing" -logtostderr -device 0 -profile rsmi

# 分别比较 DMI、混合查询；多轮时交替先后顺序，减少固定顺序偏差。
"$TMPDIR/metrics-timing" -logtostderr -device 0 -profile dmi -rounds 5
"$TMPDIR/metrics-timing" -logtostderr -device 0 -profile mixed -rounds 5

# 保存输出及退出码；退出码 0=测量成功，1=初始化/查询/关闭失败，2=参数错误。
set -o pipefail
"$TMPDIR/metrics-timing" -logtostderr -device 0 -profile rsmi -rounds 5 2>&1 | tee "$TMPDIR/rsmi-device0.log"
```

`-warmup 0` 可以观察首次调用；默认 `-warmup 1` 会分别预热两种模式。初始化和预热、设备枚举、日志打印不计入 `total_ms`；查询封装内的原有日志与转换、goroutine 创建/调度/等待计入。使用 `-logtostderr` 避免 glog 默认在本地临时目录写日志；不要开启高日志级别来做正式计时。

## 查询组与输出

| profile | 同卡工作量 | 数据源 |
| --- | --- | --- |
| `rsmi`（默认） | DevTypeID、MaxPower、PerfLevel、Power、GetTempByMetric(CURRENT)、MemoryPercent、MemInfo(VRAM)、GetClocksByType(SYS)、GetClocksByType(SOC)、HCUCuUsage | 10 个 Go API；MemInfo 内含两个 RSMI 查询，全部成功时共 11 个原生查询 |
| `dmi` | GetDeviceInfo、HCUUse、DeviceRemainingInfo | 3 个 DMI 查询 |
| `mixed` | 上述两组全部查询 | 13 个 Go API |

每轮打印 `serial total_ms`、`parallel total_ms`、每项耗时及错误，然后打印：

- `speedup` = 串行耗时 / 并行耗时；大于 1 表示本轮并行更快。
- `saved_ms` = 串行耗时 - 并行耗时；负数表示并行更慢。
- `reduction` = 节省时间占串行耗时的百分比。
- 任一测量查询失败：打印 `comparison=INVALID`，保留耗时和原始错误，不计算加速比，最终退出 1。预热错误单独打印；后续测量是否有效由该轮错误决定。

为了避免错误被当作成功，特意使用会向上传递错误的公开 getter；没有用当前忽略底层错误的 `MemoryTotal`、`MemoryUsed`、`DevBusyPercent`。不要求两次动态指标数值相等，此 demo 只比较查询时间，不校验指标数值。

## 与现有采集接口的关系

已有 `pkg/dcgm/api.go` 的 `CollectDeviceMetrics()`：按设备并行，每卡内部再启动 13 个 goroutine，采集设备身份、温度、功耗、显存、利用率、PCIe 和时钟等指标。

本 demo 测量的是上表明确列出的公开查询组，**不是该函数完整工作量的原样重放**；两种模式之间工作量一致。不拿本 demo 的单卡耗时与 `CollectDeviceMetrics()` 的全卡耗时直接计算加速比。后者当前还忽略部分字段错误，返回 nil error 不足以说明所有字段采集成功。

goroutine 可让 CGO 调用重叠，但库内同设备锁、全局锁、驱动等待及缓存都可能影响结果。DMI 支持并发调用也不代表一定更快。单卡结果不能推断跨卡锁范围；若要断言某个版本的锁行为，需要结合相应源码或锁跟踪。快查询场景下调度开销可能让并行更慢，建议结合多轮结果、硬件负载和日志中实际加载的库路径解读。

## 最小验证

```bash
go test ./samples/metrics_timing
go test -race ./samples/metrics_timing
```

测试用可控查询验证串行顺序、并行实际重叠、所有任务完成与错误保留；不拿 mock 耗时证明原生库性能。设备计时结果见项目记录 `docs/project_notes/metric-concurrency.md`。
