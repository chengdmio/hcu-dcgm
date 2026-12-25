# 设备名称与逗号/空格截取检查 demo

只读调用当前仓库的 DCGM Go API，验证接口能否调用，以及名称是否在第一个英文逗号或普通空格处截取。每个接口在独立子进程运行，有超时限制；一个原生接口崩溃不会中断其他检查。源码位于原项目。

## 运行

需要 Linux、Go、CGO 编译器、`/opt/hyhal/lib` 驱动库和可访问的 DCU 设备。包装脚本先验证 `/public` 已挂载，将缓存、编译临时文件和二进制写到共享目录，不安装或启动服务。

```bash
cd /home/chengdm/dcgm-dcu

# 全部接口、全部物理卡；每个接口默认最多 180 秒，包含 Init。
bash samples/device_name_check/run.sh

# 只检查某个接口或某张物理卡。
bash samples/device_name_check/run.sh -api GetDeviceInfo -device 0
bash samples/device_name_check/run.sh -api VDeviceSingleInfo
bash samples/device_name_check/run.sh -api DeviceInfos -device 1

# 只调用真实截取函数的 12 个固定样例，不执行 Init 或设备查询。
bash samples/device_name_check/run.sh -api NormalizeDevTypeName

# 观测前次统计的19个公开函数，区分卡型号、代号、供应商和MIG名称。
# 不注入名称；可能因本机不支持MIG而退出1，具体原因见QUERY_ERROR。
bash samples/device_name_check/run.sh -api audit -timeout 30s

# 测试专用：真实设备查询成功后，仅将当前测试进程成功返回的物理卡/虚拟卡 DMI 名称替换为带逗号样例。
# 不修改驱动库文件、设备配置、CU、显存或设备数量；退出后即失效。
DCGM_NAMECHECK_FIXTURE_NAME='BW200, UBB BW1000' \
  bash samples/device_name_check/run.sh
```

`-device` 控制校验对象；列表类 API 自身仍会查询全机。虚拟卡接口只检查选中物理卡上已经存在的虚拟卡，不创建、修改或删除设备。列表为空时输出 `SKIP`，不将它当成已验证虚拟卡名称。库当前枚举范围为每卡 4 个候选虚拟索引；此 demo 沿用接口范围，不保证覆盖范围外的虚拟卡。

生成的二进制位于 `/public/chengdm/.tmp/<hostname>/dcgm-device-name-check/device-name-check`。可直接运行，避免重复构建。保存日志时使用 `set -o pipefail`，再通过 `tee` 写入共享盘。

## 检查内容与判定

| 接口 | 检查内容 |
| --- | --- |
| `NormalizeDevTypeName` | 12 个固定输入与明确期望值，含逗号、空格、混合分隔符、空串与无分隔符 |
| `GetDeviceInfo` | `Name` 为归一化型号，同时打印 CU；fixture 模式与注入输入的独立期望比较 |
| `DevName` | RSMI 原始名称；不要求与 DMI 名称一致，不要求去逗号 |
| `DevTypeName` | 返回名称与同卡 `GetDeviceInfo.Name` 基准一致；fixture 模式使用已知输入的型号前缀 |
| `DeviceInfos` | `DevTypeName`、`SubsystemTypeName` |
| `GetDeviceByDvInd`、`AllDeviceInfos` | 物理卡两种名称和关联 `VirtualDevices[]` 的 `Name`、`SubsystemTypeName` |
| `CollectDeviceMetrics` | `SubSystemName` |
| `VDeviceInfos`、`VDeviceSingleInfo` | 现有虚拟卡的 `Name`、`SubsystemTypeName` |

名称检查打印 `baseline`、`got`、`want`、`ok`，拒绝空名称、逗号/空格残留、与基准或注入期望不一致和选中物理卡缺失。`baseline` 是当前 `GetDeviceInfo.Name` 的归一化结果，不是原始 DMI 字符串。fixture 模式从注入字符串独立截取期望，不调用被测函数计算期望；无注入时只证明字段格式和同卡一致性。`DevName` 仅检查调用成功及名称非空。接口错误、初始化/关闭失败、子进程崩溃或超时均计入 `FAIL`。

退出码：`0` 表示本轮无失败（可能有 `SKIP`），`1` 表示至少一个检查失败，`2` 表示参数错误；内部子进程使用 `3` 标记没有可检查的虚拟卡。

`NormalizeDevTypeName` 在首个英文逗号 `,` 或普通空格处截断；不扩展到制表符或其他空白字符。空字符串、前导逗号或前导空格会返回空串；真实设备名称检查不接受空串。

## 2026-12-02 worker-200 实测（两入口补处理前的历史记录）

- 当前源码基线 `214e12b`；编译使用原项目当前源码，已有其他未提交修改保留。
- 两张物理卡、3 张现有虚拟卡。真实 DMI 名称均为 `K100_AI`、每卡 CU=120；真实 RSMI `DevName` 为 `KONGMING`，两种数据源名称不同属于本轮观测。
- 原始设备实测：`SUMMARY PASS=10 FAIL=0 SKIP=0`。
- 将测试进程 DMI 名称替换为 `BW200, UBB BW1000` 后，同一组检查为 `SUMMARY PASS=10 FAIL=0 SKIP=0`；上述归一化接口均返回 `BW200`，原始 `GetDeviceInfo` 保留完整样例。
- `AllDeviceInfos` 会为未存在的候选虚拟索引 3–7 打印库内部错误日志，但本轮 API 返回成功，物理卡和现有虚拟卡的名称检查通过。
- 原始日志：[真实设备](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/latest.log)、[带逗号名称 fixture](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/comma-fixture.log)。

这证明当前源码与本机库组合的 Go API 能调用，且带逗号输入经过这些 Go 调用路径时会截取。未在实际 BW200/BW1000 硬件、线上 HTTP 服务、Exporter 二进制或容器中验证。聚合接口存在内部忽略字段错误的实现，本 demo 的 PASS 仅覆盖接口返回状态和上述名称字段，不代表全部监控指标都正常。

## 2026-12-02：按真实字段含义追加19项观测（历史记录）

本轮不注入名称。worker-200 两张物理卡、3张现有虚拟卡，驱动 `6.3.31-V1.5.1`；`SUMMARY PASS=15 FAIL=3 SKIP=1`。其中两项为辅助函数/兼容性检查的人工输入，不能当作实际BW型号设备数据。四项MIG相关查询没有取得可用名称：三项profile检查为NOT_SUPPORTED；设备属性检查未枚举到可用MIG，直接探测索引0也返回NOT_SUPPORTED，名称检查标记SKIP。

| 接口 / 字段 | 本机实际返回 | 字段用途与建议 |
| --- | --- | --- |
| `GetDeviceInfo().Name` | `K100_AI` | 卡型号；纳入型号统一范围 |
| `DevSubsystemName()` | `K100_AI` | 卡型号；纳入型号统一范围 |
| `ShowProductName()[].CardModel` | `K100_AI` | 卡型号；纳入型号统一范围 |
| 四个虚拟信息出口的 `SubsystemTypeName` | `K100_AI` | 与本机物理卡型号相同；纳入型号统一范围 |
| `CardSeriesList()[].SeriesName` | `K100_AI` | 本机hy-smi该字段返回卡型号；纳入型号统一范围 |
| `DevName()`、`DevBrand()`、`ShowProductName()[].CardSeries` | `KONGMING` | 本机返回代号/系列，与型号不同；不随型号规则统一截取 |
| `DevVendorName()`、`ShowProductName()[].CardVendor` | `Chengdu C-3000 IC Design Co., Ltd.` | 供应商全称；逗号是名称组成部分，应保留 |
| `DevVramVendor()`、`ShowMemVendor()[].Vendor` | `samsung` | 显存供应商；不纳入型号规则 |
| `NormalizeCardSeriesName()` | 本机两个人工输入均返回 `K100_AI` | 6.3驱动分支取第一张卡的系列名；不是按逗号截取，不宜按名字推断用途 |
| `Compatible().CardModel` | 回传人工输入；带逗号输入报“不支持的卡型号” | 输入规范化属于另一项决策，不应统一截断返回字段来掩盖匹配错误 |

“四个虚拟信息出口”指 `VDeviceSingleInfo`、`VDeviceInfos` 的 `SubsystemTypeName`，以及 `GetDeviceByDvInd`、`AllDeviceInfos` 内 `VirtualDevices[].SubsystemTypeName`。本轮追加打印这些字段，只做观测，没有断言它们已经去逗号。底层 `dmiGetVDeviceInfo` 将虚拟设备原始 `name` 填入该字段；本机观察为卡型号，不据此推断所有驱动/硬件都完全相同。

建议将8个公开函数中的上述卡型号字段作为后续修改候选；本机型号没有逗号，尚未复现真实带逗号型号造成的异常。辅助函数按实际调用用途再决定；供应商、代号、MIG profile不因字段名称含Name就加入去逗号处理。MIG需在支持的目标环境补测，不能根据本机NOT_SUPPORTED判断名称格式。

[本轮完整日志](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/name-audit.log)。只扩展demo观测功能，没有修改生产API、设备配置、服务或部署。


## 2026-12-02：归一化规则增加空格（两入口补处理前的历史记录）

按用户确认的规则，生产方法 `NormalizeDevTypeName` 改为保留首个英文逗号或普通空格前的内容。`BW1000 64G`、`BW1000 64G, UBB` 均返回 `BW1000`；`UBB BW1000` 按同一规则返回 `UBB`。此前统计的未归一化接口暂不增加调用。

旧方法在更新的demo样例上复现失败，修改后12例通过；`go test ./pkg/... ./samples/tests/...` 通过。将测试进程DMI名称替换为 `BW1000 64G, UBB` 后，原有10项检查全部通过；原始接口保留完整字符串，已有归一化字段返回 `BW1000`。这些结果不代表真实BW型号硬件验收。

[修改前复现](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/space-comma-before.log)、[修改后样例](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/space-comma-after.log)、[调用链fixture](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/space-comma-fixture.log)。


## 2026-12-02：本次接入 GetDeviceInfo / dmiGetVDeviceInfo

- `GetDeviceInfo().Name` 仅在 DMI 查询成功后调用 `NormalizeDevTypeName`；底层错误继续返回。
- `dmiGetVDeviceInfo().SubsystemTypeName` 赋值时调用同一函数。上层 `VDeviceSingleInfo`、`VDeviceInfos` 及两个物理详情接口中的嵌套虚拟卡字段同步生效。
- demo 已从“观测未处理字段”改为断言上述字段；进程内 fixture 同时覆盖成功返回的物理卡/虚拟卡名称。CU、显存、索引、容器ID等字段和真实设备配置不做替换。

| 本轮输入 | GetDeviceInfo.Name / 虚拟卡 SubsystemTypeName | demo 结果 |
| --- | --- | --- |
| 真实两张物理卡、3张现有虚拟卡 | `K100_AI` | PASS=10 FAIL=0 SKIP=0 |
| 进程内注入 `BW200, UBB BW1000` | `BW200` | PASS=10 FAIL=0 SKIP=0 |
| 进程内注入 `BW1000 64G` | `BW1000` | PASS=10 FAIL=0 SKIP=0 |
| 进程内注入 `BW1000 64G, UBB` | `BW1000` | PASS=10 FAIL=0 SKIP=0 |

日志：[真实设备](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/two-getters-real.log)、[逗号](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/two-getters-comma.log)、[空格](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/two-getters-space.log)、[混合](/public/chengdm/.tmp/worker-200/dcgm-device-name-check/two-getters-mixed.log)。

新增原生替身回归 `samples/tests/deviceinfos/names_test.go`：四组固定输入覆盖上述两个入口，检查主要非名称字段及错误传播；先在未接入时复现失败，接入后通过。`go test ./pkg/... ./samples/tests/... -count=1` 全部通过，`go vet ./samples/device_name_check`、脚本语法及 `git diff --check` 通过；独立只读代码审查未发现阻塞问题。替身测试不执行 Init，虚拟利用率路径可能读取现有 `/etc/vdev` 配置，底层利用率函数也由替身覆盖。

本机真实卡型号仍为 `K100_AI`，BW 输入是测试进程内注入，不能当作真实 BW 硬件测试。未部署、提交或推送；未验证 HTTP 服务、Exporter 或容器产物。历史记录中的“GetDeviceInfo 保留完整原始名称”仅描述本次接入前的行为；当前行为以上表及当前源码为准。
