package main

import (
	"context"
	"errors"
	"flag"
	"io"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func rehearseCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("rehearse", flag.ContinueOnError)
	f.SetOutput(stderr)
	var q rehearsal.Request
	f.StringVar(&q.Root, "root", "", "independent local TUF trust anchor")
	f.StringVar(&q.Policy, "policy", "", "local portable product policy")
	f.StringVar(&q.Bundle, "bundle", "", "offline signed metadata directory")
	f.StringVar(&q.Artifacts, "artifacts", "", "version folders containing matrix.json, github.json and local packages")
	f.StringVar(&q.Store, "store", "", "private local rehearsal directory for one product")
	f.StringVar(&q.Expect, "expect", "", "expected head SHA-256, or empty for the first local revision")
	f.BoolVar(&q.TextDemo, "text-demo", false, "use the isolated offline demo product's README samples")
	dst := f.String("report", "", "write diagnostic JSON outside the store and inputs")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || q.Root == "" || q.Policy == "" || q.Store == "" || q.Artifacts == "" || q.Bundle == "" ||
		q.Expect != rehearsal.Empty && !verify.ValidDigest(q.Expect) {
		return 3, errors.New("need --root, --policy, --bundle, --artifacts, --store and --expect empty or SHA256")
	}
	if err := protectReport(*dst, q.Store, q.Bundle, q.Artifacts, q.Root, q.Policy); err != nil {
		return 3, err
	}
	if err := outside(q.Store, q.Root, q.Policy, q.Bundle, q.Artifacts); err != nil {
		return 3, err
	}
	for _, path := range []string{q.Root, q.Policy, q.Bundle, q.Artifacts} {
		if err := outside(path, q.Store); err != nil {
			return 3, err
		}
	}
	for _, trusted := range []string{q.Root, q.Policy} {
		if err := outside(trusted, q.Bundle, q.Artifacts); err != nil {
			return 3, err
		}
	}
	r, err := rehearsal.Run(ctx, q)
	if err != nil {
		return 3, err
	}
	return exitStatus(r.Status), report(out, *dst, r)
}
