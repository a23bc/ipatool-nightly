# 三渠道构建验证记录：2026-12-02

## 发布与来源

构建配方提交：`421cd32835d51ac674701d9242ceedf34837e2ea`。
[完整构建运行 46874886296](https://github.com/a23bc/ipatool-nightly/actions/runs/46874886296) 的 27 个任务全部成功。
每个渠道发布六个平台的包、各自校验文件、SHA256SUMS 和 manifest.json。

| 渠道 | 完整版本 | 上游引用 | 提交 | GUI 加密协议 |
| --- | --- | --- | --- | --- |
| nightly | `2.8.1-nightly.20261202.7.1+3b02b4c55576` | main | `3b02b4c55576` | 0 |
| nightly-patch | `2.8.1-nightly-patch.20261202.7.1+3b02b4c55576` | main | `3b02b4c55576` | 1 |
| stable-patch | `2.8.1-stable-patch.20261202.7.1+3e84853e2e5d` | v2.8.1 | `3e84853e2e5d` | 1 |

GUI 的实际渠道解析器也验证了三份线上清单；普通 Nightly 不带补丁，两个 Patch 渠道明确标记相同协议。

另外通过 Release 说明中的固定运行 nightly.link 链接，实际 GET 下载三个渠道的 macOS Intel ZIP，
最终均返回 HTTP 200。ZIP 完整性、包内 tar.gz 的 SHA-256、校验文件、平台元数据与
build-info.json 的来源字段全部一致；普通 Nightly 的补丁列表为空，两个 Patch 包的协议均为 v1。

## 无变化时跳过编译

[手动检查运行 46877733284](https://github.com/a23bc/ipatool-nightly/actions/runs/46877733284) 设置 force=false。
只有三个 resolve/check 任务执行并成功；每个渠道的 test、build、publish 均跳过。
检查日志分别确认 main / v2.8.1 和配方与上次成功发布一致。没有新 Actions artifacts，已有版本与 Release 资产保持不变。

## 本地与应用验证

- 构建仓库 35 项 Python 测试通过；在 Patch 渠道环境变量下也通过。actionlint v1.7.12 验证两个 workflow 通过。
- 上游 main 与 v2.8.1 分别应用补丁，完整 Go 测试通过；CI 又分别验证三个渠道。
- GUI 0.3.3 开发构建：707 项测试、类型检查、lint、构建和 macOS Intel 目录打包通过。
- 打包后的应用实际显示收益、代价、三渠道区别、全局路由影响与确认操作。取消时不下载、不切换。
- 在隔离目录内模拟下载失败，原账户存储、默认引擎和模块选择保留；重试安装后才启用加密并应用已确认的 Patch 路由。
- 使用 Electron 的真实下载链路安装线上 Stable Patch：校验清单、原站 sidecar、压缩包哈希、来源及 CLI 版本通过。
- 由实际下载的 Go 引擎读取合成的加密账户记录；退出并重新打开后，渠道、账户密钥及身份仍一致，零网络请求即可恢复。
- 原存储的文件标记、已完成下载记录与下载文件保持原样。测试禁止调用系统 security 工具，实际调用数为零。

这些应用冒烟只使用合成账户与临时目录。启动器为测试单独替换 OS 密钥包装，不会写入应用源码或发布包。
**未使用真实 Apple 账号重新登录或下载，也不代表已验证真实 OS 钥匙串授权、跨设备密钥恢复或所有平台的认证流程。**
Windows ARM64 只有交叉编译，CI 不原生执行该目标。GUI 本次是开发构建，没有提升正式版本号或发布 GUI 正式版。
