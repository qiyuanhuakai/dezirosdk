// dz is the common, scriptable entry point for the Deziro Native Kit.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/demo"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/lifecycle"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/site"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const usage = `dz verify --workspace DIR [--profile dev|ci|release] [--previous SITE] [--out SITE] [--report FILE]
dz verify --workspace DIR --profile release [--candidate BUNDLES [--promote EXPECTED_GIT_SHA]] [--report FILE]
dz verify --catalog FILE --id PRODUCT --public-key BASE64 [--target TARGET --current VERSION [--preview]]
dz new ID --name NAME [--owner GITHUB_OWNER] [--dest DIR] [--preset desktop] [--dry-run]
dz pack --project DIR [--target TARGET] [--profile dev|candidate] (--out NEW_DIR | --dry-run)
dz audit --matrix FILE --artifacts DIR --github-snapshot FILE [--report FILE]
dz trial --id PRODUCT --tag TAG --current VERSION [--preview] [--pipe-check] [--resume-check] --artifacts DIR --out NEW_DIR
dz snapshot (--bundle DIR | --site) --root FILE --policy FILE --state DIR [--current VERSION --target TARGET]
dz rehearse --bundle DIR --root FILE --policy FILE --artifacts DIR --store DIR --expect empty|SHA256 [--text-demo] [--report FILE]
dz native --plan FILE [--artifacts DIR] [--report FILE]
dz hosts --plan FILE [--artifacts DIR] [--report FILE]
dz clip --tag TAG [--variant mygo|tauri --current VERSION --target TARGET [--preview]]
        [--github-snapshot FILE] [--channel FILE [--native-channel FILE] [--artifacts DIR --public-key BASE64]] [--report FILE]
dz clip --tag v0.3.3 --bridge sdk/testdata/clip-v0.3.3 [--artifacts DIR] [--report FILE]
dz clip --tag v0.3.3 --target TARGET --file MYGO_PACKAGE [--report FILE]
dz clip --tag TAG --cutover DIR [--github-snapshot FILE] [--artifacts DIR] [--report FILE]
dz clip --tag TAG --capture-github NEW_DIR [--report FILE]
dz clip --tag TAG --cutover BASE --stage-native NEW_DIR --artifacts DIR [--github-snapshot FILE] [--previous-preview DIR] [--notes FILE] [--report FILE]
dz demo --out NEW_DIR
dz lifecycle --out NEW_DIR
dz version`

func main() {
	if len(os.Args) == 2 && os.Args[1] == "__lifecycle-service" {
		os.Exit(lifecycle.Service())
	}
	if len(os.Args) == 2 && os.Args[1] == "__trial-read-pipe" {
		os.Exit(readTrialPipe())
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	status := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	os.Exit(status)
}

func run(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 3
	}
	var err error
	var code int
	switch args[0] {
	case "version", "--version":
		fmt.Fprintln(out, "dz", verify.Build)
		return 0
	case "help", "--help", "-h":
		fmt.Fprintln(out, usage)
		return 0
	case "verify":
		code, err = verifyCmd(ctx, args[1:], out, stderr)
	case "new":
		code, err = newCmd(ctx, args[1:], out, stderr)
	case "pack":
		code, err = packCmd(ctx, args[1:], out, stderr)
	case "audit":
		code, err = auditCmd(ctx, args[1:], out, stderr)
	case "trial":
		code, err = trialCmd(ctx, args[1:], out, stderr)
	case "snapshot":
		code, err = snapshotCmd(ctx, args[1:], out, stderr)
	case "rehearse":
		code, err = rehearseCmd(ctx, args[1:], out, stderr)
	case "native", "hosts":
		code, err = evidenceCmd(ctx, args[0], args[1:], out, stderr)
	case "clip":
		code, err = clipCmd(ctx, args[1:], out, stderr)
	case "demo":
		code, err = demoCmd(ctx, args[1:], out, stderr)
	case "lifecycle":
		code, err = lifecycleCmd(ctx, args[1:], out, stderr)
	default:
		fmt.Fprintln(stderr, usage)
		return 3
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "dz:", err)
		return 3
	}
	return code
}

func lifecycleCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("lifecycle", flag.ContinueOnError)
	f.SetOutput(stderr)
	dir := f.String("out", "", "new folder for the isolated service and synthetic restart records")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || *dir == "" {
		return 3, errors.New("supply --out with a new directory")
	}
	r, err := lifecycle.Run(ctx, *dir)
	if err != nil {
		return 3, err
	}
	return 0, report(out, "", r)
}

func demoCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("demo", flag.ContinueOnError)
	f.SetOutput(stderr)
	dir := f.String("out", "", "fresh directory for the offline demo (test metadata and text only)")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || *dir == "" {
		return 3, errors.New("supply --out NEW_DIR")
	}
	r, err := demo.Run(ctx, *dir)
	if err != nil {
		return 3, err
	}
	return 0, report(out, "", r)
}
func exitStatus(s verify.Status) int {
	switch s {
	case verify.Allow, verify.NoChange:
		return 0
	case verify.Deny:
		return 1
	case verify.Pending:
		return 2
	}
	return 3
}
func report(out io.Writer, path string, v any) error {
	b, err := marshalReport(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if path != "" {
		if err = fsx.Write(path, b, 0600); err != nil {
			return err
		}
	}
	_, err = out.Write(b)
	return err
}
func verifyCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("verify", flag.ContinueOnError)
	f.SetOutput(stderr)
	workspace := f.String("workspace", "", "site or kit root")
	profile := f.String("profile", "dev", "dev, ci, or release")
	previous := f.String("previous", "", "last trusted site directory")
	candidate := f.String("candidate", "", "directory of proposed per-product signed bundles (read-only by default)")
	promote := f.String("promote", "", "atomically promote candidates against this exact protected Git commit")
	dest := f.String("out", "", "fresh Pages staging root")
	check := f.Bool("check-releases", false, "require public GitHub release attachment checks")
	path := f.String("report", "", "also write the JSON report atomically")
	catalog := f.String("catalog", "", "single v1 catalog file")
	id := f.String("id", "", "expected product ID")
	key := f.String("public-key", "", "base64 public key")
	current := f.String("current", "", "installed version")
	target := f.String("target", "", "target triple")
	preview := f.Bool("preview", false, "include prereleases")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || (*workspace == "") == (*catalog == "") || (*profile != "dev" && *profile != "ci" && *profile != "release") {
		return 3, errors.New("supply exactly one --workspace or --catalog and a supported profile")
	}
	now := time.Now().UTC()
	if *workspace != "" {
		if *id != "" || *key != "" || *current != "" || *target != "" || *preview {
			return 3, errors.New("single catalog options are not allowed with --workspace")
		}
		root := *workspace
		if _, err := os.Stat(filepath.Join(root, "update-products.json")); os.IsNotExist(err) {
			root = filepath.Join(root, "site")
		}
		protected := []string{filepath.Join(root, "update-products.json"), filepath.Join(root, "update-keys.json"), filepath.Join(root, "update-roots"), filepath.Join(root, "updates"), *candidate}
		for _, dir := range []string{*previous, *dest} {
			if dir != "" {
				protected = append(protected, filepath.Join(dir, "updates"))
			}
		}
		if err := protectReport(*path, protected...); err != nil {
			return 3, err
		}
		r, err := site.Build(ctx, site.Options{Root: root, Previous: *previous, Out: *dest, Profile: *profile, Now: now, Candidate: *candidate, Promote: *promote,
			CheckReleases: *check, Remote: site.GitHub{Token: os.Getenv("GITHUB_TOKEN")}})
		if err != nil {
			return 3, err
		}
		fmt.Fprintf(stderr, "%s: %d approved, %d retained, %d registered (%s)\n", r.Status, r.Approved, r.Retained, len(r.Products), r.Profile)
		if r.FailedCheck != "" {
			fmt.Fprintf(stderr, "failed check: %s (%s)\n", r.FailedCheck, r.Code)
		}
		return exitStatus(r.Status), report(out, *path, r)
	}
	if *check || *previous != "" || *dest != "" || *candidate != "" || *promote != "" || (*target == "") != (*current == "") || *preview && *current == "" {
		return 3, errors.New("invalid catalog flags")
	}
	if err := protectReport(*path, *catalog); err != nil {
		return 3, err
	}
	pub, err := verify.PublicKey(*key)
	if err != nil || !verify.ValidID(*id) {
		return 3, errors.New("invalid product ID or public key")
	}
	action := verify.Inspect
	if *current != "" {
		action = verify.Discover
	}
	if *profile == "release" {
		if action == verify.Discover {
			return 3, errors.New("release profile cannot use discovery as a release gate")
		}
		action = verify.Publish
	}
	b, err := fsx.Read(*catalog, verify.Limit+1)
	if err != nil && !errors.Is(err, fsx.ErrTooLarge) {
		return 3, err
	}
	d, err := (verify.Engine{}).Evaluate(ctx, verify.Request{Action: action, Policy: verify.V1(*id, pub), Catalog: b, Now: now, Target: *target, Current: *current, Preview: *preview})
	if err != nil {
		return 3, err
	}
	return exitStatus(d.Status), report(out, *path, d)
}
