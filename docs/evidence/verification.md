# Deziro Native Kit 验收记录

本次开发验收通过。生产发布仍需独立证明。

运行环境为 win32/x64 · go version go1.27.5 windows/amd64 · v22.24.0。

使用公开的 DezirClip v0.3.3 Windows x64 MyGo 附件实测 HTTPS 续传。其余客户端下载场景使用模拟响应。
GitHub CLI 读取了真实公开清单与当前通道，后续验签和索引重建在本地完成。
DezirClip RC1、RC2、RC3 各核验 14 份桌面附件，重建预览通道并逐字节比对。
交叉编译和归档检查没有在其他系统上运行程序。安装、自动重启及产品数据恢复仍需宿主验收。

| 验收项 | 结果 | 耗时 |
| --- | --- | ---: |
| Local documentation links and previews | pass | 0.4 s |
| Reproduce 0.1.0 R01–R09 | pass | 8.2 s |
| Build dz and dzfeed | pass | 5.3 s |
| Check dependencies and prime offline module tests | pass | 1.4 s |
| sdk tests, vet and module checks | pass | 166.3 s |
| starter tests, vet and module checks | pass | 82.2 s |
| Sigstore tests, vet and module checks | pass | 16.1 s |
| Windows native hidden window, resize, settings and shutdown | pass | 4.8 s |
| Offline v2 demo, restart, rollback and same-size corruption | pass | 0.7 s |
| Service startup, concurrent ownership, interruption and verified rollback | pass | 2.9 s |
| Local repository rehearsal, conditional commits, v1 bridge and replay | pass | 0.8 s |
| Registry and six frozen release samples | pass | 0.5 s |
| Website patch and manual-download replay | pass | 4.7 s |
| MyGo, manifest proof and Linux package evidence | pass | 12.1 s |
| DezirClip v0.3.2 and simulated Tauri retirement | pass | 1.4 s |
| DezirClip v0.3.3 final Tauri and Native stable indexes | pass | 4.5 s |
| DezirClip cutover from the last Tauri release to Native only | pass | 3.3 s |
| Published DezirClip Native previews | pass | 7.2 s |
| Public DezirClip release inventory and active channels | pass | 27.0 s |
| DezirClip migration file check in the desktop guide | pass | 3.1 s |
| Public HTTPS range readback with DezirClip v0.3.3 | pass | 8.8 s |
| DezirClip Go and Rust source replay at v0.3.2 and v0.3.3 | pass | 20.2 s |
| DezirClip and Broso host evidence | pass | 2.2 s |
| Menu v0.2.0 Sigstore identity and release set | pass | 3.6 s |
| Signing, renewal, fresh directory, site and release gate | pass | 1.5 s |
| Generated desktop app, offline selection and compatibility entry point | pass | 24.4 s |
| Standalone GitHub owner and isolation from Deziro | pass | 48.2 s |
| Generate and test minimal | pass | 17.2 s |
| Generate and test desktop | pass | 37.1 s |
| Generate and test resident | pass | 45.2 s |
| Generate and test overlay | pass | 28.9 s |
| Generate and test workbench | pass | 23.3 s |
| Generate and test hybrid | pass | 24.3 s |
| Generate and test combined | pass | 60.9 s |
| Package a tagged project for six targets and replay a simulated release | pass | 137.3 s |
| Canvas v0.1.0 frozen archive regression | pass | 6.8 s |
| Canvas isolated source rebuild against six public programs | pass | 101.4 s |
| Cross-compile windows/amd64 | pass | 13.3 s |
| Cross-compile windows/arm64 | pass | 17.8 s |
| Cross-compile linux/amd64 | pass | 13.9 s |
| Cross-compile linux/arm64 | pass | 11.6 s |
| Cross-compile darwin/amd64 | pass | 12.7 s |
| Cross-compile darwin/arm64 | pass | 12.4 s |

尚待验证的项目包括生产信任根、宿主交接、真机升级回滚和外部镜像。
