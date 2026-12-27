# DeziroCanvas v0.1.0 源码复现

**结论**　从 [v0.1.0 对应提交](https://github.com/qiyuanhuakai/dezirocanvas/tree/5fa141a1f50ebad1ba5f1ad4fb167c6893c5b5a8) 构建，可以逐字节复现 6 个公开归档里的主程序。6 个包中随附的 86 个文件条目也与源码中的资源对应。3 个主程序携带 `+dirty`。只需在旧构建位置留下一个未跟踪的 README，就足以复现这 3 个程序的完整字节。[原包审计](../examples/canvas/audit-v0.1.0.json) 与 [重建结果](evidence/canvas-rebuild.json) 分开保存。

| 平台 | 第一个架构，在干净目录中匹配 | 第二个架构，有未跟踪文件时匹配 | 每包随附文件 |
| --- | --- | --- | ---: |
| Windows | amd64 | arm64 | 15 |
| Linux | amd64 | arm64 | 14 |
| macOS | arm64 | amd64 | 14 |

## 复现了什么

[原工作流](https://github.com/qiyuanhuakai/dezirocanvas/blob/5fa141a1f50ebad1ba5f1ad4fb167c6893c5b5a8/.github/workflows/release.yml) 在同一工作区按顺序构建两个架构。第一个架构的程序和文档放进源码树的 `stage/`。第二次执行 Go 构建时，即使所有已跟踪文件都没有改动，未跟踪文件仍会影响构建信息。

[复验脚本](../scripts/reproduce-canvas.mjs) 从本地 Git 仓库只读取得固定标签及其下一次提交。在两个隔离的临时仓库里完成以下对照，Windows 使用 CRLF，Linux 与 macOS 使用 LF。换行方式会影响这批程序的输出字节。构建工具链为 Go 1.27.5。

1. 保持源码树干净，输出写到树外。逐一编译 6 个程序，比较大小与 SHA-256。每个系统的首个架构与原包字节相同。
2. 复制标签内的 `README.md` 到 `stage/first/README.md`。用 Git 核实它是唯一的未跟踪文件，再编译第二个架构。3 个程序都重现了原始标签、`vcs.modified=true`、长度和 SHA-256。
3. 核对 [8050d53](https://github.com/qiyuanhuakai/dezirocanvas/commit/8050d53f5eabb2bef02dc7da28184b3a4086a5ba) 只修改了发布流程。使用这个提交在树外重建 6 个程序，它们均为 `vcs.modified=false`。这个提交有单独的版本与摘要，没有替换 v0.1.0。
4. 对每个原包，SDK 只读核对主程序以外的资源。对照脚本从标签取出许可、图标、文档、汉字数据和 Windows 练习脚本，按原流程映射到最终文件名，再比较数量、总字节和有序摘要。没有执行包里的程序或脚本。

资源摘要以 `deziro-resources-v1` 和 LF 开头。每条记录由 UTF-8 归档内路径、NUL、十进制字节数、NUL、小写十六进制 SHA-256 和 LF 组成。按路径的 UTF-8 字节升序排列后计算总 SHA-256。目录项和压缩参数不进入资源摘要。完整归档另有 [已冻结的公开摘要](../examples/canvas/github-v0.1.0.json)。

## 如何复验

需准备含固定标签及修复提交的 Canvas 本地仓库、Go 1.27.5 和相应的模块缓存。脚本只用本地 Git 和文件代理。公开归档可按[复验指南](evidence/README.md)准备。假设它们在 `build/canvas`。

~~~powershell
node verify.mjs --canvas build/canvas --canvas-source "$HOME\dezirocanvas"
Get-Content -Encoding utf8 build/canvas-rebuild.json
~~~

也可只执行 `node scripts/reproduce-canvas.mjs --repo "$HOME\dezirocanvas"`，与套件内已冻结的程序和资源摘要做比较。此模式不会重新读取压缩包。

## 还缺什么

实验验证了一个足以解释字节差异的构建条件，不能推断原发布执行器当时的全部状态。没有复刻 ZIP 或 tar.gz 的压缩时间戳、顺序、权限等元数据，也没有在 Linux 或 macOS 上启动应用。原包仍为 `pending / PROOF_MISSING`。生产试点应使用新标签下的干净构建、独立来源证明和正式签名，并保留原版本历史。
