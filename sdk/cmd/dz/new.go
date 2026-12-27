package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/project"
)

func newCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 3, errors.New("dz new requires a product ID")
	}
	o := project.Options{ID: args[0]}
	f := flag.NewFlagSet("new", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.StringVar(&o.Name, "name", "", "display name")
	f.StringVar(&o.Owner, "owner", "", "GitHub owner for a standalone project outside Deziro")
	f.StringVar(&o.Dest, "dest", "", "new project directory")
	f.StringVar(&o.Kit, "kit", ".", "kit directory containing starter/ and sdk/")
	f.StringVar(&o.Key, "public-key", "", "optional base64 public key")
	f.StringVar(&o.TrustRoot, "trust-root", "", "pinned TUF root.json for the v2 portable profile (also requires --public-key)")
	f.StringVar(&o.Preset, "preset", "desktop", "minimal, desktop, overlay, resident, workbench or hybrid")
	f.StringVar(&o.SDKVersion, "sdk-version", "", "published Go module tag instead of local workspace")
	f.Func("with", "cli or additional resident/hybrid host requirements", func(s string) error { o.With = append(o.With, strings.Split(s, ",")...); return nil })
	dry := f.Bool("dry-run", false, "print plan without writing files")
	if err := f.Parse(args[1:]); err != nil {
		return 3, err
	}
	if f.NArg() != 0 {
		return 3, errors.New("unexpected arguments")
	}
	plan, err := project.Create(ctx, o, *dry)
	if err != nil {
		return 3, err
	}
	return 0, report(out, "", plan)
}
