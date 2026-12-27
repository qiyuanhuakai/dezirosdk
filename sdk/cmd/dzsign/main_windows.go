// Command dzsign is an offline, current-user signing companion for the first
// production pilot. It cannot grant publication or deploy a Pages site.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/signing"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const usage = `dzsign init --out NEW_PUBLIC_DIR
dzsign public --out NEW_PUBLIC_DIR
dzsign issue --tag TAG --artifacts SIGNED_GITHUB_BUILD --out NEW_CANDIDATES_DIR`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dzsign:", err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	fs := flag.NewFlagSet("dzsign", flag.ContinueOnError)
	out := fs.String("out", "", "fresh output directory")
	tag := fs.String("tag", "", "verified GitHub tag")
	assets := fs.String("artifacts", "", "complete signed release bundle directory")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *out == "" {
		return fmt.Errorf("%s", usage)
	}
	if _, err := os.Lstat(*out); !os.IsNotExist(err) {
		return fmt.Errorf("output must not exist")
	}
	if st, err := os.Stat(filepath.Dir(*out)); err != nil || !st.IsDir() {
		return fmt.Errorf("output parent missing")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	switch args[0] {
	case "issue":
		if !v.ValidTag(*tag) || *assets == "" {
			return fmt.Errorf("%s", usage)
		}
		result, err := signing.Issue(ctx, *tag, *assets, *out)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "init", "public":
		if *assets != "" || *tag != "" {
			return fmt.Errorf("%s", usage)
		}
		p, err := signing.Provision(args[0] == "init", *out)
		if err != nil {
			return err
		}
		fmt.Printf("%s  root SHA256 %s  policy SHA256 %s\n", p.Policy.ID, v.Digest(p.Anchor), p.Policy.Digest())
		return nil
	}
	return fmt.Errorf("%s", usage)
}
