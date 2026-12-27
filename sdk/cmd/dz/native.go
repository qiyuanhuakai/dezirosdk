package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func evidenceCmd(ctx context.Context, kind string, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet(kind, flag.ContinueOnError)
	f.SetOutput(stderr)
	plan := f.String("plan", "", "trusted evidence plan JSON with frozen public metadata")
	dir := f.String("artifacts", "", "optional local package directory for binary inspection")
	path := f.String("report", "", "save report JSON")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || *plan == "" {
		return 3, errors.New("need --plan")
	}
	if err := protectEvidence(*path, *plan, *dir, kind); err != nil {
		return 3, err
	}
	if kind == "hosts" {
		r, err := release.HostAudit(ctx, *plan, *dir)
		if err != nil {
			return 3, err
		}
		fmt.Fprintf(stderr, "%s: %d host targets (%s)\n", r.Status, len(r.Evidence), r.Scope)
		return exitStatus(r.Status), report(out, *path, r)
	}
	r, err := release.NativeAudit(ctx, *plan, *dir)
	if err != nil {
		return 3, err
	}
	fmt.Fprintf(stderr, "%s: %d native targets (%s)\n", r.Status, len(r.Evidence), r.Scope)
	return exitStatus(r.Status), report(out, *path, r)
}

func protectEvidence(path, plan, dir, kind string) error {
	if path == "" {
		return nil
	}
	paths := []string{plan, dir}
	raw, err := fsx.Read(plan, verify.Limit)
	if err != nil {
		return err
	}
	var ids []string
	if kind == "hosts" {
		var set release.HostPlan
		if err := safejson.Decode(raw, &set); err != nil {
			return err
		}
		for _, p := range set.Products {
			ids = append(ids, p.ID)
		}
	} else {
		var set release.NativeSet
		if err := safejson.Decode(raw, &set); err != nil {
			return err
		}
		for _, p := range set.Products {
			ids = append(ids, p.Policy.ID)
		}
	}
	for _, id := range ids {
		if !verify.ValidID(id) {
			return verify.ErrInvalid
		}
		paths = append(paths, filepath.Join(filepath.Dir(plan), id))
	}
	return protectReport(path, paths...)
}
