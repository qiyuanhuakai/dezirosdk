// Package clipprofile holds the observed DezirClip artifact naming convention.
// Callers validate canonical versions before constructing a layout. This package
// describes names and selection boundaries, never binary or release approval.
package clipprofile

import (
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	// The v0.3.2 and v0.3.3 desktop readers reject a longer response.
	IndexLimit = 256 << 10
	ID         = "dezirclip"
	FinalTauri = "v0.3.3"
	MyGo       = "mygo"
	Tauri      = "tauri"
	download   = "https://github.com/qiyuanhuakai/dezirclip/releases/download/"
)

// NativeOnly also covers v0.3.4 prereleases and the first v0.4.0 preview.
func NativeOnly(tag string) bool { return semver.Compare(tag, FinalTauri) > 0 }

// DownloadURL binds a validated tag and matrix filename to the host repo.
func DownloadURL(tag, name string) string { return download + tag + "/" + name }

// ImageRoute specifies the actual Type 2 AppImage update field and the
// release URL the control file is required to name. The two desktops never
// share a wildcard. An RC uses an independent preview alias.
func ImageRoute(tag, variant, target string) (route, url string) {
	if !strings.HasSuffix(target, "-appimage") || semver.Compare(tag, FinalTauri) < 0 {
		return "", ""
	}
	name := File(tag, variant, target)
	if name == "" {
		return "", ""
	}
	url = DownloadURL(tag, name)
	if variant == Tauri {
		return "zsync|" + url + ".zsync", url
	}
	arch := "amd64"
	if strings.Contains(target, "-arm64-") {
		arch = "aarch64"
	}
	if semver.Prerelease(tag) != "" {
		return "zsync|" + download + "updater-channels/DezirClip-MyGo-preview-" + arch + ".AppImage.zsync", url
	}
	return "gh-releases-zsync|qiyuanhuakai|dezirclip|latest|DezirClip-MyGo_*_" + arch + ".AppImage.zsync", url
}

// Keep the packaging rules in sync with the v0.4.0 release scripts
// bundle-rpm.mjs and bundle-archlinux.sh. Never guess a prerelease suffix.
var distroPreview = regexp.MustCompile(`^((alpha|beta|rc)\.|rc)(0|[1-9][0-9]*)$`)

// File describes the observed v0.3.x and Native-only artifact families.
// Unknown packaging must be reviewed before it is enabled.
func File(tag, variant, target string) string {
	if !semver.IsValid(tag) || semver.Canonical(tag) != tag {
		return ""
	}
	parts := strings.Split(target, "-")
	if len(parts) != 3 || parts[1] != "amd64" && parts[1] != "arm64" {
		return ""
	}
	if variant == Tauri && NativeOnly(tag) {
		return ""
	}
	version := strings.TrimPrefix(tag, "v")
	win, machine, image := "x64", "x86_64", "amd64"
	if parts[1] == "arm64" {
		win, machine, image = "arm64", "aarch64", "aarch64"
	}
	if variant == "dzc" {
		switch parts[0] + "-" + parts[2] {
		case "windows-portable":
			return "dzc-" + version + "-windows-" + machine + ".zip"
		case "linux-portable":
			return "dzc-" + version + "-linux-" + machine + ".tar.gz"
		}
		return ""
	}
	base, arch := "DezirClip", "dezirclip-bin"
	switch variant {
	case MyGo:
		base += "-MyGo"
		arch = "dezirclip-mygo-bin"
	case Tauri:
	default:
		return ""
	}
	switch parts[0] + "-" + parts[2] {
	case "windows-setup":
		if variant == MyGo {
			return "DezirClip-" + tag + "-windows-" + win + "-MyGo-setup.exe"
		}
		return base + "_" + version + "_" + win + "-setup.exe"
	case "linux-appimage":
		return base + "_" + version + "_" + image + ".AppImage"
	case "linux-deb":
		return base + "_" + version + "_" + parts[1] + ".deb"
	case "linux-rpm":
		if stable, pre, ok := strings.Cut(version, "-"); ok && NativeOnly(tag) {
			if !distroPreview.MatchString(pre) {
				return ""
			}
			return base + "-" + stable + "-0." + pre + "." + machine + ".rpm"
		}
		return base + "-" + version + "-1." + machine + ".rpm"
	case "linux-managed":
		if parts[1] == "amd64" {
			if stable, pre, ok := strings.Cut(version, "-"); ok && NativeOnly(tag) {
				if !distroPreview.MatchString(pre) {
					return ""
				}
				version = stable + strings.Replace(pre, ".", "", 1)
			}
			return arch + "-" + version + "-1-x86_64.pkg.tar.zst"
		}
	case "darwin-dmg":
		if variant == MyGo {
			return base + "_" + version + "_" + machine + ".dmg"
		}
	}
	return ""
}
