// Command pipe passes a single test frame to the packaged reader using
// os/exec's anonymous pipes on both Windows and Unix. Node may present a
// socket pair for stdio on Unix, which the receiver deliberately rejects.
package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func main() {
	os.Exit(relay())
}

func relay() int {
	if len(os.Args) != 2 || !filepath.IsAbs(os.Args[1]) {
		return 3
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[1], "__trial-read-pipe")
	// Hide *os.File so exec creates new pipes instead of inheriting stdio.
	cmd.Stdin = struct{ io.Reader }{os.Stdin}
	cmd.Stdout = struct{ io.Writer }{os.Stdout}
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err == nil {
		return 0
	}
	var status *exec.ExitError
	if errors.As(err, &status) && status.ExitCode() == 1 {
		return 1
	}
	return 3
}
