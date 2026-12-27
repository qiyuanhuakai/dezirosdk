# Windows 与 Linux 开发包

选择文件名中带系统和处理器的 ZIP，解压到可写的新目录。每个整合包都包含源码、同一个官网补丁、5 个对应系统的程序和实际依赖声明。无系统后缀的 ZIP 只含源码和文档。

| 系统 | 整合包 | 本地运行记录 |
| --- | --- | --- |
| Windows x64 | `Deziro-Native-Kit-0.2.0-dev.1-windows-amd64.zip` | [Windows 验收](evidence/verification.json) 和[隐藏窗口](evidence/windows-native.json) |
| Linux x64 | `Deziro-Native-Kit-0.2.0-dev.1-linux-amd64.zip` | [Ubuntu 24.04 / WSL2 验收](evidence/linux-verification.json)，图形测试使用 Xvfb 与隔离的 D-Bus 会话 |

这些程序用于开发和离线核对。没有安装器、自动开机项或生产密钥。`KIT-SHA256SUMS.txt` 列出本包文件，便于发现损坏。分发来源和外部摘要仍须独立核实。`THIRD-PARTY-MODULES.json` 按本平台的五个程序分别列出模块。对应的依赖声明保存在 `THIRD-PARTY-NOTICES.txt`。

[GitHub 跨平台检查](https://github.com/qiyuanhuakai/dezirosdk/actions/workflows/check.yml)另在 Intel Mac 上运行 Go 测试、竞态检测、离屏界面测试和项目生成。可手动选择 Apple Silicon 运行器。macOS 暂无套件安装包。交叉编译记录和实际运行结果请分开查看。

## Windows

在解压后的 `deziro-kit` 目录运行 PowerShell。也可直接双击 Starter 和 Workbench。

~~~powershell
.\bin\dz.exe version
.\bin\DeziroStarter.exe -clip
.\bin\DeziroWorkbench.exe -tools
~~~

## Linux

在新目录中使用保留执行权限的解压程序。文件系统须允许执行本机程序。图形界面需要 GTK 4.14 或更高版本和图形会话。

~~~sh
unzip Deziro-Native-Kit-0.2.0-dev.1-linux-amd64.zip
cd deziro-kit
sha256sum --check --quiet KIT-SHA256SUMS.txt
./bin/dz version
./bin/DeziroStarter -clip
./bin/DeziroWorkbench -tools
~~~

`dz`、`dzfeed` 和 `dzproof` 是命令行工具。只想核对一份已下载的 MyGo AppImage 时，可在本地执行下面的命令。文件名示例适用于 x64。ARM64 目标改成 `linux-arm64-appimage`，文件后缀改用 `_aarch64.AppImage`。检查无需启动 AppImage。

~~~sh
./bin/dz clip --tag v0.3.3 --target linux-amd64-appimage \
  --file "$HOME/Downloads/DezirClip-MyGo_0.3.3_amd64.AppImage"
~~~

其他平台包的检查方法见[单文件验签](DEZIRCLIP.md#校验一个下载文件)。开发包不改变产品通道或安装归属。

## 从源码复验

[统一命令](evidence/README.md)默认支持离屏操作。Windows x64 运行 `node verify.mjs --full` 会包含隐藏窗口测试。Linux x64 若已安装 GTK 4、Xvfb、xauth 和 dbus-run-session，可显式增加虚拟 X11 显示器。下列命令只使用默认测试输入，冻结实物路径需要另行给出。

~~~sh
xvfb-run -a -s "-screen 0 1280x900x24 -nolisten tcp" dbus-run-session -- \
  node verify.mjs --full --linux-window
~~~

[隐藏窗口测试](../starter/native_window_test.go)检查原生窗口句柄、隐藏状态、调整大小、英文与深色偏好的重新加载、关闭和退出。Linux 测试使用软件渲染。它没有验证 Wayland、GPU、托盘、辅助技术或真实安装。macOS 与其他架构的交叉编译只证明项目能够构建。

`node scripts/platforms.mjs --check` 对比已保存的两份验收结果。它要求两边都跑过竞态检测、各自的原生窗口测试、6 个预设、1 个组合工程和 6 组交叉编译，并逐项对照 24 份共同结果。其中包括同一组 16 个重启情形、6 个制品的模拟断线恢复、[外部项目生成](MYGO-TEMPLATE.md)、[DezirClip 首次通道切换](DEZIRCLIP.md#检查首次-native-通道切换)和[两个真实预览版](DEZIRCLIP.md#复验已发布的-native-预览版)。不同系统的运行时间和测试覆盖率可以不同。

维护者可在更新 Windows 的实物验收记录后，把满足上述条件的 Linux 验收报告传给 `node scripts/platforms.mjs --linux build/linux-ubuntu/verification.json`。脚本先检查敏感路径、验证结果和跨平台一致性，再写入 `docs/evidence/linux-verification.json`。

本机构建后运行 `node scripts/verify-dist.mjs --smoke --rebuild`，会逐项核对三个归档、程序平台、权限和摘要，实际运行当前系统对应的五个工具，再从解压出的源码执行验收。模板复验会模拟一次新检出，独立构建 `minimal`，并仅按照 README 中的命令恢复 `workbench` 的本地依赖。执行前须确认来源。`--smoke` 不应指向下载来的未知程序。
