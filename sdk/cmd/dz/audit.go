package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
)

func auditCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("audit", flag.ContinueOnError)
	f.SetOutput(stderr)
	dir := f.String("artifacts", "", "directory of finished archives")
	matrix := f.String("matrix", "", "trusted build matrix JSON")
	github := f.String("github-snapshot", "", "frozen GitHub asset metadata (audit only)")
	path := f.String("report", "", "write JSON report")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || *dir == "" || *matrix == "" || *github == "" {
		return 3, errors.New("need --matrix, --artifacts, and --github-snapshot")
	}
	if err := protectReport(*path, *matrix, *github, *dir); err != nil {
		return 3, err
	}
	r, err := release.Audit(ctx, *matrix, *dir, *github)
	if err != nil {
		return 3, err
	}
	fmt.Fprintf(stderr, "%s: %d matched archives, %d need build provenance review\n", r.Status, r.Matched, len(r.Unclean))
	return exitStatus(r.Status), report(out, *path, r)
}
