# RSMI / DMI / MIG 不支持日志检查 demo

验证当前仓库 DCGM 的“不支持”文案和返回语义：原生状态明确表示不支持时使用中性英文 INFO 和返回文案，并保留底层原因和现有返回行为；普通失败仍走原日志级别。

## 一条命令运行模拟检查

需要 Linux、Go、GCC，以及项目正常链接所需的 `/opt/hyhal/lib/` 下的 RSMI、DMI 和 MIG 库。模拟模式不需要可用的 DCU 设备，不调用 `dcgm.Init()`。带宽模拟需要本机 RSMI 库导出 UMC/XHCL 符号，以通过 DCGM 原有的符号检查；要查看旧驱动缺符号时的真实行为，可使用下面的真实模式。

```bash
cd /home/chengdm/dcgm-dcu
bash samples/unsupported_logging/run.sh
```

默认分别运行 `unsupported`、`failure`、`success` 和 `mixed` 四个场景，每项检查重复两次。全部符合预期时，最后显示：

```text
SUMMARY PASS=4 FAIL=0 OBSERVED=0
```

单独查看不支持的情况或增加调用次数：

```bash
bash samples/unsupported_logging/run.sh -scenario unsupported -repeat 3
bash samples/unsupported_logging/run.sh -scenario failure
bash samples/unsupported_logging/run.sh -scenario success
bash samples/unsupported_logging/run.sh -scenario mixed
```

模拟只在独立子进程中用 `LD_PRELOAD` 替换 demo 使用的 C 查询。RSMI/DMI 错误码到文本的转换仍使用本机原生库；不修改驱动库文件或设备配置。不同原生库版本的具体错误文案可能不同。

| Go API | 对应 C 查询 | 检查内容 |
| --- | --- | --- |
| `DevTypeID` | `rsmi_dev_id_get` | RSMI 不支持时 INFO，普通失败时 ERROR，失败仍返回 error |
| `GetDeviceInfo` | `dmiGetDeviceInfo` | DMI 不支持时 INFO，失败仍返回 error |
| `ShowProfile` | `rsmi_dev_power_profile_presets_get` | 旧展示接口的标准日志在不支持时也转 INFO |
| `DFBandwidth`、`MemoryReservedPages`、`ProcessInfoByPid` | 对应 DF、保留页、按 PID 查询 | 不支持时保留原生状态说明；保留页覆盖两阶段查询 |
| `GetClocksByType`、`SystemMigMode` | 时钟和 MIG 模式查询 | 区分明确不支持、文件错误和权限错误 |
| `ProcessHCUInfo`、`GetHyUMCStatus` | 逐进程查询、逐卡 UMC 查询 | 全部查询错误均为不支持时使用中性汇总，混有文件错误时保留失败汇总与两卡详情 |
| `XHCLBandwidth`、`HyLinkStatusByHcuId`、`GetHyLinkStatus` | XHCL 直接查询及汇总 | 保留原生不支持时返回零值和 nil 的既有行为，普通失败仍返回 error |

模拟状态：RSMI 不支持为 `RSMI_STATUS_NOT_SUPPORTED`，普通失败为 `RSMI_STATUS_FILE_ERROR`；DMI 分别为 `DMI_STATUS_NOT_SUPPORTED`、`DMI_STATUS_ERROR_NOT_INITIALIZED`；成功场景返回固定值。

## 怎样看日志与返回值

不支持场景会同时出现 INFO 日志和下面的结果行：

```text
RESULT call=1 api=DevTypeID status=UNSUPPORTED returned_error=true detail="rsmiDevIdGet is not supported by the current device or driver: RSMI_STATUS_NOT_SUPPORTED: ..." value=<unavailable>
RESULT call=1 api=GetDeviceInfo status=UNSUPPORTED returned_error=true detail="dmiGetDeviceInfo is not supported by the current device or driver: DMI function is not supported on this node." value=<unavailable>
```

`returned_error=true` 表示函数依然返回非 nil error；INFO 只代表日志级别。结果行中的 `detail` 是返回给调用方的文案，底层原始原因仍保留。

明确不支持的结果额外标记 `status=UNSUPPORTED`。普通错误仍可见 `failed` 等字样；汇总含有真实失败时不会标为 `UNSUPPORTED`。

```text
RESULT call=1 api=UMCBandwidth status=UNSUPPORTED returned_error=true detail="UMC bandwidth is not supported by the current device or driver: RSMI_STATUS_NOT_SUPPORTED: This function is not supported in the current environment." value=<unavailable>
```

失败时 `value=<unavailable>`，不将函数返回的 Go 零值解释成有效测量结果。

`ShowProfile` 既有实现会忽略单卡查询错误，返回空列表和 nil error；demo 保留并明确显示这个行为，不将它作为“底层查询成功”的证据。此接口靠日志和列表长度检查；本次日志调整没有改变其返回语义。

不做日志去重，一个调用链可能输出多条 INFO。demo 显示实际数量，不要求每次调用只输出一条。

## 在真实环境只读查询

```bash
# 初始化 DCGM，查询物理卡 0；不注入 C 返回值。
bash samples/unsupported_logging/run.sh -scenario real -device 0 -repeat 1

# 额外调用 Exporter 使用的 UMCBandwidth，采样延迟参数为 10ms。
bash samples/unsupported_logging/run.sh -scenario real -device 0 -repeat 1 -umc

# 部分环境初始化重试较慢，可增加单场景超时。
bash samples/unsupported_logging/run.sh -scenario real -device 0 -repeat 1 -umc -timeout 180s
```

真实模式调用 `Init` / `ShutDown` 和上述只读查询，不创建或修改虚拟卡、不设置设备参数、不启动服务。真实子进程清除 `LD_PRELOAD`。日志和返回值原样展示，完成后标为 `OBSERVED`，不要求当前设备支持所有接口。`OBSERVED` 不代表所有查询成功；逐项看 `returned_error`。原生崩溃、超时、初始化或关闭失败会标为 FAIL。

`-umc` 仅用于真实模式。若驱动库根本没有 UMC 符号，返回的会是 `driver does not support ...`，与 C 接口实际返回 NOT_SUPPORTED 是不同路径；本 demo 会显示实际结果。

## 产物与退出码

脚本从当前仓库编译，默认离线使用已有依赖；依赖缺失时构建失败，可显式设置 `GOPROXY` 后重试。缓存和产物放 `/public`，共享挂载缺失时停止，不回退本地盘。产物复用固定目录，不为每次运行保存整份二进制副本。

```text
/public/chengdm/.tmp/<hostname>/dcgm-unsupported-logging/
├── unsupported-logging
├── native_stub.so
└── tmp/
```

需要保存终端输出时：

```bash
set -o pipefail
bash samples/unsupported_logging/run.sh 2>&1 | tee /public/chengdm/unsupported-logging-demo.log
```

退出码：0 表示模拟检查通过或真实观测执行完成；1 表示检查失败、原生崩溃、超时或初始化/关闭失败；2 表示参数错误。构建失败返回编译工具的非零状态。测试仅验证当前源码，不代表 Exporter 等组件已使用本地修改，也不改变这些组件自行打印日志的级别。

## 2026-12-03 worker-200 验证记录

- 统一文案后，默认模拟四场景 `PASS=4 FAIL=0`；不支持场景无 WARNING / ERROR，多卡混合场景保留 `some devices failed` 及两卡各自原因。修改前同一文案检查正确 FAIL。
- 真机卡 0（K100_AI）只读复跑，UMC 实得 `NOT_SUPPORTED`，`returned_error=true`，INFO=2（含驱动能力摘要），ERROR=0。其他扩展场景由原生返回码替身覆盖。
- 本轮证据在下方共享目录，文件为 `wording-all-before.log`、`wording-all-after.log`、`wording-all-real.log`、`wording-all-go-test.log`。

此前验证：

- 默认模拟三场景 `PASS=3 FAIL=0`；不支持场景 ERROR/WARNING 均为 0，普通失败保留 ERROR 和旧标准库错误日志，成功场景无错误日志。
- 使用修改前的七个生产源文件快照，通过 Go overlay 编译同一 demo；不支持场景被正确判为 FAIL，退出码为 1。没有回滚或覆盖工作区源码。
- 真实模式查询卡 0（`K100_AI`）：`DevTypeID` 返回 `6210`，`GetDeviceInfo` 和 `ShowProfile` 成功；`UMCBandwidth` 实际返回 `RSMI_STATUS_NOT_SUPPORTED`，只输出 INFO、没有 ERROR，返回的 error 仍非 nil。这是当前节点/库组合的观测，不是所有旧卡的逐接口验收。
- 三次重复调用、错误参数、脚本语法、demo 的 `go vet` 和全量 `go test ./...` 均通过。
- 共享模块缓存的首次全量测试因缺少 `github.com/swaggo/swag` 且禁止联网下载而失败；随后离线读取既有 `/root/go/pkg/mod`，全量测试通过。构建缓存和临时产物始终在 `/public`，没有复制依赖或下载到本地盘；demo 自身默认使用共享缓存已构建运行通过。
- 原始证据保存在共享目录 `/public/chengdm/.tmp/worker-200/dcgm-unsupported-logs-20261203/`：`demo-fixture.log`、`demo-real.log`、`demo-before.log`、`demo-repeat3.log`、`demo-go-test.log`。
