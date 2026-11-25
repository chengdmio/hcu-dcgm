# DeviceInfos 错误传播回归

```sh
go test ./samples/tests/deviceinfos -count=1 -v
```

- 环境：Linux、CGO、GCC，以及项目正常编译／链接所需的原生库和 Go 依赖。
- 临时产物和构建缓存按项目存储规则设置到共享盘；`t.TempDir()` 遵循 `TMPDIR`。
- 测试先编译 `testdata/native_stub.c`，仅在子进程通过 `LD_PRELOAD` 替换本路径使用的 RSMI／DMI 查询；不调用 `dcgm.Init()`，不查询真实设备。
- 调用实际的 `dcgm.DeviceInfos()` 及 HTTP handler（`httptest`，不启动服务），覆盖首卡失败、后续卡失败、正常总量、查询成功但总量为 0。
- 查询失败必须返回 nil 列表和含设备索引的错误，保留底层错误链；HTTP 返回 500。查询成功时保留返回值，HTTP 返回 200。
- 这些是可控原生查询替身下的回归，不证明目标驱动、设备或已部署服务正常，也不复现历史 DMI 初始化失败的底层原因。
