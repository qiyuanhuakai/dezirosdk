# 用真实便携包做本地更新演练

`dz trial` 用本地归档、构建矩阵和一份发布快照，检查从候选包到客户端暂存的流程。适合验证自己生成的 Go 应用能否被正确识别。程序不会联网、运行候选程序、替换现有应用、分发密钥或部署站点。所有结果都带 `productionReady=false`。

只想立即体验更新判断，可以使用 [Starter 离线演练](../preview/lab-result.png) 或 `dz demo`。那一组样本只含文本，没有可执行程序。DezirClip 保留原 Host 和签名通道，请使用 [`dz clip`](DEZIRCLIP.md)。

## 准备输入

按[便携包构建指南](BUILD.md)生成已经打标签的干净候选包，再从对应的 GitHub Release 独立取得附件记录。把快照保存为 `github.json`，格式参考 [Canvas 快照](../examples/canvas/github-v0.1.0.json)。快照是外部输入，命令只验证内容的一致性，不能证明它来自 GitHub。不要用自己计算的待验摘要冒充独立回读。

以下以 `dezironotes` 的 v0.1.0 为例，实际运行时替换 ID、版本和文件。`--artifacts` 指向版本目录的上一级。输入和输出目录不得互相包含。

~~~text
build/
  releases/
    v0.1.0/
      matrix.json
      github.json
      dezironotes_0.1.0_windows_amd64.zip
      dezironotes_0.1.0_linux_arm64.tar.gz
      …矩阵中其余所有文件
~~~

~~~powershell
.\bin\dz.exe trial --id dezironotes --tag v0.1.0 --current 0.0.1 --resume-check --pipe-check `
  --artifacts build/releases --out build/notes-trial
Get-Content -Raw -Encoding utf8 build/notes-trial/result.json | ConvertFrom-Json
~~~

源码用户先执行 `node verify.mjs`，再用 `.\build\dz.exe`。`--current` 是演练中假设的已装版本。可显式选择 `--preview` 接受预发布候选。输出父目录必须存在，目标目录必须是全新路径。应用和缓存不依赖组织密钥。请勿将演练根或目录用于真实客户端。

## 通过后检查什么

| 字段或文件 | 所代表的检查 |
| --- | --- |
| `archivesMatched` 与 `targets` | 每个声明的目标、版本、程序名、入口、架构、模块、源提交和 SHA-256 与发布输入匹配。每个归档都按目标模拟一次客户端读取 |
| `pipeCheckRequested` 与 `targets[].pipe` | 启用 `--pipe-check` 后，每个接收子进程独立计算的字节数和 SHA-256 都应与同一行的 `asset` 一致 |
| `resumeCheckRequested` 与 `targets[].resume` | 启用 `--resume-check` 后，每个文件的 `requests` 应为 2。`offset` 与 `remaining` 相加应等于文件大小 |
| `root.json`、`policy.json` | 本次演练独立的公开信任根和产品策略。签名私钥仅在内存中使用。下次演练使用全新密钥，两个目录互不信任 |
| `bundle/` | 已签署的 v1 目录和 v2 顶层元数据。最短有效期约 4 小时，到期后用新目录重新演练 |
| `repository/head.json`、`localRevision` | 本地条件提交写入的新版本。`idempotentRetry=true` 表示相同快照再次提交不会产生新版本 |
| `temporaryFilesRemoved` | 每份下载均已关闭，会话缓存不再包含制品。仅保留复核需要的本地元数据和结果 |
| `installed`、`productionReady` | 两者始终为 `false`。下载、内容复验、宿主交接和安装属于不同阶段 |

演练读取同一个暂存文件，重新计算全量摘要后再解码私有副本。解析期间需要额外临时空间。文件路径只用于显示。即使界面显示 100%，还需等待签名绑定、内部程序和快照复查完成。

## 在本地演练中断

`--resume-check` 使用[本地响应器](../sdk/internal/trial/resume.go)，只交付每个归档的前半段。下一次请求必须携带对应的强 ETag 和准确的字节偏移，才会返回剩余文件。实际 SDK 负责校验响应、整份摘要、归档内容与当前信任状态。演练可以与 `--pipe-check` 一起使用，继续核对恢复后的文件。[下载策略](PROTOCOL.md#同一会话内的续传)说明何时允许重试。

## 只读跨进程检查

`--pipe-check` 是可选项。每个目标调用一次本机同一个 `dz` 程序的[只读接收模式](../sdk/internal/trial/pipe.go)。它通过管道读取已经核对过的副本，不接收归档路径，不解压、不启动候选程序。接收端按预期长度多读一个字节，短包和多余字节都将失败。

管道头不含源路径、用户设置或凭据。它把一次性随机编号、产品与版本、目标、签名绑定、当前版本、通道、策略和快照的指纹关联到本次检查。接收端必须在三分钟和可信记录剩余有效期两者中更短的期限内回复。只有长度、摘要和会话信息全部吻合，且目录仍然有效，命令才写出 `read_only_pipe` 测量结果。持久报告不保存一次性编号。重复、过期或属于另一轮的回复无法代替当前检查。

这条路径用于排查进程间传输。它没有验证实际安装来源、系统安装器身份、应用健康或用户的安装授权。`installed` 始终为 `false`。

## 失败与无更新

`CURRENT` 或 `WAIT_FOR_STABLE` 返回 0 但状态为 `no_change`，不会创建演练目录。判断完整成功时请同时检查 `status=allow`、`code=OK`、实际目标数量和清理结果。

- `PROOF_MISSING` 返回 2。检查缺失文件和 `unclean`。带 `+dirty` 或缺少干净构建标记的程序不能通过。即使旧程序逐字节可复现，仍需保留原始记录。
- `DIGEST_MISMATCH`、`TARGET_MISMATCH` 等规则错误返回 1。应重新核对输入、来源和构建过程。
- 参数不完整、目录重叠、目标已存在等执行错误返回 3。已存在的文件或完整目录保持原样。

[当前验收](evidence/pack-test.json) 来自隔离 Git 工程的六个真实程序。发布快照和 HTTP 响应使用本地测试数据。在 [Windows 和 Linux x64](PLATFORMS.md) 上，临时生成的 v2 桌面客户端分别经历四轮[启动与下载](PREFERENCES.md)。手动下载成功，启动时下载遇到等长篡改被拒绝，再次启动成功并跳过该版本，最后一次启动不再下载且手动检查仍可见。六个候选程序均只作为数据读回。真实 [Canvas v0.1.0](CANVAS.md) 的 3 个构建标记使整批演练停在创建测试根之前。
