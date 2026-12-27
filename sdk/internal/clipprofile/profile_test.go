package clipprofile

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestNativePreviewPackageNames(t *testing.T) {
	for _, tc := range []struct{ pre, arch string }{
		{"rc.2", "rc2"}, {"rc10", "rc10"}, {"beta.3", "beta3"}, {"alpha.0", "alpha0"},
	} {
		tag := "v0.4.0-" + tc.pre
		for target, want := range map[string]string{
			"linux-amd64-rpm":     "DezirClip-MyGo-0.4.0-0." + tc.pre + ".x86_64.rpm",
			"linux-arm64-rpm":     "DezirClip-MyGo-0.4.0-0." + tc.pre + ".aarch64.rpm",
			"linux-amd64-managed": "dezirclip-mygo-bin-0.4.0" + tc.arch + "-1-x86_64.pkg.tar.zst",
			"linux-arm64-deb":     "DezirClip-MyGo_0.4.0-" + tc.pre + "_arm64.deb",
		} {
			if got := File(tag, MyGo, target); got != want || File(tag, Tauri, target) != "" {
				t.Fatal(tag, target, got)
			}
		}
	}
	for _, suffix := range []string{"rc.01", "alpha", "nightly.8", "rc1.2", "preview.2"} {
		for _, target := range []string{"linux-amd64-managed", "linux-arm64-rpm"} {
			if got := File("v0.4.0-"+suffix, MyGo, target); got != "" {
				t.Fatal(got)
			}
		}
	}
}

func TestFrozenLayout(t *testing.T) {
	var plan struct {
		Products []struct {
			ID, Tag string
			Targets []struct{ Variant, Target, Name string }
		}
	}
	b, err := os.ReadFile("../../testdata/hosts/set.json")
	if err != nil || json.Unmarshal(b, &plan) != nil {
		t.Fatal(err)
	}
	count := 0
	for _, p := range plan.Products {
		if p.ID != ID {
			continue
		}
		for _, target := range p.Targets {
			if got := File(p.Tag, target.Variant, target.Target); got != target.Name {
				t.Fatal(target, got)
			}
			next := File("v0.4.0", target.Variant, target.Target)
			if target.Variant == Tauri {
				if next != "" {
					t.Fatal("legacy desktop in v0.4.0")
				}
			} else if next != strings.Replace(target.Name, "0.3.0", "0.4.0", 1) {
				t.Fatal(target, next)
			}
			count++
		}
	}
	if count != 24 {
		t.Fatal(count)
	}
	for _, c := range [][2]string{{MyGo, "win"}, {MyGo, "linux-386-rpm"}, {Tauri, "darwin-arm64-dmg"}, {"dzc", "darwin-arm64-portable"}, {MyGo, "linux-arm64-managed"}, {"other", "linux-amd64-deb"}} {
		if File(FinalTauri, c[0], c[1]) != "" {
			t.Fatal(c)
		}
	}
}

func TestImageUpdateRoute(t *testing.T) {
	const root = "https://github.com/qiyuanhuakai/dezirclip/releases/download/"
	for _, c := range []struct{ tag, variant, target, route string }{
		{FinalTauri, Tauri, "linux-arm64-appimage", "zsync|" + root + "v0.3.3/DezirClip_0.3.3_aarch64.AppImage.zsync"},
		{FinalTauri, MyGo, "linux-arm64-appimage", "gh-releases-zsync|qiyuanhuakai|dezirclip|latest|DezirClip-MyGo_*_aarch64.AppImage.zsync"},
		{"v0.4.0", MyGo, "linux-amd64-appimage", "gh-releases-zsync|qiyuanhuakai|dezirclip|latest|DezirClip-MyGo_*_amd64.AppImage.zsync"},
		{"v0.4.0-rc.1", MyGo, "linux-arm64-appimage", "zsync|" + root + "updater-channels/DezirClip-MyGo-preview-aarch64.AppImage.zsync"},
		{"v0.4.0", Tauri, "linux-arm64-appimage", ""},
		{"v0.3.2", MyGo, "linux-amd64-appimage", ""},
		{"v0.4.0", MyGo, "linux-amd64-deb", ""},
		{"v0.4.0", MyGo, "windows-amd64-appimage", ""},
	} {
		route, url := ImageRoute(c.tag, c.variant, c.target)
		if route != c.route || c.route != "" && url != root+c.tag+"/"+File(c.tag, c.variant, c.target) || c.route == "" && url != "" {
			t.Fatal(c, route, url)
		}
	}
}
