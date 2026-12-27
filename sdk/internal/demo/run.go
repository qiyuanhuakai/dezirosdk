package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/testrepo"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type Report struct {
	Schema          int       `json:"schema"`
	Engine          string    `json:"engineBuild"`
	Scope           string    `json:"scope"`
	Product         string    `json:"id"`
	Target          string    `json:"target"`
	Versions        []string  `json:"versions"`
	ValidUntil      time.Time `json:"validUntil"`
	Rollback        v.Code    `json:"rollback"`
	Tamper          v.Code    `json:"tamperedArchive"`
	Staged          v.Asset   `json:"staged"`
	Cleaned         bool      `json:"temporaryFilesRemoved"`
	ProductionReady bool      `json:"productionReady"`
}

var unexpected = errors.New("unexpected result in offline demo")

// No network fallback. Even the stage operation only sees the fixed in-memory
// fixture. The generated archives contain README.txt and no executable.
type offline map[string][]byte

func (m offline) RoundTrip(r *http.Request) (*http.Response, error) {
	data, ok := m[r.URL.String()]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Request: r}, nil
}

func Run(ctx context.Context, out string) (Report, error) {
	r := Report{Schema: 1, Engine: v.Build, Scope: "offline_demo_text_only", Product: id, Target: target}
	if out == "" {
		return r, errors.New("use --out with a new directory")
	}
	out = filepath.Clean(out)
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
		return r, err
	}
	err := fsx.FreshDir(out, func(tmp string) error {
		if err := r.run(ctx, tmp); err != nil {
			return err
		}
		result, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return fsx.Write(filepath.Join(tmp, "result.json"), append(result, '\n'), 0600)
	})
	return r, err
}

func (r *Report) run(ctx context.Context, dir string) (err error) {
	now := time.Now().UTC().Truncate(time.Second)
	k, err := testrepo.New(id, []string{target}, now)
	if err != nil {
		return err
	}
	defer k.Close()
	anchor, err := k.Anchor()
	if err != nil {
		return err
	}
	policy := k.Policy()
	raw, err := json.MarshalIndent(policy, "", "  ")
	if err != nil {
		return err
	}
	rootFile, policyFile := filepath.Join(dir, "root.json"), filepath.Join(dir, "policy.json")
	if err := fsx.Write(rootFile, anchor, 0600); err != nil {
		return err
	}
	if err := fsx.Write(policyFile, append(raw, '\n'), 0600); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(dir, ".scratch-*")
	if err != nil {
		return err
	}
	defer func() {
		if cleanErr := os.RemoveAll(scratch); cleanErr != nil {
			err = errors.Join(err, cleanErr)
			r.Cleaned = false
		}
	}()
	state := filepath.Join(scratch, "state")
	cache := filepath.Join(scratch, "cache")
	if err = os.Mkdir(cache, 0700); err != nil {
		return err
	}
	var items []trust.BoundAsset
	var sample item
	var first trust.Bundle
	var last *trust.Verified
	var c trust.Config
	objects := offline{}
	for i, label := range []string{"first", "second"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		sample, err = newItem(i + 1)
		if err != nil {
			return err
		}
		if err = fsx.Write(filepath.Join(dir, "samples", sample.file.Name), sample.content, 0600); err != nil {
			return err
		}
		items = append(items, sample.bound())
		bundle, err := k.Snapshot(int64(i+1), items)
		if err != nil {
			return err
		}
		folder := filepath.Join(dir, label)
		for name, data := range map[string][]byte{"timestamp.json": bundle.Timestamp, "snapshot.json": bundle.Snapshot, "targets.json": bundle.Targets, "catalog.json": bundle.Catalog} {
			if err := fsx.Write(filepath.Join(folder, name), data, 0600); err != nil {
				return err
			}
		}
		c, err = trust.Load(rootFile, policyFile, state)
		if err != nil {
			return err
		}
		materialized, err := trust.ReadBundle(folder)
		if err != nil {
			return err
		}
		if i == 0 {
			first = materialized
		}
		last, err = c.Refresh(ctx, materialized, time.Now().UTC())
		if err != nil {
			return err
		}
		d, err := last.Discover(ctx, "0.1.0", target, false, time.Now().UTC())
		if err != nil || d.Status != v.Allow || d.Subject.Version != sample.tag {
			return unexpected
		}
		r.Versions = append(r.Versions, d.Subject.Version)
		for name, data := range map[string][]byte{
			"timestamp.json": materialized.Timestamp, fmt.Sprintf("%d.snapshot.json", i+1): materialized.Snapshot,
			fmt.Sprintf("%d.targets.json", i+1): materialized.Targets, v.Digest(materialized.Catalog) + ".catalog.json": materialized.Catalog,
		} {
			path := "updates/v2/" + id + "/" + name
			objects["https://deziro.qiyuaner.moe/"+path] = data
			if err := fsx.Write(filepath.Join(dir, "server", filepath.FromSlash(path)), data, 0600); err != nil {
				return err
			}
		}
	}
	if _, err := c.Refresh(ctx, first, time.Now().UTC()); v.CodeOf(err) != v.CatalogRollback {
		return unexpected
	}
	r.Rollback = v.CatalogRollback
	replay, err := c.RefreshSite(ctx, objects)
	if err != nil {
		return err
	}
	if replay.History() != last.History() {
		return unexpected
	}
	r.ValidUntil = replay.ValidUntil()
	url := "https://github.com/" + policy.Repo + "/releases/download/" + sample.tag + "/" + sample.file.Name
	stage := func(data []byte) error {
		s, d, err := portable.Discover(ctx, replay, "0.1.0", target, false)
		if err != nil {
			return err
		}
		if d.Status != v.Allow || s == nil || d.Subject.Asset == nil || *d.Subject.Asset != sample.file {
			return unexpected
		}
		defer s.Close()
		if err := s.Stage(ctx, update.Client{Transport: offline{url: data}}, cache); err != nil {
			return err
		}
		if _, err := s.DisplayPath(); err != nil {
			return err
		}
		return s.Close()
	}
	tampered := bytes.Clone(sample.content)
	tampered[len(tampered)/2] ^= 1
	if err := stage(tampered); v.CodeOf(err) != v.DigestMismatch {
		return unexpected
	}
	r.Tamper = v.DigestMismatch
	if err := stage(sample.content); err != nil {
		return err
	}
	r.Staged = sample.file
	if entries, err := os.ReadDir(cache); err != nil || len(entries) != 0 {
		return unexpected
	}
	r.Cleaned = true
	return ctx.Err()
}
