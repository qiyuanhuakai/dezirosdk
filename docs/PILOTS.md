# 把更新 SDK 接到已有应用

DeziroCanvas 已在 [v0.1.1 源码](https://github.com/qiyuanhuakai/dezirocanvas/tree/04caac148a759320a8177c1cb396707451d81279) 中直接依赖 [SDK v0.2.0-dev.2](https://github.com/qiyuanhuakai/dezirosdk/releases/tag/v0.2.0-dev.2)。DeziroTransito 在 v0.4.10 的独立副本中接入同一模块，保留 MyGo 更新器。两个产品各自管理主窗口、设置、版本号和发布流程。其他工具可以继续独立发布，按需接入。

在已有 Go 项目中，可用 `go get github.com/qiyuanhuakai/dezirosdk/sdk@v0.2.0-dev.2` 固定开发版 SDK。下文示例使用公开模块路径，原型中的 `github.com/qiyuanhuakai/deziro-update` 仅用于历史复验。试点脚本默认查验当前本地源码，方便比较尚未发布的修改。

## 当前接入结果

| 产品 | 已经验证 | 未覆盖 |
| --- | --- | --- |
| Canvas | [应用内控制器](https://github.com/qiyuanhuakai/dezirocanvas/blob/04caac148a759320a8177c1cb396707451d81279/cmd/deziro-canvas/update_provider.go)在普通构建中使用内置公钥和 TUF 根。在 Windows、Ubuntu 的 1024×600 和 1280×720 界面下检查了三种语言、更新提示与已校验按钮 | 旧版 v0.1.0 没有此入口，需要手动更新一次。自动替换、安装和回滚未启用 |
| Transito | Windows 与 Ubuntu 的 MyGo 稳定和预览通道都读到 v0.4.10。测试覆盖错误平台、版本变化、无效签名、旧版本和三种 Linux 包清单 | 现有 v0.4.10 发行包未修改。未执行真实安装、重启或包管理器回滚 |

两个产品各完成六目标编译。以各自的 `go.mod` 构建一次，再用当前工作区的 SDK 复测。两次都运行了静态检查与竞态测试。公共模块校验和为 `h1:6Mg0cb4suymOZYPmd6JUh1KbVy4UCT6+g0MrMH99uow=`。

## 早期试点及回放范围

以下补丁说明适用于接入前的两个基线提交。新的 Canvas 生产路径通过 [dz verify](RELEASE.md) 发布，应用随包嵌入公钥与 TUF 根，用户主动检查更新。缺少信任材料时会阻断下载。

| 项目 | Windows x64 | Ubuntu x64 |
| --- | --- | --- |
| Canvas | 离屏操作设置页并手动检查，另用公开接口读到稳定版 v0.1.0 | 离线检查设置交互、错误配置和取消 |
| Transito | 由 MyGo 分别检查稳定版和预览版，均读到 v0.4.10 | 使用 v0.4.10 的实际清单，核验 deb、rpm 和 Arch 包信息与错误输入 |
| 两款应用 | 原有构建与 SDK 构建各做并发测试和静态检查，另外交叉编译六个目标 | 用独立源码副本重复并发测试、静态检查及本机编译 |

Windows 使用 Canvas `8050d53` 和 Transito `075cf01` 加本地试点改动。Linux 使用相同文件的独立测试仓库。Canvas 在两个系统上都用临时密钥验证了六个测试归档。实物发布包和本地测试包分别核对，测试密钥没有写进产品。普通产品安装、重启、回退及 macOS 图形交互尚未验收。

## 复跑

需要 Go 1.27.5、Git、Node.js 22 或更高版本，以及带有接入代码的产品源码。当前主分支的脚本识别直接模块依赖和早期 `_sdk` 覆盖文件。`v0.2.0-dev.2` 压缩包里的脚本仅支持早期覆盖文件。复测正式依赖时请用当前主分支的脚本。

Canvas 可以直接检出 `v0.1.1`。Transito 的 `v0.4.10` 原版不包含接入代码，需在独立副本中应用试点补丁。产品源码、补丁和程序均未装入 Kit。只验证 Canvas 时不需要 Transito。

从 Kit 根目录运行，路径可改为本机位置。只传一个产品即可单独测试。输出目录必须尚不存在。

~~~sh
node scripts/pilots.mjs --canvas ../dezirocanvas --out build/canvas-pilot
node scripts/pilots.mjs --transito ../dezirotransito --out build/transito-pilot
~~~

在 Windows 和 Linux 上，默认使用 Kit 随附的 [Transito v0.4.10 原始清单](../sdk/testdata/native/dezirotransito/v0.4.10)。脚本按本机架构读取清单并与[固定摘要](../sdk/testdata/native/set.json)对照，传入隔离目录中的同一份字节。无需下载应用安装包。`--live` 另行检查公开发布服务。

~~~sh
node scripts/pilots.mjs --canvas ../dezirocanvas --transito ../dezirotransito --live --race --matrix --signed-canvas --out build/pilots/local
~~~

| 选项 | 执行内容 |
| --- | --- |
| 默认 | 对比原有构建与 SDK 试点的测试、静态检查，在本机平台编译并检查依赖 |
| `--out` | 保存开发版、资源、第三方依赖记录、Canvas 的设置截图和 `report.json`。不传时只做验证 |
| `--live` | 读 GitHub 公开版本和 MyGo 清单。直接依赖 SDK 的 Canvas 还用正式依赖访问官网，在隔离状态中检查当前版和模拟旧版，下载本机归档并验证退出清理。Transito 用独立测试程序模拟旧客户端。两者均不安装程序 |
| `--race` | 为两套产品测试启用 Go 并发检查，需要本机 C 工具链 |
| `--matrix` | 交叉编译 Windows、Linux 和 macOS 的 amd64、arm64 版本。交叉编译无法证明其他系统上的桌面交互正常 |
| `--signed-canvas` | 在一次性仓库给本地源码副本打测试标签，构建六种主程序并生成只含主程序的测试包。临时密钥签署离线仓库，客户端回读后清除。不会使用产品密钥或登记线上版本 |
| `--manifests DIR` | 从另一个目录读取 [Transito v0.4.10](https://github.com/qiyuanhuakai/dezirotransito/releases/tag/v0.4.10) 的本机原始清单。必须与随附版本一致。Linux 上还会检查 deb、rpm、Arch 包签名和错误输入 |

`report.json` 中的 `source` 是产品的 HEAD，`modified` 是 Go 构建记录里的工作区修改标记。`sdkInputs` 对套件清单中的 SDK 文件和四个试点脚本按相对路径排序并做摘要，脚本在构建前后各核对一次。`manifest` 标识用于 Transito 本机测试的清单。程序和资源另有逐文件 SHA-256。相同产品提交下使用不同 SDK 可能生成不同程序。请同时核对代码改动、工具链和这些摘要。

运行 Canvas 的 `--live` 检查时，请使用与官网已批准版本相同的源码版本号。`signedDownload` 记录通过验签的包名、大小与清理结果。配合 `--out` 保存四张 `update-*.png` 设置页截图。「显示文件」检查的是传递给文件定位回调的路径。测试不会打开文件管理器或运行下载的程序。旧的覆盖文件试点只检查公开版本。

开发程序沿用原应用的设置和单实例逻辑。请在测试账户中试用。脚本只运行测试程序，不启动交付的产品窗口，不执行安装。macOS 的 MyGo 更新检查需要真实应用包，当前主机级联调在 Windows 和 Linux 上进行。

## Canvas 的手动检查

在工具条打开“设置”，滚动到语言选项下方，点击“检查更新”。提示语随简体中文、英语、世界语切换。启动、书写与练字模式均不会因更新功能产生网络请求。

只想从现有按钮查询版本时，可在后台任务调用以下函数。`current` 是当前应用版本，例如 `0.1.0`。成功后用 `notice.Newer` 判断是否有新版，`notice.Tag` 用于展示，`notice.ReleasePage` 只在用户点击时打开。网络错误和“已经是最新版”是两种结果。

~~~go
package updates

import (
    "context"
    "net/http"

    "github.com/qiyuanhuakai/dezirosdk/sdk/portable"
)

func CheckCanvas(ctx context.Context, current string) (portable.PublicNotice, error) {
    return portable.PublicLatest(ctx, http.DefaultTransport, "dezirocanvas", current)
}
~~~

最初的试点用 [`portable.NewManual`](../sdk/portable/manual.go) 统一管理检查、取消和临时下载。上例与下列控制器选一个即可，避免一次点击发出两次检查。

1. 未配置生产密钥时，`portable.PublicLatest` 提供只读版本提示。只读取产品仓库的公开稳定版。REST 配额为零时可读取同仓库 `releases/latest` 的跳转目标。禁止跟随到其他仓库，也不从响应里取安装包地址。
2. 受保护的构建可同时嵌入 `main.canvasUpdateKey` 和 `main.canvasUpdateRoot`。前者是产品公钥的标准 Base64，后者是初始可信根 JSON 原始字节的标准 Base64。任一项缺失或损坏都会阻止已配置的签名路径。根轮换和历史状态与下载缓存分开保存。
3. `portable.NewManual` 不会自动检查。宿主在按钮点击时调用 `Check`，收到 `Offered` 后由用户再次点击才调用 `Download`。`Notify` 由后台触发，宿主切回 UI 线程读取 `State`。公开提示 `Notice` 无法下载。签名目录失败不会退回公开提示。
4. 暂存成功后还要检查程序平台、版本、Git 修订和签名绑定。仅 `Verified` 允许调用 `DisplayPath` 来在文件管理器定位。重新检查或退出会清理暂存包。退出时先 `Close` 取消活动任务，事件循环退出后再 `Wait`。此流程不执行文件。

[Canvas v0.1.0 实物审计](CANVAS.md)记录了三个带 `+dirty` 的历史构建。离线演练使用独立的干净副本，不改变旧版结论。

## Transito 的现有更新器

[mygohttp.Discovery](../sdk/mygohttp/discovery.go) 只用于检查阶段。宿主按既有设置选择稳定版或预发布版，再把原有网络传输交给该适配器。适配器检查跳转链、仓库、版本、架构、完整包名称、签名字段和 Linux 包签名。合格的清单按原字节交回 MyGo。错误清单在解析前拦截。清单检查不会另起定时器或重新下载一份清单。

下面的 `base` 是应用本身用来读取公开发布清单的传输层。`key` 来自随应用发布的公钥，`preview` 取自用户已有的更新通道选项。只把返回值用于检查，不修改全局 `http.DefaultTransport`，不带账户凭据。

~~~go
package updates

import (
    "crypto/ed25519"
    "net/http"
    "runtime"

    "github.com/qiyuanhuakai/dezirosdk/sdk/mygohttp"
    "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TransitoDiscovery(base http.RoundTripper, key ed25519.PublicKey, preview bool) (http.RoundTripper, error) {
    return mygohttp.Discovery(base, mygohttp.Config{
        Policy: verify.NativePolicy{
            ID: "dezirotransito", Profile: "mygo-v1", ArchiveKey: key,
        },
        Platform:       runtime.GOOS + "-" + runtime.GOARCH,
        AllowUniversal: runtime.GOOS == "darwin",
        Preview:        preview,
    })
}
~~~

Transito 0.4.10 没有在清单中提供完整归档的 SHA-256。清单结构正确不能证明归档真实。安装仍由原有 MyGo 流程验证实际归档签名，系统管理的 Linux 安装继续使用原来的包验证、授权和包管理器。试点保留用户的自动检查与安装偏好。

## 从试点转成正式依赖

脚本为每个产品建立单独的临时 `go.work`，避免两个 MyGo 版本相互影响。报告中的 `integration.mode` 区分两种情况。

- `overlay` 用于早期补丁，单独构建时不依赖 SDK。另一次构建使用 Go `-overlay` 载入对应的 `_sdk` 文件。
- `module` 使用普通编译目录内的代码，忽略旧覆盖文件。独立构建使用产品指定的版本。报告保存该版本和模块校验和。复测时仅通过临时工作区使用当前 SDK。脚本拒绝用 `replace` 冒充发布版本。

新接入的产品应固定已验收的 SDK 版本，将更新适配代码和测试放到正常编译目录，移除旧覆盖文件并复跑独立构建。签发和晋级流程见[受保护的产品发布](RELEASE.md)。Transito 的下一步是在隔离的安装环境中验收停写、重启与回退。
