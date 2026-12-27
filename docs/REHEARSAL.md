# 本地目录晋级演练

`dz rehearse` 把已经签过名的单产品离线快照转换成可供本机回放的静态目录。用户指定当前期望的目录指纹，只有该指纹仍匹配、证据完整且未过期时才切换本地指针。整个流程不联网，不签发新元数据，不执行产品代码，不触碰线上站点。

## 五次操作验证完整流程

在 Windows 整合包的 `deziro-kit` 目录中打开 PowerShell。源码用户可将 `.\bin\dz.exe` 改为 `.\build\dz.exe`。第一条命令要求新的目录，重复演练时请使用一对新的路径。

~~~powershell
$dz = '.\bin\dz.exe'
$demoDir = 'build\trial-input'
$store = 'build\trial-store'
& $dz demo --out $demoDir
$common = @('--root', "$demoDir\root.json", '--policy', "$demoDir\policy.json",
            '--store', $store, '--artifacts', "$demoDir\samples", '--text-demo')

$first = & $dz rehearse @common --bundle "$demoDir\first" --expect empty | ConvertFrom-Json
$first | Select-Object code, revision, assetsMatched, changed
& $dz rehearse @common --bundle "$demoDir\second" --expect empty

$second = & $dz rehearse @common --bundle "$demoDir\second" --expect $first.revision | ConvertFrom-Json
$second | Select-Object code, revision, assetsMatched, changed
& $dz rehearse @common --bundle "$demoDir\second" --expect $second.revision
& $dz rehearse @common --bundle "$demoDir\first" --expect $second.revision

Get-Content -Encoding utf8 "$store\head.json"
Get-ChildItem -Recurse (Join-Path $store $second.relativeSite)
~~~

| 操作 | 退出码 | 结果 | 指针变化 |
| --- | ---: | --- | --- |
| 第一次提交 | 0 | `OK`，1 个样本 | 空 → A |
| 另一任务仍假定没有旧状态 | 1 | `CATALOG_CONFLICT` | 保持 A |
| 明确基于 A 提交下一版 | 0 | `OK`，2 个样本 | A → B |
| 重复同一版 | 0 | `CURRENT` | 保持 B |
| 重放第一版 | 1 | `CATALOG_ROLLBACK` | 保持 B |

`--text-demo` 专用于 `deziro-offline-demo` 及其 README 样本，不能用来放宽真实产品的归档检查。每轮演练都生成新的短期测试密钥和有效期，指纹与[本次实测](evidence/rehearsal.json)不同是正常现象。

## 使用真实的离线便携包

适配范围是由用户持有的原生便携应用。准备独立取得的初始根和产品策略、[已签名的 v2 离线目录](PROTOCOL.md) 及每个已签版本的 [构建和发布证据](BUILD.md)。`--artifacts` 下每个版本使用一个完整标签名的子目录，例如 `v0.1.0/matrix.json`、`v0.1.0/github.json` 和相同目录下的真实归档。多版本目录中包括的历史包也要核对。

~~~powershell
.\bin\dz.exe rehearse --root ..\anchors\root.json --policy ..\anchors\policy.json `
  --bundle ..\metadata\candidate --artifacts ..\artifacts `
  --store ..\private-rehearsal --expect empty
~~~

程序从 TUF 目标元数据读取组件、变体、归属、版本、架构、源码提交和入口。每个版本重新调用归档检查器，核对程序、Git 版本、提交和工作区状态，再比对受信摘要与公开附件。没有独立来源证明或平台签名时不能将这项本地结果用于生产。

## 持久状态与恢复

- 一个 `--store` 对应一个产品，使用单独的私有目录。`head.json` 仅记录当前产品和目录指纹。`revisions/<指纹>/receipt.json` 记录检查点和对象摘要。`.dz-state` 保存完整可信历史，不能作为静态资产分发。
- `revisions/<指纹>/site` 只含 `updates/v2/<id>/` 的受信对象及 `updates/v1/<id>.json`。v1 文件和 v2 哈希命名目录使用同一份已验签字节。重建时包含已核验的全部根轮换，以便旧客户端从内置根起步。
- 协作写入者使用本地独占锁。切换前后检查基线，候选内容写入新目录再逐项复读。额外文件、缺失对象、历史丢失、被改写的回执和旧指针均会阻止切换。重试同一提交会再次核对未引用的目录。
- 通过验证的根轮换会立即持久化。后续检查失败时，旧指针可以保持原值，但被撤销的密钥不能重新使用。旧目录能否继续服务仍由客户端按历史与有效期判断。
- 一旦发生写入中断，先确认写入进程是否仍在运行，核对最后的 `head.json` 和可信状态。不要清空历史来绕过冲突。允许在同一存储和原有基线上重试已经完成验证的候选。
- 本地文件锁与条件替换只协调本机按协议操作的写入者。能改写整个存储的人仍能替换或回退本地证据。受保护的跨机器账本、多产品原子部署、生产密钥运营、站点授权和平台安装都不在这个命令内。

回归测试覆盖 [并发、损坏和重试](../sdk/internal/rehearsal/run_test.go)、[离线根轮换到网站读取](../sdk/verify/trust/repository_test.go) 以及 [带标签的测试程序](../sdk/verify/trust/rehearsal_test.go)。
