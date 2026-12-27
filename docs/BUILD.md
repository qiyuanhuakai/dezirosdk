# 从生成工程到可检查的便携包

`dz pack` 面向 `dz new` 生成的项目。它调用本地 Go 工具链构建已经审阅的工程，不运行产出的程序。工具不会创建 Git 提交、签署发行版、上传附件或改动官网。构建有可能下载 Go 依赖，请只对受信源码运行。

## 试用开发构建

使用 [`dz new --owner`](MYGO-TEMPLATE.md) 创建的独立项目也支持 `dz pack` 开发构建。构建会核对 GitHub 所有者、模块路径和应用标识。这类项目沿用自己的发布地址，不生成 Deziro 官方候选矩阵。

在 Windows 整合包的 `deziro-kit` 目录运行。源码用户先运行 `node verify.mjs`，然后把命令中的 `.\bin\dz.exe` 换成 `.\build\dz.exe`。示例使用尚未创建的工程和输出目录。

~~~powershell
.\bin\dz.exe new dezironotes --name "Deziro Notes" --preset workbench --with hybrid,cli --dest ..\dezironotes
.\bin\dz.exe pack --project ..\dezironotes --dry-run
.\bin\dz.exe pack --project ..\dezironotes --target windows-amd64-portable --out ..\notes-win
Get-Content -Encoding utf8 ..\notes-win\SHA256SUMS.txt
~~~

缺省使用 `dev` 配置，可以读取工程自己的 `go.work`。不提供 `--target` 会按项目声明的全部目标构建。多次提供 `--target` 可以按需选择一部分，报告中的 `omittedTargets` 会列出未构建的目标。重复目标和未声明的目标均会导致失败。

- `deziro.project.json` 提供产品名、规范 ID、模块、版本、目标平台和策略。版本字段不带 `v`，命令生成对应的 Git 标签名。Go 模块、产品仓库、安装标识和声明必须一致。
- Windows 与 macOS 输出 ZIP，Linux 输出 tar.gz。每个包只含单个程序。macOS 的输出是裸 Mach-O，不含 `.app`、签名或公证。产品图标、额外资源、第三方声明和平台安装器需单独处理。
- 每个目标显式设置 `GOOS`、`GOARCH` 与 `CGO_ENABLED=0`。不支持依赖 cgo 的工程。Windows 使用 GUI 子系统。二进制读回后需匹配平台、架构、模块名和入口。
- 生成 `build.json`、`SHA256SUMS.txt` 和实际归档。先在同一父目录的临时位置构建，全部完成后才写入新目录。已有输出不会被覆盖。父目录应存在。不同源码和工具链仍可能有不同的程序字节。
- `--dry-run` 仅读取配置与 `go.mod`，显示预期文件与目标。不会调用编译器或检查发布时的 Git 状态。

## 候选构建

工程已有独立 Git 仓库、干净的工作区和与产品版本一致的本地标签时，可以使用 `candidate`。构建前后都核对 HEAD、标签及工作区状态，不使用开发期 `go.work`，不接受 `go.mod` 中的 `replace`。请将输出放在源码仓库外。使用 SDK 的桌面应用应先改为能独立解析的模块版本。

~~~powershell
.\bin\dz.exe pack --project ..\dezironotes --profile candidate --out ..\v0.1.0
~~~

候选模式额外核对各二进制中的提交、版本和 `vcs.modified=false`，通过后产生 `matrix.json`。`SHA256SUMS.txt` 只列归档。`build.json` 和 `matrix.json` 是供审阅的本地构建记录。当前没有独立的构建者认证或发布批准。

## 回读已经发布的附件

如发布流程另行授权并产生了公开 Release，保留其完整附件快照为 `github.json`，格式参考 [Canvas 样本](../examples/canvas/github-v0.1.0.json)。文件必须来自独立读取的发布记录，不能根据本地包自行填入预期摘要。`dz audit` 需要已公开且版本匹配的 Release。缺少摘要时保持待核对。

~~~powershell
.\bin\dz.exe audit --matrix ..\v0.1.0\matrix.json --artifacts ..\v0.1.0 --github-snapshot ..\v0.1.0\github.json
~~~

开发验收会在临时目录构建测试工程，生成 6 个真实程序及归档，使用**模拟的发布元数据**验证核对逻辑，并故意置换其中一个摘要。结果见 [pack-test.json](evidence/pack-test.json)。该测试没有发布产品。

如果只有候选归档和发布快照，可使用 [`dz trial`](TRIAL.md) 以临时测试密钥重放下载和程序复查。已经具备独立签名的便携产品目录也可直接执行[本地晋级演练](REHEARSAL.md)。后者要求每个已签版本的制品矩阵与附件证据完整。
