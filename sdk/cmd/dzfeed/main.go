// dzfeed creates v1 candidates with a persistent signing ledger. No publishing.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "dzfeed:", err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string, out, stderr io.Writer) error {
	c := release.Candidate{Files: map[string]string{}}
	f := flag.NewFlagSet("dzfeed", flag.ContinueOnError)
	f.SetOutput(stderr)
	create := f.Bool("init", false, "create a new seed and adjacent ledger, print public key")
	f.StringVar(&c.Seed, "key", "", "private seed file with adjacent .ledger.json")
	f.StringVar(&c.ID, "id", "", "product ID")
	f.StringVar(&c.Tag, "tag", "", "exact tag vX.Y.Z")
	f.StringVar(&c.Out, "out", "", "v1 candidate directory")
	f.IntVar(&c.Days, "days", 90, "valid for 1 to 365 days")
	if err := f.Parse(args); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if *create {
		if f.NArg() != 0 || c.Seed == "" || f.NFlag() != 2 {
			return errors.New("-init only accepts -key")
		}
		pub, err := release.Init(c.Seed)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, pub)
		return err
	}
	for _, arg := range f.Args() {
		target, path, ok := strings.Cut(arg, "=")
		if !ok || path == "" || c.Files[target] != "" {
			return errors.New("expected unique target=path arguments")
		}
		c.Files[target] = path
	}
	path, err := release.SignCandidate(ctx, c, time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, path)
	return err
}
