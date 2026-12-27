# 核验 Deziro Native Kit

源码仓库为 [qiyuanhuakai/dezirosdk](https://github.com/qiyuanhuakai/dezirosdk)。本项目以 [MITNC-1.0](../LICENSE) 提供源码。开发版用于生成项目、检查更新和本地演练。GitHub 构建证明记录文件来源，不能替代 Windows 平台代码签名、macOS 公证或产品更新签名。

## 核对提交

在 [提交记录](https://github.com/qiyuanhuakai/dezirosdk/commits/main/) 点击 **Verified**，查看 GitHub 验证的签名。也可用已登录的 GitHub CLI 查询具体版本。以下命令以套件开发版 `v0.2.0-dev.1` 为例。

~~~sh
gh api repos/qiyuanhuakai/dezirosdk/commits/v0.2.0-dev.1 --jq '{sha, verified: .commit.verification.verified, reason: .commit.verification.reason}'
git ls-remote https://github.com/qiyuanhuakai/dezirosdk.git refs/tags/v0.2.0-dev.1 refs/tags/sdk/v0.2.0-dev.1
~~~

确认 `verified` 为 `true`、`reason` 为 `valid`。这两个轻量标签应指向同一份已签名的提交。`sdk/` 是 Go 模块所在的子目录，Go 命令中只写版本号。

## 核对下载文件

从 [Releases](https://github.com/qiyuanhuakai/dezirosdk/releases) 选择 **Assets** 中带有完整文件名的套件。GitHub 自动生成的 `Source code (zip)` 和 `Source code (tar.gz)` 未包括在本项目的构建证明内。

在空目录下载套件和证明。可把以下文件名换成 `Deziro-Native-Kit-0.2.0-dev.1-windows-amd64.zip` 或 `Deziro-Native-Kit-0.2.0-dev.1-linux-amd64.zip`。

~~~sh
gh release download v0.2.0-dev.1 --repo qiyuanhuakai/dezirosdk --pattern 'Deziro-Native-Kit-0.2.0-dev.1.zip'
gh attestation verify Deziro-Native-Kit-0.2.0-dev.1.zip --repo qiyuanhuakai/dezirosdk --signer-workflow qiyuanhuakai/dezirosdk/.github/workflows/attest.yml --source-ref refs/heads/main --deny-self-hosted-runners
~~~

核对预期版本时，给验签命令追加 `--source-digest` 和第一步得到的 40 位提交号。下面是一份 PowerShell 示例。

~~~powershell
$revision = gh api repos/qiyuanhuakai/dezirosdk/commits/v0.2.0-dev.1 --jq .sha
if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[0-9a-f]{40}$') { throw 'Cannot identify release' }
gh attestation verify Deziro-Native-Kit-0.2.0-dev.1.zip --repo qiyuanhuakai/dezirosdk --signer-workflow qiyuanhuakai/dezirosdk/.github/workflows/attest.yml --source-ref refs/heads/main --source-digest $revision --deny-self-hosted-runners
if ($LASTEXITCODE -ne 0) { throw 'Verification failed' }
~~~

也可以下载同一版本的 `Deziro-Native-Kit-0.2.0-dev.1.sigstore.json`，给 `gh attestation verify` 添加 `--bundle Deziro-Native-Kit-0.2.0-dev.1.sigstore.json`。证明本身必须通过验证。若核验失败，请停止使用该文件，检查下载路径、版本和提交号。

`SHA256SUMS.txt` 列出发布附件摘要，清单本身也在签名覆盖范围内。可先用上述验签命令核对清单，再在包含所有附件的目录运行 `sha256sum -c SHA256SUMS.txt`。解压后，另有 `KIT-SHA256SUMS.txt` 记录套件内部各文件。

## 复现构建

[验收工作流](../.github/workflows/check.yml) 覆盖 Ubuntu、Windows 和 macOS。[构建证明工作流](../.github/workflows/attest.yml) 只允许在本仓库主分支手动运行。构建作业核实提交签名并检查清单，独立的签名作业只读取该次构建的归档，使用 GitHub 提供的短期身份。工作流不能写入仓库内容或创建产品更新。

从标签检出源码，在本机运行以下命令。请使用 [README](../README.md) 指定的工具版本。Windows 和 Linux x64 可加 `--smoke --rebuild` 运行对应平台程序，在隔离目录复验模板和源码。

~~~sh
git clone --branch v0.2.0-dev.1 --depth 1 https://github.com/qiyuanhuakai/dezirosdk deziro-kit
cd deziro-kit
node scripts/package.mjs
node scripts/verify-dist.mjs
~~~

参见 [GitHub 构建证明文档](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations) 和 [GitHub CLI 验证参数](https://cli.github.com/manual/gh_attestation_verify)。
