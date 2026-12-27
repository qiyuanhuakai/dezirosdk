package site

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/promotion"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

// History reports the immutable base and resulting revision. It is never a
// deployment permit. A Pages build always re-reads the live protected ledger.
type History struct {
	Repository string `json:"repository"`
	Before     string `json:"before,omitempty"`
	Revision   string `json:"revision,omitempty"`
	Mode       string `json:"mode"`
	Changed    bool   `json:"changed"`
}
type transaction interface {
	Head() string
	Has(string) bool
	Changed() bool
	Review(context.Context, v.Policy, []byte, *trust.Bundle) (v.Decision, map[string][]byte)
	Finish(context.Context, string, time.Time) (string, error)
}

func publish(ctx context.Context, o Options, products []registration, r Report) (Report, error) {
	return releaseBuild(ctx, o, products, r, func(ctx context.Context, now time.Time) (transaction, error) { return promotion.Open(ctx, now) })
}

func (r *Report) fail(err error, stage string) {
	d := promotion.Rejection(v.Policy{}, err, stage)
	r.Status, r.Code, r.Missing, r.FailedCheck = d.Status, d.Code, d.Missing, d.FailedCheck
}
func releaseBuild(ctx context.Context, o Options, products []registration, r Report, open func(context.Context, time.Time) (transaction, error)) (Report, error) {
	if o.Previous != "" {
		return r, errors.New("release history comes from the protected ledger, not --previous")
	}
	if o.Promote != "" && (o.Candidate == "" || !evidence.Revision(o.Promote)) {
		return r, errors.New("supply --candidate and the observed 40-character Git commit with --promote")
	}
	if o.Candidate != "" && o.Out != "" {
		return r, errors.New("use a separate read-only verification for --out after promotion")
	}
	active := map[string]bool{}
	for _, p := range products {
		if p.State == "active" {
			active[p.ID] = true
			r.Active++
		}
		r.Products = append(r.Products, Result{ID: p.ID, State: p.State, Source: "disabled", PolicyDigest: p.rule.Digest()})
	}
	if r.Active == 0 {
		r.Status, r.Code, r.Missing = v.Pending, v.NoTarget, []string{"active_product"}
		r.FailedCheck = "active_product"
		return r, nil
	}
	proposed := map[string]bool{}
	mode := "read"
	if o.Candidate != "" {
		mode = "preview"
		if o.Promote != "" {
			mode = "promote"
		}
		st, err := os.Lstat(o.Candidate)
		if err != nil || !st.IsDir() {
			return r, errors.New("expected a directory of signed product bundles")
		}
		dirs, err := os.ReadDir(o.Candidate)
		if err != nil {
			return r, err
		}
		if len(dirs) == 0 {
			return r, errors.New("empty candidate directory")
		}
		for _, dir := range dirs {
			if !dir.IsDir() || !active[dir.Name()] {
				return r, errors.New("unknown, inactive or invalid candidate directory")
			}
			proposed[dir.Name()] = true
		}
	}
	// An old v1 directory is useful for diagnosing its signature and expiry.
	// It cannot bootstrap an active product or be used as a fallback.
	roots := filepath.Join(o.Root, "update-roots")
	info, err := os.Lstat(roots)
	if os.IsNotExist(err) {
		for i, p := range products {
			if !active[p.ID] {
				continue
			}
			d := promotion.Rejection(p.rule, v.Failure{Code: v.ProofMissing}, "trusted_root")
			b, e := fsx.Read(filepath.Join(o.Root, "updates", "v1", p.ID+".json"), v.Limit)
			if e == nil {
				d, e = (v.Engine{}).Evaluate(ctx, v.Request{Action: v.Publish, Policy: p.rule, Catalog: b, Now: o.Now})
				if e != nil {
					return r, e
				}
			} else if !os.IsNotExist(e) {
				d = promotion.Rejection(p.rule, e, "catalog")
			}
			r.Products[i].Decision = &d
			r.Products[i].Source = "unavailable"
			r.block(d)
		}
		return r, nil
	}
	if err != nil || !info.IsDir() {
		return r, errors.New("invalid update root directory")
	}
	r.History = &History{Repository: promotion.Repository, Mode: mode}
	tx, err := open(ctx, o.Now)
	if err != nil {
		r.fail(err, evidence.Ledger)
		return r, ctx.Err()
	}
	r.History.Before = tx.Head()
	if o.Promote != "" && o.Promote != tx.Head() {
		r.fail(v.Failure{Code: v.CatalogConflict}, evidence.Ledger)
		return r, nil
	}
	objects := map[string][]byte{}
	var rejected *v.Decision
	for i, p := range products {
		if !active[p.ID] {
			continue
		}
		if err = ctx.Err(); err != nil {
			return r, err
		}
		item := &r.Products[i]
		anchor, e := fsx.Read(filepath.Join(roots, p.ID+".json"), 128<<10)
		var b *trust.Bundle
		var d v.Decision
		var files map[string][]byte
		item.Source = "ledger"
		if e != nil {
			d = promotion.Rejection(p.rule, e, "trusted_root")
		} else {
			if proposed[p.ID] {
				item.Source = "candidate"
				data, loadErr := trust.ReadBundle(filepath.Join(o.Candidate, p.ID))
				b = &data
				if loadErr != nil {
					d = promotion.Rejection(p.rule, loadErr, evidence.Snapshot)
				}
			}
			if d.Status == "" {
				d, files = tx.Review(ctx, p.rule, anchor, b)
			}
			if proposed[p.ID] && d.Status != v.Allow && tx.Has(p.ID) {
				failed := d
				item.Rejected = &failed
				old, prior := tx.Review(ctx, p.rule, anchor, nil)
				if old.Status == v.Allow {
					d, files = old, prior
					item.Source = "retained"
					r.Retained++
					if rejected == nil || failed.Status == v.Deny {
						rejected = &failed
					}
				} else {
					item.PreviousRejected = &old
				}
			}
		}
		item.Decision = &d
		if d.Status != v.Allow {
			item.Source = "unavailable"
			item.Retryable = d.Code == v.SourceUnavailable || d.Code == v.RateLimited
			r.block(d)
			continue
		}
		if len(files) == 0 || d.Action != v.Publish || d.Subject.ID != p.ID || d.ValidUntil == nil || d.PolicyDigest != p.rule.Digest() {
			return r, errors.New("missing publication binding")
		}
		for name, raw := range files {
			if _, dup := objects[name]; dup {
				return r, errors.New("duplicate publication path")
			}
			objects[name] = raw
		}
		r.Approved++
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if rejected != nil && !tx.Changed() {
		r.block(*rejected)
	}
	if r.Status != v.Allow || r.Active != r.Approved {
		return r, nil
	}
	at, err := tx.Finish(ctx, o.Promote, time.Now().UTC())
	if err != nil {
		r.fail(err, evidence.Ledger)
		return r, ctx.Err()
	}
	r.History.Revision = at
	r.History.Changed = at != tx.Head()
	if o.Promote != "" && !r.History.Changed {
		r.Status, r.Code = v.NoChange, v.Current
	}
	if o.Out == "" {
		return r, nil
	}
	if err = os.MkdirAll(o.Out, 0755); err != nil {
		return r, err
	}
	err = fsx.FreshDir(filepath.Join(o.Out, "updates"), func(tmp string) error {
		for name, raw := range objects {
			suffix, ok := strings.CutPrefix(name, "updates/")
			if !ok || !filepath.IsLocal(suffix) {
				return errors.New("invalid publication path")
			}
			path := filepath.Join(tmp, filepath.FromSlash(suffix))
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return err
			}
			if err := os.WriteFile(path, raw, 0644); err != nil {
				return err
			}
		}
		for _, p := range r.Products {
			if p.Decision != nil && !time.Now().Before(*p.Decision.ValidUntil) {
				return v.Failure{Code: v.Expired}
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return r, fmt.Errorf("stage verified repository: %w", err)
	}
	return r, nil
}

func (r *Report) block(d v.Decision) {
	if r.Status == v.Allow || r.Status == v.Pending && d.Status == v.Deny {
		r.Status, r.Code, r.Missing, r.FailedCheck = d.Status, d.Code, d.Missing, d.FailedCheck
	}
}
