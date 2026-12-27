# 官网接入与回放

本目录是 [Deziro 官网](https://deziro.qiyuaner.moe/) 的**接入补丁和发布工作区**。启用 Canvas 后由 [dz verify](../docs/RELEASE.md) 从受保护历史生成 v1 和 v2 目录。已对照 [官网基线提交](https://github.com/qiyuanhuakai/deziro/tree/c7daefd73e2f925cf575491e6c745960878638c7) 验证源文件、下载规则、页面和发布流程。[指纹清单](website-base.json) 固定了 8 个文本文件与 15 份页面资源。更换基线前先重新审阅差异。

## 官网当前状态

[官网首次接入提交](https://github.com/qiyuanhuakai/deziro/commit/57cdfc514910c140fdffb0e9977f8a8c1501c3e6)已通过 [Pages 部署](https://github.com/qiyuanhuakai/deziro/actions/runs/52150575496)。网站另外核对可下载版本和通过更新校验的六个归档，并提供旧版用户的[手动升级说明](https://deziro.qiyuaner.moe/#faq)。检查最新部署时，请以官网仓库及[受保护历史](https://github.com/qiyuanhuakai/deziro-release)为准。

这里的补丁保留 `c7daefd` 基线，供复现首次接入前的改动。在已接入的官网上不要重复应用。签发、晋级、生成与线上读回见[发布流程](../docs/RELEASE.md)。

## 生成和检查

从套件根目录执行。脚本对文本统一换行后检查指纹，在临时目录试应用补丁，保留传入的源码。

~~~sh
node scripts/site-bundle.mjs
node scripts/site-bundle.mjs --source ../deziro
node scripts/site-bundle.mjs --source ../deziro --live build/releases.js
node scripts/site-bundle.mjs --source ../deziro --preview build/preview
~~~

- 完整补丁位于 `dist/Deziro-Pages-0.2.0-dev.2.patch`，分发包的 `site/` 下也附有一份。`pages.patch` 是生成它的片段，请使用完整补丁。
- 裸命令只生成补丁。提供 `--source` 才会执行 `git apply --check`、在临时目录应用、回放八个产品及 33 个链接、检查 DezirClip 的桌面切换和验证静态发布门禁。
- `--live` 需要另给一份下载到本地的官网 `releases.js`。脚本仅解析其中的 JSON 数据，不执行脚本。同版本链接不一致时会失败，不同版本单独记录。[本次对比](../docs/evidence/site.json) 保留了取样时间与文件摘要。
- `--preview` 需要全新的输出目录，会额外核对全部资源。浏览器打开 `build/preview/index.html`，选择 DezirClip 即可查看 v0.3.3 迁移入口。页面采用冻结的公开发布记录，按钮指向真实的 GitHub 发布附件。没有模拟的未来版本、更新目录、域名配置或部署脚本。
- 回放期间会放置一份运行就抛错的 `products.js`。构建仍须成功。页面本身仍可在浏览器中加载产品介绍。[界面回归](../scripts/site-ui.mjs) 在独立、限制文件权限的 Node 进程中执行已核对的 `app.js`，使用静态产品样例与简化 DOM。营销文案和线上脚本都不会在构建进程中执行。

如需准备干净的基线，可在当前套件下建立只用于核对的副本。

~~~sh
git clone --no-checkout https://github.com/qiyuanhuakai/deziro.git build/site-base
git -C build/site-base checkout --detach c7daefd73e2f925cf575491e6c745960878638c7
node scripts/site-bundle.mjs --source build/site-base
git -C build/site-base apply --check ../../dist/Deziro-Pages-0.2.0-dev.2.patch
~~~

## 发布边界

1. **营销页面与人工下载。** `manual-downloads.json` 仅描述人工下载匹配规则。产品文案不能在持有构建权限的 Node 进程中执行。DezirClip 只展示与版本、系统、架构匹配的 MyGo Native 文件。缺包时保留所选架构，隐藏下载按钮。详情页、下载中心和常见问题的迁移说明固定指向 [v0.3.3](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3)。
2. **产品注册和密钥。** `update-products.json` 与 `update-keys.json` 由 Go 核心读取。Canvas 为 `active`，另五个产品为 `pending`。初始公开根位于 `update-roots`，官网仅持有公钥。营销列表有 8 个产品，两个列表用途不同。
3. **静态启动。** 两个发布变量均为空时，仅在全部产品待启用、输入和输出均无更新目录的条件下允许 `--static-only`。不读取和复制任何更新目录。已启用的站点不能用该模式绕过检查。
4. **启用更新。** 在受保护环境中独立核实并同时设置 `DZ_RELEASE_TAG` 和 `DZ_LINUX_AMD64_SHA256`。工作流只在确认二进制摘要后运行 `dz verify --profile release --check-releases`。缺少任一变量、工具校验失败或更新未获批准时均应阻止部署。发布作业与官网构建权限分离。官网不提供 `--promote`。
5. **保留上次有效目录。** 生产路径从受保护账本读回已签名的目录。缺失、过期或冲突时阻断本次 Pages 部署。`--previous` 仅供本地开发与 CI 的兼容演练。

## 当前验收

[回放数据](testdata/releases.json) 使用发布时的附件名称和状态。DezirClip 的 v0.3.3 样本直接对应 [53 个发布附件](../sdk/testdata/clip-v0.3.3/github.json)。生成的 6 条下载链接必须与 [Native 稳定通道](../sdk/testdata/clip-v0.3.3/native-stable.json) 一致。v0.4.0 只使用模拟清单。逐个移除三个系统的两个架构，测试要求该位置保持空缺。旧包、Tauri、近似文件名、未上传完成的包和预览版均不能补位。更新 API 使用 [SDK 的信任与发布流程](../docs/RELEASE.md)。

界面检查涵盖 48 种组合。下载中心和详情页分别回放三个系统、两种架构，以及实发、模拟后继、缺包和预览版四种输入。额外检查候选版误标为正式版、选择器焦点和迁移地址。浏览器另行检查了 1280 像素桌面和 320、360 像素宽的窄屏布局，未在浏览器中启动下载。

官网的定时构建、推送构建与手动构建会重新读取 Release。发布桌面产品并不会同步重建这份静态站点。对照线上版本时，请同时查看 [Pages 构建记录](https://github.com/qiyuanhuakai/deziro/actions/workflows/pages.yml) 和 [实测报告](../docs/evidence/site.json) 里的采样时间。
