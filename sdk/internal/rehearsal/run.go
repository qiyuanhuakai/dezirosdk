package rehearsal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type Request struct {
	Root, Policy, Bundle, Artifacts, Store, Expect string
	TextDemo                                       bool
}

type Report struct {
	Schema          int        `json:"schema"`
	Engine          string     `json:"engineBuild"`
	Scope           string     `json:"scope"`
	Status          v.Status   `json:"status"`
	Code            v.Code     `json:"code"`
	ID              string     `json:"id,omitempty"`
	TextDemo        bool       `json:"textDemo"`
	Previous        string     `json:"previous,omitempty"`
	Revision        string     `json:"revision,omitempty"`
	Site            string     `json:"relativeSite,omitempty"`
	Changed         bool       `json:"changed"`
	Objects         int        `json:"metadataObjects"`
	Matched         int        `json:"assetsMatched"`
	ValidUntil      *time.Time `json:"validUntil,omitempty"`
	ProductionReady bool       `json:"productionReady"`
}

func Run(ctx context.Context, q Request) (Report, error) {
	r := Report{Schema: 1, Engine: v.Build, Scope: scope, Status: v.Deny, Code: v.InvalidSchema, TextDemo: q.TextDemo}
	if err := r.run(ctx, q); err != nil {
		r.Code = trust.FailureCode(err)
		if ctx.Err() != nil {
			r.Code = v.Cancelled
			return r, ctx.Err()
		}
		switch r.Code {
		case v.SourceUnavailable, v.ProofMissing:
			r.Status = v.Pending
		case v.ConfigError:
			return r, err
		}
	}
	return r, nil
}
func (r *Report) run(ctx context.Context, q Request) error {
	if q.Store == "" || q.Bundle == "" || q.Artifacts == "" || q.Root == "" || q.Policy == "" || q.Expect != Empty && !v.ValidDigest(q.Expect) {
		return invalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	config, err := trust.Load(q.Root, q.Policy, filepath.Join(q.Store, ".dz-state"))
	if err != nil {
		return err
	}
	r.ID = config.Policy.ID
	if q.TextDemo != (r.ID == "deziro-offline-demo") {
		return mismatch
	}
	if err := directory(q.Store); err != nil {
		return err
	}
	unlock, err := fsx.Lock(filepath.Join(q.Store, "writer.dz-lock"))
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return conflict
		}
		return err
	}
	defer unlock()
	previous, err := readHead(q.Store, r.ID)
	if err != nil {
		return err
	}
	r.Previous = previous
	if previous != q.Expect {
		return conflict
	}
	for _, d := range []string{config.StateDir, filepath.Join(q.Store, "revisions")} {
		if err := directory(d); err != nil {
			return err
		}
	}
	var checkpoint *trust.Checkpoint
	if previous != Empty {
		prev, err := readRevision(ctx, q.Store, previous)
		if err != nil {
			return err
		}
		if prev.TextDemo != q.TextDemo || prev.Checkpoint.ID != r.ID {
			return conflict
		}
		checkpoint = &prev.Checkpoint
	}
	b, err := trust.ReadBundle(q.Bundle)
	if err != nil {
		return err
	}
	info, err := os.Lstat(q.Artifacts)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return invalid
	}
	var revision string
	verified, err := config.ReviewRepository(ctx, b, trust.RepositoryReview{
		Previous: checkpoint,
		Inspect: func(ctx context.Context, layout trust.Repository) error {
			refs, err := verifyFiles(ctx, layout, q.Artifacts, q.TextDemo)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return v.Failure{Code: v.ProofMissing}
				}
				return err
			}
			revision, err = prepare(ctx, q.Store, layout, refs, q.TextDemo)
			if err != nil {
				return err
			}
			r.Objects, r.Matched = len(layout.Objects), len(layout.Assets)
			return nil
		},
	})
	if err != nil {
		return err
	}
	// Readers only follow head.json. Neither an unreferenced directory from a
	// failed attempt nor a diagnostic report changes what they see.
	observed, err := readHead(q.Store, r.ID)
	if err != nil {
		return err
	}
	if observed != q.Expect {
		return conflict
	}
	if err := verified.Current(time.Now().UTC()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if previous != revision {
		raw, err := json.Marshal(head{Schema: 1, ID: r.ID, Revision: revision})
		if err != nil {
			return err
		}
		if err := fsx.Write(filepath.Join(q.Store, "head.json"), append(raw, '\n'), 0600); err != nil {
			return err
		}
		r.Changed = true
	}
	until := verified.ValidUntil()
	r.Status, r.Code, r.ValidUntil = v.Allow, v.OK, &until
	r.Revision = revision
	r.Site = "revisions/" + revision + "/site"
	if !r.Changed {
		r.Status, r.Code = v.NoChange, v.Current
	}
	return nil
}
