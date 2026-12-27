// Package lab runs the Native Kit's offline update exercise. It accepts no
// URLs, paths, signing keys, release files, or application configuration.
// Neither its results nor the sample keys authorize a real update.
package lab

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/demo"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Result contains only display data. A non-nil error invalidates all results.
type Result struct {
	First, Second                       string
	ChangedBytes, Rollback, StaleWriter v.Code
	Removed                             bool
}

var (
	unexpected = errors.New("offline checks did not match the expected results")
	cleanup    = errors.New("offline samples could not be removed")
)

// Run creates a fresh isolated fixture, exercises the client and publisher,
// then discards both the files and the trust history before returning.
func Run(ctx context.Context) (Result, error) {
	return run(ctx, "", rehearsal.Run)
}

type publish func(context.Context, rehearsal.Request) (rehearsal.Report, error)

func run(ctx context.Context, parent string, apply publish) (result Result, err error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	dir, err := os.MkdirTemp(parent, "deziro-lab-*")
	if err != nil {
		return Result{}, err
	}
	defer func() {
		if cleanErr := os.RemoveAll(dir); cleanErr != nil {
			result, err = Result{}, cleanup
			return
		}
		if ctx.Err() != nil {
			result, err = Result{}, ctx.Err()
			return
		}
		if err == nil {
			result.Removed = true
		}
	}()

	inputs := filepath.Join(dir, "fixture")
	d, err := demo.Run(ctx, inputs)
	if err != nil {
		return Result{}, err
	}
	if !d.Cleaned || d.ProductionReady || d.Rollback != v.CatalogRollback ||
		d.Tamper != v.DigestMismatch || len(d.Versions) != 2 || d.Versions[0] == d.Versions[1] {
		return Result{}, unexpected
	}

	q := rehearsal.Request{
		Root: filepath.Join(inputs, "root.json"), Policy: filepath.Join(inputs, "policy.json"),
		Artifacts: filepath.Join(inputs, "samples"), Store: filepath.Join(dir, "site"), TextDemo: true,
	}
	check := func(bundle, expect string, status v.Status, code v.Code) (rehearsal.Report, error) {
		if err := ctx.Err(); err != nil {
			return rehearsal.Report{}, err
		}
		q.Bundle, q.Expect = filepath.Join(inputs, bundle), expect
		r, err := apply(ctx, q)
		if err != nil {
			return r, err
		}
		if r.ProductionReady || !r.TextDemo || r.ID != d.Product || r.Status != status || r.Code != code || r.Changed != (status == v.Allow) {
			return r, unexpected
		}
		return r, nil
	}

	a, err := check("first", rehearsal.Empty, v.Allow, v.OK)
	if err != nil {
		return Result{}, err
	}
	if a.Matched != 1 || !v.ValidDigest(a.Revision) {
		return Result{}, unexpected
	}
	stale, err := check("second", rehearsal.Empty, v.Deny, v.CatalogConflict)
	if err != nil {
		return Result{}, err
	}
	b, err := check("second", a.Revision, v.Allow, v.OK)
	if err != nil {
		return Result{}, err
	}
	if b.Matched != 2 || !v.ValidDigest(b.Revision) || b.Revision == a.Revision {
		return Result{}, unexpected
	}
	rejected, err := check("first", b.Revision, v.Deny, v.CatalogRollback)
	if err != nil {
		return Result{}, err
	}
	// A retry after the rejected rollback must still see the newer head.
	retry, err := check("second", b.Revision, v.NoChange, v.Current)
	if err != nil {
		return Result{}, err
	}
	if retry.Revision != b.Revision {
		return Result{}, unexpected
	}

	return Result{First: d.Versions[0], Second: d.Versions[1], ChangedBytes: d.Tamper, Rollback: rejected.Code, StaleWriter: stale.Code}, nil
}
