package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"slices"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

func clipCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("clip", flag.ContinueOnError)
	f.SetOutput(stderr)
	var q clip.Request
	f.StringVar(&q.Tag, "tag", "", "expected DezirClip tag, starting at v0.3.0")
	f.StringVar(&q.Variant, "variant", "", "installed desktop (mygo or tauri)")
	f.StringVar(&q.Current, "current", "", "installed version")
	f.StringVar(&q.Target, "target", "", "installed host target (for example windows-amd64-setup)")
	f.BoolVar(&q.Preview, "preview", false, "allow prereleases when requesting advice")
	src := f.String("channel", "", "optional local channel JSON, never executed")
	native := f.String("native-channel", "", "v0.3.3 Native index to compare with --channel")
	bridge := f.String("bridge", "", "v0.3.3 frozen plan and metadata directory")
	cutover := f.String("cutover", "", "local stable and Native indexes to audit together")
	stage := f.String("stage-native", "", "prepare only Native index files in a new local directory")
	previous := f.String("previous-preview", "", "prior active Native preview capture with channels, github.json and files")
	notes := f.String("notes", "", "optional UTF-8 release notes for a new Native index")
	capture := f.String("capture-github", "", "read public GitHub metadata and active channels with gh into a new local directory")
	file := f.String("file", "", "one local v0.3.3 MyGo package for the specified target")
	inventory := f.String("github-snapshot", "", "complete reduced GitHub release inventory")
	f.StringVar(&q.Artifacts, "artifacts", "", "directory containing the local desktop files")
	f.StringVar(&q.PublicKey, "public-key", "", "independently trusted Base64 Minisign packet")
	dst := f.String("report", "", "save report JSON")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || q.Tag == "" {
		return 3, errors.New("supply --tag TAG")
	}
	provided := make(map[string]bool)
	f.Visit(func(opt *flag.Flag) { provided[opt.Name] = true })
	only := func(options ...string) bool {
		for name := range provided {
			if name != "tag" && name != "report" && !slices.Contains(options, name) {
				return false
			}
		}
		return true
	}
	if provided["capture-github"] {
		if *capture == "" || !only("capture-github") {
			return 3, errors.New("use --capture-github NEW_DIR with --tag TAG and optionally --report FILE")
		}
		if err := protectReport(*dst, *capture); err != nil {
			return 3, err
		}
		r, err := release.Capture(ctx, q.Tag, *capture)
		if err != nil {
			return 3, err
		}
		return exitStatus(r.Status), report(out, *dst, r)
	}
	if provided["cutover"] || provided["stage-native"] || provided["notes"] || provided["previous-preview"] {
		if *cutover == "" || provided["artifacts"] && q.Artifacts == "" || provided["github-snapshot"] && *inventory == "" || !only("cutover", "artifacts", "github-snapshot", "stage-native", "notes", "previous-preview") {
			return 3, errors.New("use --cutover DIR with --tag TAG and optionally --github-snapshot FILE, --artifacts DIR, --stage-native NEW_DIR and --report FILE")
		}
		if provided["notes"] && (*notes == "" || *stage == "" || q.Tag == clip.FinalTauri) {
			return 3, errors.New("--notes FILE applies only to a new Native-only index")
		}
		if provided["previous-preview"] && (*previous == "" || *stage == "" || q.Tag == clip.FinalTauri) {
			return 3, errors.New("--previous-preview DIR requires --stage-native and a new Native-only release")
		}
		if provided["stage-native"] {
			if *stage == "" || q.Artifacts == "" || q.Tag != clip.FinalTauri && *inventory == "" {
				return 3, errors.New("--stage-native NEW_DIR requires --artifacts DIR and, after v0.3.3, --github-snapshot FILE")
			}
			if err := outside(*stage, *cutover, *inventory, q.Artifacts, *notes, *previous); err != nil {
				return 3, err
			}
			for _, path := range []string{*cutover, *inventory, q.Artifacts, *notes, *previous} {
				if err := outside(path, *stage); err != nil {
					return 3, err
				}
			}
		}
		if err := protectReport(*dst, *cutover, *inventory, q.Artifacts, *stage, *notes, *previous); err != nil {
			return 3, err
		}
		r, err := release.Cutover(ctx, release.CutoverRequest{Tag: q.Tag, Channels: *cutover, Inventory: *inventory, Artifacts: q.Artifacts, Output: *stage, Notes: *notes, Previous: *previous})
		if err != nil {
			return 3, err
		}
		return exitStatus(r.Status), report(out, *dst, r)
	}
	if provided["file"] {
		if !only("file", "target") || *file == "" || q.Tag != clip.FinalTauri || q.Target == "" {
			return 3, errors.New("use --file FILE only with --tag v0.3.3, --target TARGET and optionally --report FILE")
		}
		if err := protectReport(*dst, *file); err != nil {
			return 3, err
		}
		r, err := clip.CheckDownload(ctx, q.Target, *file)
		if err != nil {
			return 3, err
		}
		return exitStatus(r.Status), report(out, *dst, r)
	}
	if provided["bridge"] {
		if *bridge == "" || q.Tag != clip.FinalTauri || !only("bridge", "artifacts") || provided["artifacts"] && q.Artifacts == "" {
			return 3, errors.New("use --bridge DIR only with --tag v0.3.3 and optionally --artifacts DIR and --report FILE")
		}
		if err := protectReport(*dst, *bridge, q.Artifacts); err != nil {
			return 3, err
		}
		r, err := release.Bridge(ctx, *bridge, q.Artifacts)
		if err != nil {
			return 3, err
		}
		return exitStatus(r.Status), report(out, *dst, r)
	}
	if *native != "" && (*src == "" || q.Tag != clip.FinalTauri) {
		return 3, errors.New("--native-channel requires --channel and --tag v0.3.3")
	}
	if (q.Variant != "" || q.Current != "" || q.Target != "" || q.Preview) && (q.Variant == "" || q.Current == "" || q.Target == "") {
		return 3, errors.New("advice requires --variant, --current and --target together")
	}
	if (q.Artifacts == "") != (q.PublicKey == "") || q.Artifacts != "" && *src == "" {
		return 3, errors.New("file review requires --channel, --artifacts and --public-key together")
	}
	if err := protectReport(*dst, *src, *native, q.Artifacts, *inventory); err != nil {
		return 3, err
	}
	if *inventory != "" {
		b, err := fsx.Read(*inventory, verify.Limit)
		if err != nil {
			return 3, err
		}
		q.GitHubSnapshot = b
	}
	if *src != "" {
		b, err := fsx.Read(*src, verify.Limit)
		if err != nil {
			return 3, err
		}
		q.Channel = b
	}
	if *native != "" {
		b, err := fsx.Read(*native, verify.Limit)
		if err != nil {
			return 3, err
		}
		q.NativeChannel = b
	}
	r, err := clip.Check(ctx, q)
	if err != nil {
		return 3, err
	}
	return exitStatus(r.Status), report(out, *dst, r)
}
