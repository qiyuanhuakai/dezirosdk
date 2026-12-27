# Deziro 更新 SDK 与 MyGo Native 应用模板

**0.1 原型设计与迁移建议 · 2026-12-26**

## 一次发布，各端如何使用

产品 CI 负责构建和平台签名，再对最终文件签发更新记录。官网托管公开记录，客户端按操作系统、架构、安装形态和版本通道筛选。用户选择的下载线路只提供字节，不能替客户端改变候选版本。每个产品保留自己的升级事务、权限处理和回滚策略。

| 组件 | 责任 | 当前实现 |
| --- | --- | --- |
| deziro 官网 | 产品介绍、人工下载、公开更新目录 | 保留现有网页同步逻辑，另附 Pages 工作流补丁和验证脚本 |
| deziro-update | 通道策略、候选选择、记录验签、缓存下载、镜像接口 | 独立 Go module，无 UI 和 MyGo 依赖 |
| dzfeed | 根据本地最终制品签发每个产品的记录 | 初始化密钥、生成或更新 JSON、拒绝同版本更换文件 |
| MyGo Native 模板 | 生命周期、视图、明暗主题、工作区、更新入口、离屏快照、CI | 可生成独立仓库，内置可替换的文本计数示例 |
| deziro-ui | 通用控件和主题 | 直接依赖 ui-native，无业务凭据和网络逻辑 |
| 各应用宿主 | 系统集成、数据锁、关闭顺序、安装、重启、健康确认 | 继续沿用已存在的实现，模板没有内置无人值守安装 |

建议 SDK 独立版本化，模板只生成一次。多个产品需要同步修复的代码优先移入 SDK。等第二个应用证明某段窗口逻辑能原样复用，再考虑拆出小型 Native 宿主模块。不要让剪贴板、全局热键、常驻托盘、服务进程或 Rust IPC 成为所有新项目的默认依赖。

## 对现有仓库的观察

- [官网发布脚本](https://github.com/qiyuanhuakai/deziro/blob/c7daefd73e2f925cf575491e6c745960878638c7/scripts/sync-releases.mjs) 根据下载偏好匹配 GitHub 附件。对允许 preview 的平台，缺少正式包时会尝试预览版。这个规则适合下载页。客户端选择稳定版时必须排除全部预发布版本。
- [Pages 工作流](https://github.com/qiyuanhuakai/deziro/blob/c7daefd73e2f925cf575491e6c745960878638c7/.github/workflows/pages.yml) 在 main 推送、定时任务和手动触发时构建 _site。补丁增加一个校验步骤。现有 products.js、releases.js 和展示页不用改格式。更新目录通过提交签名记录变更，日常同步不会自动把任意新 Release 提升为客户端更新。
- [Canvas](https://github.com/qiyuanhuakai/dezirocanvas/blob/5fa141a1f50ebad1ba5f1ad4fb167c6893c5b5a8/go.mod) 采用 MyGo beta.11。官网提供跨平台便携包，适合先验证只读选版和手动下载。
- [Transito](https://github.com/qiyuanhuakai/dezirotransito/blob/075cf01345cc3b8f84e67c452ebe1948d56a6b8d/updates.go) 已管理隐藏窗口、自动检查、取消和包管理器更新。保留这些策略，先并行比较候选，不同时启动两个更新器。
- [Menu](https://github.com/qiyuanhuakai/deziromenu/blob/e3884bfbf5f25f53931ebc4ff070ea2242560376/internal/updater/channel.go) 校验 release 属性、附件、校验表和 Sigstore 材料。SDK 选出的下载包仍须通过原校验。
- [DezirClip](https://github.com/qiyuanhuakai/dezirclip/blob/master/docs/updater.md) 有独立签名索引、Host 锁、helper、macOS 身份检查和回滚流程。先仅对照版本与目标，后续通过原宿主处理升级。不要让两个更新组件同时替换文件。
- [Deziro UI](https://github.com/qiyuanhuakai/deziro-ui/tree/main/packages/ui-native) 提供控件、主题和组合。原型使用 ui-native v0.8.4 的 macos 配方，未引入预设合集。分发前按所用模块确认许可证。原型未替使用者指定新仓库许可证。

## v1 清单约定

拟使用 https://deziro.qiyuaner.moe/updates/v1/<id>.json 。产品 ID 同时对应官网产品和 qiyuanhuakai 下的 GitHub 仓库。每个产品一个 JSON 数组，最多 64 条，总大小上限 1 MiB。每条有 payload 与 signature 两个 Base64 字段，Ed25519 签名覆盖解码后的原始 payload 字节。不得重新序列化后再验签。解码后的示意结构如下，摘要与时间仅示意。

~~~json
{
  "schema": 1,
  "id": "dezirocanvas",
  "version": "v0.2.0-beta.10",
  "expires": "2027-03-01T00:00:00Z",
  "targets": {
    "windows-amd64-portable": {
      "name": "deziro-canvas_0.2.0-beta.10_windows_amd64.zip",
      "size": 12582912,
      "sha256": "<64 位小写十六进制摘要>"
    }
  }
}
~~~

- 精确匹配 windows、darwin 或 linux，amd64 或 arm64，再匹配 portable、setup、dmg、deb、rpm、appimage、managed 或 mygo。发行方明确填目标。客户端不靠文件名猜测，也不检查二进制内部的 CPU 类型。发布前应由构建流水线检查架构与目标一致。
- 标签要求 v 加完整 SemVer，当前版本可省略 v。原型不接受构建元数据后缀。稳定通道过滤所有预发布，预览通道在正式版和预览版中选最高版本。目标缺失、清单过期、签名不符与无需更新是不同状态。安装类型、CPU 架构和通道均不可自动放宽。
- 只接受固定 GitHub 仓库下由已签名 tag 和文件名构成的附件地址。可选 RawFallback 在官网请求不可用时读取官网仓库 main 分支同路径。它不能解决 GitHub 附件无法下载的问题。验签失败时禁止换源继续。
- Stage 在新缓存子目录里流式校验长度和 SHA-256，限制 1 GiB。失败清理临时文件，成功后由应用决定缓存回收。用户选择新通道时清除候选。检查和下载进行时模板锁定通道选择。正式自动安装还需要在安装前复核当前通道、包身份、签名和缓存内容。
- 默认有效期 90 天，工具允许 1 到 365 天。保留版本可用相同文件重新签发延长有效期。低频项目需要到期提醒或受保护的重新签发流程。密钥不应上传到网站。原型不提供在线轮换、吊销、阈值签名或持久化最高版本记录。单条记录签名无法证明列表完整性，服务端仍可能隐藏更新或重放未过期记录。自动安装前应建立更强的新鲜度和密钥恢复机制，参阅 [TUF 规范](https://theupdateframework.github.io/specification/latest/)。

## 下载线路与原生更新

GitHub 是默认免费线路。MirrorChyan 通过 Client.Mirror 显式设置，参数包括具体 RID、目标、平台、架构、通道、受信任 CDN 主机和读取 CDK 的回调。使用 [Mirror 酱客户端文档](https://github.com/MirrorChyan/docs/blob/main/Integration.md) 的全量包查询约定。仅接受与签名候选一致的版本和 full 类型并复核实际文件。CDK 由应用从系统凭据库按需读取，不进入站点、普通设置或日志。SDK 不提供订阅码 UI。镜像失败后应让用户主动改用 GitHub。没有真实 RID 或运营方的目标映射前，保持默认关闭。

对于用 [MyGo beta.11](https://github.com/egoist/mygo/blob/v1.0.0-beta.11/updater.go) 构建的可自更新产品，发布目标使用例如 windows-amd64-mygo，签名文件为 update-windows-amd64.json。该清单必须引用同一 tag 下的完整 GitHub 附件 URL。SDK 先验证清单摘要和版本，再交给 MyGo 校验原始归档及差量签名。此路径不经过 MirrorChyan。已有启用更新、公钥、签名归档及回滚能力的 MyGo 宿主可以采用以下接线方式。

~~~go
// offer 已从当前产品、当前平台的 mygo 目标选出。宿主必须串行执行更新会话。
if offer != nil && mygo.Updater.Enabled() {
    mygo.Updater.SetSource(update.NativeSource{Client: client, Offer: *offer})
    mygo.Updater.SetPrereleases(request.Preview)
    next, err := mygo.Updater.Check(ctx)
    // 确认 err == nil、next != nil、渠道未变化，并由用户确认后才进入宿主安装流程。
    _ = next
    _ = err
}
~~~

SetSource 是进程全局设置。模板仅做接口编译检查，不主动启用自更新。普通 go build 不会生成 MyGo 的签名更新归档。安装器、商店安装和系统包管理器需走各自的升级路径。Mirror 全量下载、MyGo 差量和第三方平台更新互相独立。

## 试点与验收

| 阶段 | 工作 | 放行条件 |
| --- | --- | --- |
| 1 · Canvas | 在测试分支发布一份真实签名清单，手动检查和下载 | 核对六个目标及缺包情况，错误架构没有候选，原有下载页完全可用 |
| 2 · Transito | SDK 与旧逻辑只读对照，复用原生安装器 | 稳定与预览、切换通道、包管理器、隐藏窗口和取消测试通过 |
| 3 · Menu、Clip | 只复用不降低原安全要求的部分 | 原有来源证明、签名、进程协调、数据锁及失败回滚用例继续通过 |
| 4 · 分发扩展 | 为已有 RID 的项目配置 Mirror 酱，优先只做全量文件 | 真机验证收费线路、失效凭据、文件不一致和用户主动切回 GitHub |
| 5 · 发布自动化 | 产品 CI 生成签名记录供官网 PR 使用，启用附件核对 | 私钥不跨项目共享，Pages 只读取公钥，清单过期有告警，部署失败不替换旧站 |

官网产品目录中已标为停止开发的 DeziroJoy 不列入迁移队列。SDK 不应迫使 C#、Rust 或 Electron 应用为了选版额外常驻 Go 服务。如未来确有需要，可用同一份签名记录与跨语言测试向量实现宿主侧读取。

## 本次验证范围

已跑通 Go 单元测试、SDK 竞态检测、go vet、Node 临时项目集成测试、生成项目构建和 MyGo CPU 离屏渲染。Windows、Linux、macOS 的 amd64 和 arm64 使用 CGO_ENABLED=0 交叉编译。已核对官网仓库的工作流补丁适用性。未在三套真机上执行安装、更新后重启或故障回滚，未调用真实 Mirror 酱付费线路或部署生产站点。官网依据仓库源码判断，未独立验证线上返回内容。
