package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/trial"
)

func trialCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("trial", flag.ContinueOnError)
	f.SetOutput(stderr)
	var q trial.Request
	f.StringVar(&q.ID, "id", "", "expected portable application id")
	f.StringVar(&q.Tag, "tag", "", "expected canonical release tag")
	f.StringVar(&q.Current, "current", "", "simulated installed version")
	f.BoolVar(&q.Preview, "preview", false, "include prereleases for this offline check")
	f.BoolVar(&q.PipeCheck, "pipe-check", false, "also measure each verified archive in a read-only child process")
	f.BoolVar(&q.ResumeCheck, "resume-check", false, "interrupt each local transfer and require a conditional range response")
	f.StringVar(&q.Artifacts, "artifacts", "", "parent of a version directory with matrix.json, github.json and packages")
	f.StringVar(&q.Out, "out", "", "new folder for public test keys, static test repository and result")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || q.ID == "" || q.Tag == "" || q.Current == "" || q.Artifacts == "" || q.Out == "" {
		return 3, errors.New("supply --id, --tag, --current, --artifacts and --out")
	}
	if err := outside(q.Out, q.Artifacts); err != nil {
		return 3, err
	}
	if err := outside(q.Artifacts, q.Out); err != nil {
		return 3, err
	}
	r, err := trial.Run(ctx, q)
	if err != nil {
		return 3, err
	}
	return exitStatus(r.Status), report(out, "", r)
}

func readTrialPipe() int {
	for _, stream := range []*os.File{os.Stdin, os.Stdout} {
		if st, err := stream.Stat(); err != nil || st.Mode()&os.ModeNamedPipe == 0 {
			return 3
		}
	}
	if err := trial.ReadPipe(os.Stdin, os.Stdout); err != nil {
		return 1
	}
	return 0
}
