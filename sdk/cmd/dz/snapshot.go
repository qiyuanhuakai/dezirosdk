package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type snapshotReport struct {
	Schema      int              `json:"schema"`
	EngineBuild string           `json:"engineBuild"`
	ID          string           `json:"id"`
	Status      verify.Status    `json:"status"`
	Code        verify.Code      `json:"code"`
	History     *trust.History   `json:"history,omitempty"`
	ValidUntil  *time.Time       `json:"validUntil,omitempty"`
	Decision    *verify.Decision `json:"decision,omitempty"`
}

func snapshotCmd(ctx context.Context, args []string, out, stderr io.Writer) (int, error) {
	f := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	f.SetOutput(stderr)
	dir := f.String("bundle", "", "materialized v2 bundle directory")
	online := f.Bool("site", false, "refresh signed v2 metadata from the official site")
	root := f.String("root", "", "pinned initial root file")
	policy := f.String("policy", "", "trusted product policy file")
	state := f.String("state", "", "private persistent state outside the bundle")
	path := f.String("report", "", "write JSON report")
	target := f.String("target", "", "target triple")
	current := f.String("current", "", "installed version")
	preview := f.Bool("preview", false, "include prereleases")
	if err := f.Parse(args); err != nil {
		return 3, err
	}
	if f.NArg() != 0 || (*dir != "") == *online || *root == "" || *policy == "" || *state == "" || (*target == "") != (*current == "") || *preview && *target == "" ||
		*target != "" && (!verify.ValidTarget(*target) || !verify.ValidVersion(*current)) {
		return 3, errors.New("need --bundle or --site, --root, --policy, --state and optionally --current and --target")
	}
	if err := protectReport(*path, *dir, *root, *policy, *state); err != nil {
		return 3, err
	}
	for _, trusted := range []string{*root, *policy, *state} {
		if err := outside(trusted, *dir); err != nil {
			return 3, err
		}
	}
	c, err := trust.Load(*root, *policy, *state)
	if err != nil {
		return 3, fmt.Errorf("load trusted configuration: %w", err)
	}
	r := snapshotReport{Schema: 1, EngineBuild: verify.Build, ID: c.Policy.ID, Status: verify.Deny}
	var s *trust.Verified
	if *online {
		s, err = c.RefreshSite(ctx, nil)
	} else {
		var b trust.Bundle
		b, err = trust.ReadBundle(*dir)
		if err == nil {
			s, err = c.Refresh(ctx, b, time.Now().UTC())
		}
	}
	if err != nil {
		r.Code = trust.FailureCode(err)
		if r.Code == verify.ConfigError {
			return 3, err
		}
		if r.Code == verify.SourceUnavailable || r.Code == verify.RateLimited {
			r.Status = verify.Pending
		}
	} else {
		history, until := s.History(), s.ValidUntil()
		r.Status, r.Code, r.History, r.ValidUntil = verify.Allow, verify.OK, &history, &until
		if *target != "" {
			d, err := s.Discover(ctx, *current, *target, *preview, time.Now().UTC())
			if err != nil {
				return 3, err
			}
			r.Status, r.Code, r.Decision = d.Status, d.Code, &d
		}
	}
	return exitStatus(r.Status), report(out, *path, r)
}
