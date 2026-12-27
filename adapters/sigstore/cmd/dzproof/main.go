// dzproof is the optional offline Sigstore evidence checker. It never installs files.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"

	proof "github.com/qiyuanhuakai/dezirosdk/sdk/adapters/sigstore"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out, stderr io.Writer) int {
	f := flag.NewFlagSet("dzproof", flag.ContinueOnError)
	f.SetOutput(stderr)
	evidence := f.String("evidence", "", "Menu evidence directory with github.json, SHA256SUMS.txt and a Sigstore bundle")
	tag := f.String("tag", "", "expected Menu release tag")
	revision := f.String("revision", "", "independently resolved expected tag commit")
	artifacts := f.String("artifacts", "", "also hash the entire local release set")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 3
	}
	if f.NArg() != 0 || *evidence == "" || *tag == "" || *revision == "" {
		f.Usage()
		return 3
	}
	r := proof.Audit(ctx, proof.Menu(*tag, *revision), *evidence, *artifacts)
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if enc.Encode(r) != nil {
		return 3
	}
	if r.Code == v.ConfigError || r.Code == v.Cancelled {
		return 3
	}
	switch r.Status {
	case v.Pending:
		return 2
	case v.Allow:
		return 0
	default:
		return 1
	}
}
