package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"

	"example.org/deziro-starter/internal/app"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	update "github.com/qiyuanhuakai/dezirosdk/sdk"
)

var _ mygo.UpdateSource = update.NativeSource{}

// Kit-only tools may register a shortcut to a page in their own init function.
var initialPage = "workspace"

func diagnostics(cfg app.Config) map[string]any {
	info := map[string]any{"schema": 1, "product": cfg.ID, "version": cfg.Version, "preset": cfg.Preset, "kind": cfg.Kind, "os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version()}
	info["updateProtocol"] = cfg.UpdateProtocol
	info["keyConfigured"] = cfg.PublicKey != ""
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, v := range build.Settings {
			if v.Key == "vcs.revision" || v.Key == "vcs.modified" {
				info[v.Key] = v.Value
			}
		}
	}
	return info
}

func main() {
	version := flag.Bool("version", false, "print name and version")
	diag := flag.Bool("diagnostics", false, "print local, redacted diagnostics JSON")
	shot := flag.String("snapshot", "", "render a PNG without opening a window or using personal settings")
	dark := flag.Bool("dark", false, "start in dark mode")
	updates := flag.Bool("updates", false, "start on the updates page")
	about := flag.Bool("about", false, "start on the about page")
	var tools bool
	if len(factories) != 0 {
		flag.BoolVar(&tools, "tools", false, "start on the tools page")
	}
	lang := flag.String("lang", "", "snapshot language (zh-CN or en)")
	width := flag.Int("width", windowWidth, "snapshot width")
	height := flag.Int("height", windowHeight, "snapshot height")
	configDir := flag.String("config-dir", "", "explicit portable settings directory")
	flag.Parse()
	if *version {
		fmt.Println(product.Name, product.Version)
		return
	}
	if *diag {
		if err := json.NewEncoder(os.Stdout).Encode(diagnostics(product)); err != nil {
			log.Fatal(err)
		}
		return
	}
	page := initialPage
	if *updates {
		page = "updates"
	}
	if *about {
		page = "about"
	}
	if tools {
		page = "tools"
	}
	m := app.Model{Config: product}
	if *shot != "" {
		if *width < minWidth || *height < minHeight || *width > 4096 || *height > 4096 {
			log.Fatal("unsupported snapshot dimensions")
		}
		ctrl := m.Start()
		defer ctrl.Close()
		ctx := context.Background()
		if *lang != "" {
			if *lang != "en" && *lang != "zh-CN" {
				log.Fatal("unsupported language")
			}
			if err := ctrl.Dispatch(ctx, app.Action(*lang)); err != nil {
				log.Fatal(err)
			}
		}
		h := newDesktop(ctx, m)
		h.ctrl = ctrl
		im := ui.Render(desktopView(ctx, product, ctrl, *dark, page, h), *width, *height, 1)
		f, err := os.Create(*shot)
		if err != nil {
			log.Fatal(err)
		}
		err = png.Encode(f, im)
		ce := f.Close()
		if err != nil {
			log.Fatal(err)
		}
		if ce != nil {
			log.Fatal(ce)
		}
		return
	}
	if *configDir != "" {
		m.SettingsPath = filepath.Join(*configDir, "settings.json")
		m.Cache = filepath.Join(*configDir, "updates")
	} else if dir, err := os.UserConfigDir(); err == nil {
		m.SettingsPath = filepath.Join(dir, dataFolder(product), "settings.json")
	}
	if err := runDesktop(m, *dark, page); err != nil {
		log.Fatal(err)
	}
}
