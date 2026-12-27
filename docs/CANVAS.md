# DeziroCanvas 便携包与源码复现

## v0.1.1 首次正式接入

[六个公开归档](https://github.com/qiyuanhuakai/dezirocanvas/releases/tag/v0.1.1)都包含干净的 [04caac1](https://github.com/qiyuanhuakai/dezirocanvas/tree/04caac148a759320a8177c1cb396707451d81279) 构建信息，包含早期的 [8050d53](https://github.com/qiyuanhuakai/dezirocanvas/commit/8050d53f5eabb2bef02dc7da28184b3a4086a5ba) 修复。应用固定使用 `sdk@v0.2.0-dev.2`。六个压缩包和校验表共用一份 [GitHub Actions 来源证明](https://github.com/qiyuanhuakai/dezirocanvas/actions/runs/52147804370)。[发布校验](RELEASE.md)另外检查签名目录和各包中的实际程序。

在 Windows 和 Ubuntu 分别从相同标签重建，以下六个解压出的主程序逐字节匹配。另核对 86 个随附文件条目，比较文本时统一换行。表中给出的是程序摘要。要验证压缩包，请使用该版本随附的 [SHA256SUMS.txt](https://github.com/qiyuanhuakai/dezirocanvas/releases/download/v0.1.1/SHA256SUMS.txt) 和 `provenance.sigstore.json`。

| 目标 | 检出换行 | 主程序 SHA-256 |
| --- | --- | --- |
| windows-amd64 | CRLF | `6b8bcd0139e5eacc38f7b42bb1c4bc431d1db92c8602eb0137d7324e842afe40` |
| windows-arm64 | CRLF | `3419ff3615aff02cca5cd1ba2db84b42bde17e633ecd57ee88eaf1446f9813a1` |
| linux-amd64 | LF | `7db05920f15878974b139ccee6486d6da744c9430910e2f9d7419cb44471673d` |
| linux-arm64 | LF | `3048f1e1ee025e746f95ca3bc23b68ad547e16bb2ccd7e23260d302095adb963` |
| darwin-amd64 | LF | `92ceb4fb188ef6e1cd341c01e35d4a421c794e08172963d3142408d42ae2f53d` |
| darwin-arm64 | LF | `acb5456da38ff5f90fe9407c2f69ec55acee0b030324e41bffa8d9189da721dd` |

按 [v0.1.1 工作流](https://github.com/qiyuanhuakai/dezirocanvas/blob/v0.1.1/.github/workflows/release.yml)选用 Go 1.27.5、构建标记和链接参数。Windows 目标检出前设置 `core.autocrlf=true`，另外四个目标使用 `false`。输出放在源码树以外。字体许可文本由 `go:embed` 嵌入，改变换行会影响最终程序。[后续提交](https://github.com/qiyuanhuakai/dezirocanvas/commit/5a6daf41fcc6ad8745bfbd6a3c8691ed12526589)已为后续版本固定相关文件的换行。

首次安装请在[下载页](https://deziro.qiyuaner.moe/#dezirocanvas)选择系统和处理器。v0.1.0 用户需手动升级一次。v0.1.1 可以在「设置 → 软件更新」检查、下载并验证后定位文件。请在退出或重新检查前自行复制或解压，不会自动替换正在运行的程序。

### 验收发现的界面问题

在没有系统中文字体的 Linux 环境中，v0.1.1 的中文按钮可以被定位，文字却可能显示为空白。已发布的 v0.1.1 可通过安装中文字体后重启或在设置里选择 English 解决。[后续修复](https://github.com/qiyuanhuakai/dezirocanvas/commit/7f321310082d6ea9c3780a645ce82b4136523aca)让 Linux 复用已有的 Noto Sans SC 字体，增加按钮文字是否可见的渲染检查。修复不改变 v0.1.1 的标签和附件。

离屏测试使用与产品相同的控制器，先检查当前版本，再输入较低版本号以触发新版提示、下载、校验、文件定位回调和退出清理。测试使用临时目录并拦截文件管理器调用。它没有改造 v0.1.0，也不代表跨系统安装和回滚已经通过。

## v0.1.0 历史样本

**结论**　从 [v0.1.0 对应提交](https://github.com/qiyuanhuakai/dezirocanvas/tree/5fa141a1f50ebad1ba5f1ad4fb167c6893c5b5a8) 构建，可以逐字节复现 6 个公开归档里的主程序。6 个包中随附的 86 个文件条目也与源码中的资源对应。3 个主程序携带 `+dirty`。只需在旧构建位置留下一个未跟踪的 README，就足以复现这 3 个程序的完整字节。[原包审计](../examples/canvas/audit-v0.1.0.json) 与 [重建结果](evidence/canvas-rebuild.json) 分开保存。

| 平台 | 第一个架构，在干净目录中匹配 | 第二个架构，有未跟踪文件时匹配 | 每包随附文件 |
| --- | --- | --- | ---: |
| Windows | amd64 | arm64 | 15 |
| Linux | amd64 | arm64 | 14 |
| macOS | arm64 | amd64 | 14 |

### 复现了什么

[原工作流](https://github.com/qiyuanhuakai/dezirocanvas/blob/5fa141a1f50ebad1ba5f1ad4fb167c6893c5b5a8/.github/workflows/release.yml) 在同一工作区按顺序构建两个架构。第一个架构的程序和文档放进源码树的 `stage/`。第二次执行 Go 构建时，即使所有已跟踪文件都没有改动，未跟踪文件仍会影响构建信息。

[复验脚本](../scripts/reproduce-canvas.mjs) 从本地 Git 仓库只读取得固定标签及其下一次提交。在两个隔离的临时仓库里完成以下对照，Windows 使用 CRLF，Linux 与 macOS 使用 LF。换行方式会影响这批程序的输出字节。构建工具链为 Go 1.27.5。

1. 保持源码树干净，输出写到树外。逐一编译 6 个程序，比较大小与 SHA-256。每个系统的首个架构与原包字节相同。
2. 复制标签内的 `README.md` 到 `stage/first/README.md`。用 Git 核实它是唯一的未跟踪文件，再编译第二个架构。3 个程序都重现了原始标签、`vcs.modified=true`、长度和 SHA-256。
3. 核对 [8050d53](https://github.com/qiyuanhuakai/dezirocanvas/commit/8050d53f5eabb2bef02dc7da28184b3a4086a5ba) 只修改了发布流程。使用这个提交在树外重建 6 个程序，它们均为 `vcs.modified=false`。这个提交有单独的版本与摘要，没有替换 v0.1.0。
4. 对每个原包，SDK 只读核对主程序以外的资源。对照脚本从标签取出许可、图标、文档、汉字数据和 Windows 练习脚本，按原流程映射到最终文件名，再比较数量、总字节和有序摘要。没有执行包里的程序或脚本。

资源摘要以 `deziro-resources-v1` 和 LF 开头。每条记录由 UTF-8 归档内路径、NUL、十进制字节数、NUL、小写十六进制 SHA-256 和 LF 组成。按路径的 UTF-8 字节升序排列后计算总 SHA-256。目录项和压缩参数不进入资源摘要。完整归档另有 [已冻结的公开摘要](../examples/canvas/github-v0.1.0.json)。

### 如何复验

需准备含固定标签及修复提交的 Canvas 本地仓库、Go 1.27.5 和相应的模块缓存。脚本只用本地 Git 和文件代理。公开归档可按[复验指南](evidence/README.md)准备。假设它们在 `build/canvas`。

~~~powershell
node verify.mjs --canvas build/canvas --canvas-source "$HOME\dezirocanvas"
Get-Content -Encoding utf8 build/canvas-rebuild.json
~~~

也可只执行 `node scripts/reproduce-canvas.mjs --repo "$HOME\dezirocanvas"`，与套件内已冻结的程序和资源摘要做比较。此模式不会重新读取压缩包。

### 旧样本的边界

实验验证了一个足以解释字节差异的构建条件，不能推断原发布执行器当时的全部状态。该历史实验没有复刻 ZIP 或 tar.gz 的压缩时间戳、顺序、权限等元数据，也没有在 Linux 或 macOS 上启动旧版。旧版归档仍为 `pending / PROOF_MISSING`，只保留作回归样本。
