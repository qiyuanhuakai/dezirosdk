package main

import (
	"context"
	"errors"
	"flag"
	"io"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/packaging"
)

func packCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("pack", flag.ContinueOnError)
	f.SetOutput(stderr)
	var o packaging.Options
	f.StringVar(&o.Project, "project", ".", "trusted generated project directory")
	f.StringVar(&o.Out, "out", "", "fresh destination with an existing parent")
	f.StringVar(&o.Profile, "profile", "dev", "dev or candidate (requires a clean, tagged project)")
	f.BoolVar(&o.DryRun, "dry-run", false, "validate the project and show the plan without building or writing")
	f.Func("target", "one declared portable target, repeat to select more (default all)", func(value string) error {
		o.Targets = append(o.Targets, value)
		return nil
	})
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 {
		return 3, errors.New("unexpected pack arguments")
	}
	r, err := packaging.Build(ctx, o)
	if err != nil {
		return 3, err
	}
	return 0, report(out, "", r)
}
