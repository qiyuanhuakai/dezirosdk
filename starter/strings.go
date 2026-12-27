package main

import (
	"fmt"
	"time"

	"example.org/deziro-starter/internal/app"
	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Keep machine codes out of localized sentences. A missing translation falls
// back to the Chinese message and then to the short stable key.
type locale string

func (l locale) pick(zh, en string) string {
	if l == "en" {
		return en
	}
	return zh
}

var messages = map[string][2]string{
	"lab": {"离线演练", "Demo"}, "overlay": {"时钟", "Clock"}, "workbench": {"文档", "Files"}, "hybrid": {"后端", "Host"}, "resident": {"托盘", "Tray"},
	"workspace": {"工作区", "Workspace"}, "updates": {"软件更新", "Updates"}, "about": {"关于", "About"},
	"navigation": {"主要页面", "Main sections"}, "dark": {"深色外观", "Dark mode"}, "light": {"浅色外观", "Light mode"},
	"system": {"跟随系统", "System"}, "site": {"访问官网", "Website"},
	"counter": {"文本计数", "Text counter"}, "clear": {"清空", "Clear"},
	"field": {"输入文字", "Enter text"}, "placeholder": {"在这里输入或粘贴文字…", "Type or paste text here…"},
	"runes": {"Unicode 码点", "Unicode code points"}, "bytes": {"UTF-8 字节", "UTF-8 bytes"}, "lines": {"行数", "Lines"},
	"private": {"文字只保留在当前窗口，关闭后清空。", "Text stays in this window and clears when you close it."},
	"channel": {"更新通道", "Release channel"}, "stable": {"稳定版", "Stable"}, "preview": {"预览版", "Preview"},
	"stableHint":  {"只接收正式版。切换通道不会降级。", "Stable releases only. Switching channels never downgrades."},
	"previewHint": {"包含测试版本和较新的正式版。", "Includes prereleases and newer stable versions."},
	"check":       {"检查更新", "Check for updates"}, "download": {"下载并校验", "Download and verify"}, "cancel": {"取消", "Cancel"},
	"recheck": {"重新检查", "Check again"}, "notes": {"发布说明", "Release notes"}, "reveal": {"显示文件", "Show file"},
	"development": {"本地开发模式", "Development mode"},
	"noKey":       {"未配置更新公钥，检查更新已关闭。", "Checks are disabled until an update public key is configured."},
	"ready":       {"仅在你点击检查时联网。", "Checks run only when you request them."},
	"checking":    {"正在检查版本…", "Checking for updates…"}, "downloading": {"正在下载并校验…", "Downloading and verifying…"},
	"available": {"发现新版本 ", "New version available  "},
	"staged":    {"文件已校验，关闭窗口或切换通道后清理。", "Verified. Closing the window or switching channels removes the file."},
	"manual":    {"手动检查", "Manual checks"}, "offline": {"检查未启用", "Checks disabled"},
	"startup":        {"启动时", "On launch"},
	"manualOnly":     {"手动", "Manual"},
	"checkAtStart":   {"检查", "Check"},
	"stageAtStart":   {"检查并下载", "Check & download"},
	"skipVersion":    {"跳过此版本", "Skip version"},
	"remindLater":    {"24 小时后提醒", "Remind in 24 h"},
	"restoreVersion": {"恢复提醒", "Restore alerts"},
	"saveFailed":     {"偏好未保存，原设置保持不变。", "Could not save. Previous settings kept."},
	"foreign":        {"设置属于另一个应用，本次使用默认值。", "Another app owns these settings. Using defaults."},
	"changed":        {"设置已在其他窗口更改，请重新打开应用。", "Settings changed elsewhere. Reopen the app."},
	"version":        {"应用版本", "App version"}, "platform": {"运行平台", "Platform"}, "package": {"安装类型", "Package type"},
	"appearance": {"外观", "Appearance"}, "preset": {"工程预设", "Project preset"},
	"portable": {"便携版", "Portable"}, "recovered": {"设置文件损坏，已备份并恢复默认值。", "Damaged settings were backed up. Defaults restored."},
	"readonly":           {"本次更改只在当前窗口生效。", "Settings are read-only for this session."},
	"newer":              {"设置来自更高版本，本次更改不会写入。", "Settings belong to a newer version. Changes will not be saved."},
	"CURRENT":            {"已是当前通道的最新版本。", "You are up to date on this channel."},
	"WAIT_FOR_STABLE":    {"请等待下一份适用的正式版。", "Waiting for the next compatible stable release."},
	"NO_TARGET":          {"此平台暂无适用版本。", "No release is available for this platform."},
	"EXPIRED":            {"清单已过期，已停止更新。", "Catalog expired. Updates are paused."},
	"RATE_LIMITED":       {"请求过于频繁，请稍后重试。", "Too many requests. Try again later."},
	"SOURCE_UNAVAILABLE": {"无法读取更新目录，请稍后重试。", "Cannot reach the update catalog. Try again later."},
	"MIRROR_UNAVAILABLE": {"镜像没有匹配的完整包。", "The mirror cannot provide this exact package."},
	"STORAGE_ERROR":      {"无法写入缓存，请检查可用空间和权限。", "Cannot write to the cache. Check disk space and permissions."},
	"MANAGED_INSTALL":    {"请使用系统包管理器更新。", "Use the system package manager to update."},
	"CACHE_BUSY":         {"另一项下载仍在使用缓存，请稍后重试。", "Another download is using this cache. Try again later."},
	"CACHE_FULL":         {"下载缓存已达上限，请等旧文件过期后重试。", "Download cache full. Retry after old files expire."},
	"SESSION_STALE":      {"暂存文件已更改，请重新检查更新。", "The staged file changed. Check again."},
	"BAD_SIGNATURE":      {"签名无效，已停止更新。", "Invalid signature. Updates are paused."},
	"SIZE_MISMATCH":      {"文件大小不符，下载已丢弃。", "The size did not match. Download discarded."},
	"DIGEST_MISMATCH":    {"文件摘要不符，下载已丢弃。", "The digest did not match. Download discarded."},
	"CATALOG_CONFLICT":   {"目录与已批准的快照不符。", "The catalog does not match the approved snapshot."},
	"CATALOG_ROLLBACK":   {"收到了较旧的更新目录，已停止更新。", "An older catalog was rejected. Updates are paused."},
	"CLOCK_UNCERTAIN":    {"系统时间异常，请校对后再试。", "Check the system clock and try again."},
	"VERSION_CONFLICT":   {"同一版本的文件已改变，已停止更新。", "Files changed for a known version. Updates are paused."},
	"TARGET_MISMATCH":    {"更新文件与本机平台或产品不匹配。", "The update does not match this product or platform."},
	"PROOF_MISSING":      {"缺少必要的发布证明，已停止更新。", "Required release evidence is missing."},
	"INVALID_SCHEMA":     {"更新目录格式无效，已停止更新。", "Invalid catalog format. Updates are paused."},
	"CANCELLED":          {"操作已取消。", "Cancelled."},
	"CONFIG_ERROR":       {"请检查产品设置和更新公钥。", "Check the product settings and the update public key."},
	"failed":             {"验证失败，未安装任何文件。", "Verification failed. Nothing was installed."},
}

func (l locale) text(key string) string {
	t, ok := messages[key]
	if !ok {
		return key
	}
	if l == "en" && t[1] != "" {
		return t[1]
	}
	return t[0]
}
func (l locale) status(st app.State) string {
	if st.Code != verify.OK {
		if _, ok := messages[string(st.Code)]; ok {
			return l.text(string(st.Code))
		}
		return l.text("failed")
	}
	switch st.Phase {
	case "ready":
		switch st.Updates.StartupMode() {
		case app.CheckAtStart:
			return l.pick("每次启动检查一次，下载前由你确认。", "Checks once on launch. You choose when to download.")
		case app.StageAtStart:
			return l.pick("启动时下载可用的完整包。退出时清理，不自动安装。", "Downloads on launch. Files clear on exit. No auto-install.")
		}
		return l.text("ready")
	case "deferred":
		if st.Updates.Mode == "" {
			return l.text("ready")
		}
		if st.Deferred.Version == "" {
			return l.pick("现在可以重新检查。", "You can check again now.")
		}
		if st.Deferred.Until == 0 {
			return l.pick("已跳过 ", "Skipped ") + st.Deferred.Version + l.pick("，仍可手动检查。", ". Manual checks still show it.")
		}
		when := time.Unix(st.Deferred.Until, 0).Local().Format("01-02 15:04")
		return l.pick("下次在 "+when+" 之后启动时提醒。", "Remind on the next launch after "+when+".")
	case "development":
		return l.text("noKey")
	case "available":
		return l.text("available") + st.Candidate
	case "staged":
		if st.CanDefer {
			return l.pick("已校验。延后、跳过、退出或切换通道会清理文件。", "Verified. Deferring, skipping, quitting or switching clears the file.")
		}
		return l.text("staged")
	case "downloading":
		if st.Transfer.Total > 0 && st.Transfer.Written == st.Transfer.Total {
			return l.pick("下载完成，正在校验文件…", "Download complete. Verifying the file…")
		}
		return l.text("downloading")
	default:
		return l.text(st.Phase)
	}
}

func (l locale) checkMode(st app.State) string {
	switch st.Updates.StartupMode() {
	case app.CheckAtStart:
		return l.pick("启动时检查更新", "Checks on launch")
	case app.StageAtStart:
		return l.pick("启动时检查并下载", "Checks and downloads on launch")
	default:
		return l.text("manual")
	}
}

func fileSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
func progressText(p update.TransferProgress) string {
	if p.Total <= 0 {
		return ""
	}
	return fmt.Sprintf("%d%%    %s / %s", p.Written*100/p.Total, fileSize(p.Written), fileSize(p.Total))
}
