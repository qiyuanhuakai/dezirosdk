# 用 Deziro Native Kit 创建 MyGo 应用

从套件根目录开始，安装 Go 1.27.5 或兼容的更新版本。把下例中的 `example-team` 换成自己的 GitHub 账号或组织名。生成命令只在本地创建文件，不创建 GitHub 仓库。

## 从一个窗口开始

~~~sh
go -C sdk run ./cmd/dz new my-counter --name "My Counter" --owner example-team --preset minimal --kit .. --dest ../../my-counter
go -C ../my-counter test ./...
go -C ../my-counter run .
~~~

`minimal` 使用 MyGo 和 Deziro UI，带一个可点击的计数器、测试和跨平台构建工作流。生成的项目不依赖本地 Kit 和更新模块，可以单独移动或提交到自己的仓库。

## 从文档编辑器开始

~~~sh
go -C sdk run ./cmd/dz new my-notes --name "My Notes" --owner example-team --preset workbench --kit .. --dest ../../my-notes
go -C ../my-notes test ./...
go -C ../my-notes run . -tools
~~~

![通过 workbench 生成的 My Notes 文档页](../preview/my-notes.png)

点击“新建文档”打开独立编辑窗口，或打开已有 UTF-8 文本。主窗口还包含文本统计、设置和外观切换。可以在 `workbench.go` 修改文档行为，在 `workspace.go` 改工作区，在 `strings.go` 调整文案。外部项目默认用应用 ID 的首字母作图标，在 `view.go` 中可以更换。

生成的 README 列出当前预设和所选功能的运行、测试和修改入口。重新拉取项目后如缺少本地 `go.work`，照其中两条命令恢复。要复现上图，在套件根目录执行 `go -C ../my-notes run . -snapshot my-notes.png -tools -lang en -width 720`。截图会保存在应用目录，请使用空闲的文件名。

下图来自实际运行的 Linux 版，文档内容为演示文字。已在 Ubuntu 的隔离 X11 桌面验证新建、取消关闭、保存、再次打开和追加内容。编辑器会保留原有换行风格。文档页显示 Markdown 源码。

![My Notes 主窗口与独立编辑窗口](../preview/my-notes-linux.png)

这条命令会生成以下配置。

| 项目 | 示例值 |
| --- | --- |
| Go 模块 | `github.com/example-team/my-notes` |
| 应用标识 | `io.github.example-team.my-notes` |
| 官网按钮 | `https://github.com/example-team/my-notes` |
| Deziro 更新和官网登记 | 关闭 |

外部项目不接受 Deziro 的 `--public-key` 或 `--trust-root`。省略 `--owner` 会沿用 Deziro 原有命名，适合维护者创建系列产品。

除 `minimal` 外，默认生成本地 `go.work`。引用 SDK 时优先使用相对路径。若项目与 Kit 跨盘，或符号链接会让相对路径指向不同位置，则使用本机绝对路径。请勿提交 `go.work`。迁移电脑后，可按生成项目的 README 重建工作区。

若希望生成后单独提交应用仓库，可指定公开的 SDK 模块版本。此时 `go.mod` 固定 SDK 依赖，生成器不写 `go.work`，并直接启用 CI。完整预设列表见[根目录说明](../README.md#生成自己的工程)。

~~~sh
go -C sdk run ./cmd/dz new sketchpad --name "Sketch Pad" --owner example-team --preset workbench --sdk-version v0.2.0-dev.1 --kit .. --dest ../../sketchpad
go -C ../sketchpad test ./...
~~~

每个工程保留 `LICENSE-Deziro-Native-Kit.txt`。复制或分发模板代码时请一并保留该文件，并查阅 [MITNC-1.0](../LICENSE) 中的条件。第三方模块保留各自的许可。

## 为 Awesome MyGo 准备条目

[模板目录](https://awesomemygo.dev/templates)收录可用于创建 MyGo 应用的起点。这里对应的是整个 Kit 和 `dz new`。单独导入的更新模块是已有应用的库。[模板字段](https://github.com/yldm-ai/awesome-mygo/blob/main/packages/catalog/data/schema/template.schema.json)把项目创建命令列为必填项。

| 表单项 | 建议内容 |
| --- | --- |
| 名称 | Deziro Native Kit |
| 建议的条目标识 | `deziro-native-kit` |
| 类型 | 应用模板，`surface` 选 `native` |
| 简介 | 用六种预设生成 MyGo 原生桌面项目，包含窗口、设置、托盘、悬浮层和多文档示例，可选接入更新 SDK。 |
| English | Generate native MyGo desktop projects from six presets, with examples for settings, tray apps, overlays and multi-document windows. Update integration is optional. |
| 标签 | `native-ui`、`scaffolding`、`i18n`、`tests`、`packaging` |
| 截图 | [Linux 中文双窗口](../preview/my-notes-linux.png)，1266 × 726 PNG。也可用 [Windows 英文界面](../preview/my-notes.png)，720 × 474 PNG |
| 仓库 | [qiyuanhuakai/dezirosdk](https://github.com/qiyuanhuakai/dezirosdk) |
| 作者 | qiyuanhuakai |
| 许可 | [MITNC-1.0](../LICENSE) · Source available |

在空目录中执行以下 `use` 命令。示例在 POSIX Shell、Windows 命令提示符和 PowerShell 7 中使用 `&&`。老版本 PowerShell 可拆成两条命令。

~~~sh
git clone https://github.com/qiyuanhuakai/dezirosdk deziro-kit && go -C deziro-kit/sdk run ./cmd/dz new my-notes --name "My Notes" --owner example-team --preset workbench --kit .. --dest ../../my-notes
~~~

按[投稿说明](https://github.com/yldm-ai/awesome-mygo#readme)，网站会查找仓库 README 的首张合适截图。仓库中找不到时，表单需要手动上传或提供图片链接。截图须为横版，宽至少 600 像素，最大 5 MB，支持 PNG、JPEG、WebP。网站会处理最终图片。`added` 是网站收录时间，应由收录流程填写。

本页记录投稿建议，实际收录状态请以网站为准。
