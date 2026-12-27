package site

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type Options struct {
	Root, Out, Previous, Profile string
	Candidate, Promote           string
	Now                          time.Time
	CheckReleases                bool
	Remote                       ReleaseSource
}

type Result struct {
	ID               string           `json:"id"`
	State            string           `json:"state"`
	Source           string           `json:"source"`
	Decision         *verify.Decision `json:"decision,omitempty"`
	Rejected         *verify.Decision `json:"rejected,omitempty"`
	PreviousRejected *verify.Decision `json:"previousRejected,omitempty"`
	PolicyDigest     string           `json:"policyDigest"`
	Retryable        bool             `json:"retryable"`
}

type Report struct {
	Schema      int           `json:"schema"`
	EngineBuild string        `json:"engineBuild"`
	Profile     string        `json:"profile"`
	Status      verify.Status `json:"status"`
	Code        verify.Code   `json:"code"`
	FailedCheck string        `json:"failedCheck,omitempty"`
	Products    []Result      `json:"products"`
	Approved    int           `json:"approved"`
	Retained    int           `json:"retained"`
	Active      int           `json:"active"`
	Missing     []string      `json:"missing,omitempty"`
	History     *History      `json:"history,omitempty"`
}

func evaluate(ctx context.Context, o Options, p registration, root string) (verify.Decision, []byte, error) {
	path := filepath.Join(root, "updates", "v1", p.ID+".json")
	b, err := fsx.Read(path, verify.Limit)
	if err != nil && !os.IsNotExist(err) && !errors.Is(err, fsx.ErrTooLarge) {
		return verify.Decision{}, nil, err
	}
	decision, view, e := (verify.Engine{}).Review(ctx, verify.Request{Action: verify.Inspect, Policy: p.rule, Catalog: b, Now: o.Now})
	if e != nil {
		return decision, nil, e
	}
	if os.IsNotExist(err) {
		decision.Code = verify.SourceUnavailable
	}
	if decision.Status == verify.Allow && o.CheckReleases {
		if o.Remote == nil {
			return decision, nil, errors.New("public release source not configured")
		}
		for _, r := range view.Records() {
			if !o.Now.Before(r.Expires) {
				continue
			}
			if code := o.Remote.Check(ctx, p.Repo, r); code != verify.OK {
				decision.Status, decision.Code = verify.Deny, code
				if code == verify.SourceUnavailable || code == verify.RateLimited {
					decision.Status = verify.Pending
				}
				break
			}
		}
	}
	return decision, b, nil
}

// Build writes only into a fresh staging tree. A rejected product with no live
// previous catalog prevents deployment. All products are still evaluated.
func Build(ctx context.Context, o Options) (Report, error) {
	report := Report{Schema: 1, EngineBuild: verify.Build, Profile: o.Profile, Status: verify.Allow, Code: verify.OK}
	if o.Profile != "dev" && o.Profile != "ci" && o.Profile != "release" {
		return report, errors.New("unknown profile")
	}
	products, err := registry(o.Root)
	if err != nil {
		return report, err
	}
	if o.Profile == "release" {
		return publish(ctx, o, products, report)
	}
	if o.Candidate != "" || o.Promote != "" {
		return report, errors.New("production evidence requires the release profile")
	}
	files := map[string][]byte{}
	for _, p := range products {
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		item := Result{ID: p.ID, State: p.State, Source: "disabled", PolicyDigest: p.rule.Digest()}
		if p.State == "active" {
			report.Active++
			decision, b, err := evaluate(ctx, o, p, o.Root)
			if err != nil {
				return report, err
			}
			item.Source = "candidate"
			if decision.Status != verify.Allow && o.Previous != "" {
				candidate := decision
				item.Rejected = &candidate
				prior, old, err := evaluate(ctx, o, p, o.Previous)
				if err != nil {
					return report, err
				}
				if prior.Status == verify.Allow {
					decision, b = prior, old
					item.Source = "retained"
					report.Retained++
				} else {
					item.PreviousRejected = &prior
				}
			}
			item.Decision = &decision
			if decision.Status == verify.Allow {
				files[p.ID+".json"] = b
				report.Approved++
			} else {
				item.Source = "unavailable"
				item.Retryable = decision.Code == verify.SourceUnavailable || decision.Code == verify.RateLimited
				if report.Status == verify.Allow || report.Status == verify.Pending && decision.Status == verify.Deny {
					report.Status, report.Code = decision.Status, decision.Code
				}
			}
		}
		report.Products = append(report.Products, item)
	}
	if o.Out == "" || report.Status != verify.Allow || len(files) == 0 {
		return report, nil
	}
	if err := os.MkdirAll(o.Out, 0755); err != nil {
		return report, err
	}
	err = fsx.FreshDir(filepath.Join(o.Out, "updates"), func(tmp string) error {
		if err := os.Mkdir(filepath.Join(tmp, "v1"), 0755); err != nil {
			return err
		}
		for name, b := range files {
			if err := os.WriteFile(filepath.Join(tmp, "v1", name), b, 0644); err != nil {
				return err
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return report, fmt.Errorf("stage updates: %w", err)
	}
	return report, nil
}
