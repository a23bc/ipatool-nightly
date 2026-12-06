# ipatool builds & patches

[![Engine builds](https://github.com/a23bc/ipatool-nightly/actions/workflows/nightly.yml/badge.svg)](https://github.com/a23bc/ipatool-nightly/actions/workflows/nightly.yml)

本仓库维护 [majd/ipatool](https://github.com/majd/ipatool) 的**构建脚本和可选补丁**。
保留原仓库地址以兼容已有链接；所有产物均为自行构建，**不是上游官方二进制**。
不发布 IPATool GUI 本体。

## 三个独立渠道

| 渠道 | 上游代码基线 | 本地源码补丁 | GUI 独立加密 | 适合的场景 |
| --- | --- | --- | --- | --- |
| [Nightly](https://github.com/a23bc/ipatool-nightly/releases/tag/nightly) | main 的确切提交 | 无 | 不支持 | 测试纯上游尚未发布的变更 |
| [Nightly Patch](https://github.com/a23bc/ipatool-nightly/releases/tag/nightly-patch) | main 的确切提交 | 加密会话 v1、版本并发查询 | 支持 | 同时需要最新上游修复与独立加密，接受回归风险 |
| [Stable Patch](https://github.com/a23bc/ipatool-nightly/releases/tag/stable-patch) | 最新非预发布的正式 release 标签对应提交 | 相同的加密与版本查询补丁 | 支持 | 需要独立加密时的默认推荐 |

Stable Patch 的“Stable”指**上游正式发布基线**，不代表补丁经过上游认可或保证无 bug。
Nightly 和 Nightly Patch 跟踪未发布的 main，可能不稳定。上游原版正式二进制仍由
[上游 Releases](https://github.com/majd/ipatool/releases) 提供。

每个平台在同一渠道内使用同一个完整源码 SHA。三个渠道有独立清单、版本号、发布标签和
下载文件；普通 Nightly 保留原下载路径与 nightly.link artifact 名称。

## 独立加密补丁：收益与限制

仅两个 Patch 渠道提供可选的 `gui-encrypted-session-v1` 协议。
未传递补丁参数时继续使用上游原有存储逻辑。

**收益**：GUI 可为每个账户使用独立的 AES-256-GCM 加密凭据和 Cookie 文件，
减少 ipatool 反复请求访问 macOS 共享钥匙串条目的密码弹窗。随机账户密钥通过一次性
标准输入管道传入，不放进命令行参数、环境变量或日志。补丁初始化失败直接退出，
不会退回共享系统凭据条目。

**需要接受的代价**：

- 需要信任我们维护的补丁、构建仓库和后续更新；它不是上游官方功能或官方签名二进制。
- 加密记录**包含 Apple 密码**。这不是“不保存密码”，而是加密保存上游所需的完整记录。
- GUI 仍用系统安全存储保护账户密钥。首次授权、钥匙串锁定或应用签名变化时，
  仍可能要求系统密码；不能承诺完全没有密码框。
- 新存储使用独立会话，首次通常需要重新登录。GUI 保留原存储会话供切回，不自动迁移明文凭据。
- 恢复需要同时具备加密会话文件、含匹配密钥的设置，以及能解锁该系统保护的环境。
  **丢失密钥无法解密，重新生成密钥不能恢复旧文件**；单独复制数据文件不等于可恢复备份。
- 默认引擎与每个单独指定版本的模块都必须支持协议。普通 Nightly、上游原版正式二进制不支持。
  GUI 应在下载与启用前明确说明全局引擎及模块选择的变化。
- 同一账户的进程按顺序执行以保护 Cookie 一致性。版本元数据批量查询在单个进程内并发，复用同一账户和 Cookie 容器。
- macOS 引擎仅临时签名（ad-hoc），无 Developer ID 签名及公证。Windows/Linux 未签名。
  CI 只做离线测试，不使用真实 Apple 凭据，不证明真实登录/下载始终正常。

## 版本元数据批量查询

两个 Patch 渠道额外提供 `get-version-metadata-batch`，普通 Nightly 保持上游代码不变。
一次最多接收 64 个版本 ID，通过 `--concurrency 1..8` 限制同时进行的查询。
单个进程只读取一次账户；令牌过期时先等当前查询结束，再统一刷新一次登录，重试过期项。
每个版本完成后立即输出一行 JSON，返回元数据或 `itemError`，无需等待较慢的版本。
令牌过期的暂时错误会等待共享刷新并重试后再输出最终结果，一项失败不会丢弃其他结果。
GUI 会先检测命令支持情况，旧引擎继续使用原来的逐项查询。

`get-version-metadata-pool` 在同一个进程内接收 JSON 行形式的动态队列。完成一项就补入下一项，
始终最多同时查询 `--concurrency` 项；替换队列会保留仍可见的查询，取消离屏项并优先处理新视口。
每次替换最多包含 64 个 ID，GUI 随完成事件持续补充，关闭输入后排空退出。
加密模式下只有此命令使用固定长度输入帧：先读取原有 43 字节密钥，再读取队列 JSON，
普通命令继续使用原来的单次密钥管道。密钥不会进入命令行、环境变量或队列 JSON。

```bash
ipatool get-version-metadata-batch -i <app-id> \
  --external-version-id <version-id-1> --external-version-id <version-id-2> \
  --concurrency 8 --format json --non-interactive
```

## 构建时机

每天 **03:17 Asia/Shanghai（19:17 UTC）**检查，GitHub 定时任务可能延迟。
每个渠道分别与最近一次**成功发布**的源码 SHA、上游引用和构建配方摘要比较。
上游源码或配方（workflow、脚本、测试、补丁）没有变化时跳过编译与发布，保留原版本和下载。
正式版标签更新只影响 Stable Patch 的源码基线；main 更新只影响两个 Nightly 渠道的源码基线。
共享配方变动可能触发三个渠道重建。

手动 Run workflow 默认同样检查变化；`force` 才会强制重建。
脚本变更推到 main 时重建。失败运行不会替代比较基线；API 错误会失败而不是假报“无更新”。
文档单独修改不触发编译。上游结构与补丁插入点不匹配时会失败，绝不悄悄发布缺少补丁的 Patch。

## 下载与验证

在对应渠道 Release 中按平台下载：

- `ipatool-<channel>-macos-amd64.tar.gz` / `macos-arm64`
- `ipatool-<channel>-linux-amd64.tar.gz` / `linux-arm64`
- `ipatool-<channel>-windows-amd64.tar.gz` / `windows-arm64`

其中 `<channel>` 为 `nightly`、`nightly-patch` 或 `stable-patch`。
每个包包含：

```text
bin/ipatool          # Windows: bin/ipatool.exe
LICENSE             # 上游 MIT 许可证
build-info.json     # 渠道、补丁协议、源码/构建 SHA、配方摘要与 CI 运行来源
```

每个渠道同时发布 `manifest.json`、`SHA256SUMS` 和每个包的 `.sha256sum`。
GUI 校验来自原站的清单、校验文件、压缩包 SHA-256 和包内来源；镜像只能加速二进制下载。
滚动发布期间若清单和文件短暂不一致，请重试，不能跳过验证。

```bash
# 示例：macOS Intel 上验证 Stable Patch
curl -fLO https://github.com/a23bc/ipatool-nightly/releases/download/stable-patch/ipatool-stable-patch-macos-amd64.tar.gz
curl -fLO https://github.com/a23bc/ipatool-nightly/releases/download/stable-patch/ipatool-stable-patch-macos-amd64.tar.gz.sha256sum
shasum -a 256 -c ipatool-stable-patch-macos-amd64.tar.gz.sha256sum
tar -xzf ipatool-stable-patch-macos-amd64.tar.gz
./bin/ipatool --version
```

每个渠道 Release 说明包含**固定到该次运行**的 nightly.link ZIP 链接。
普通 Nightly artifact 名为 `ipatool-<target>`；Patch 为 `ipatool-<channel>-<target>`。
ZIP 内包含 tar.gz、校验文件和平台元数据。Actions artifacts 保存 90 天，过期后 nightly.link
不能下载；Release 下载独立保留。不使用“最新成功运行”链接，因为成功的无变化检查没有构建产物。
新渠道首次完整构建成功前没有可下载版本。

## 验证范围

- Go 版本来自确切源码提交的 go.mod；执行 `go mod verify`。
- 每个渠道执行上游生成代码及全套 Go 测试；两个 Patch 包含额外协议、加密和损坏文件测试。
- macOS Intel/ARM、Linux x64/ARM、Windows x64 原生执行 CLI version/help 冒烟。
- Windows ARM64 在 Windows x64 交叉编译，CI 无该目标原生执行验证。
- 打包检查拒绝平台缺失、混合来源、补丁身份不符与校验错误；全部平台和测试通过后才更新该渠道。
- Actions 固定到 commit SHA；只有最终 publish job 有 release 写权限。

```bash
python3 -m unittest discover -s tests -v
```

本仓库自动化采用 MIT 许可；引擎包保留上游 MIT 许可。
[三渠道构建与应用冒烟记录](docs/smoke-test-2026-12-02.md) 列出本次已验证范围与限制。
[早期本地记录](docs/smoke-test-2026-11-29.md) 仅代表其中记录的旧构建。
