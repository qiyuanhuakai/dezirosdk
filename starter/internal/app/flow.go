package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type stagedFile interface {
	DisplayPath() (string, error)
	Close() error
}

type candidate struct {
	version, page string
	v1            *update.Offer
	v2            *portable.Session
}

func (c *candidate) close() {
	if c != nil && c.v2 != nil {
		_ = c.v2.Close()
	}
}

func (c *Controller) configure() {
	m := c.model
	cfg := m.Config
	key, err := verify.PublicKey(cfg.PublicKey)
	if err != nil || cfg.Repo != "" && cfg.Repo != verify.Owner+cfg.ID || !verify.ValidID(cfg.ID) || !verify.ValidVersion(cfg.Version) || !verify.ValidTarget(c.target()) {
		return
	}
	p := verify.V1(cfg.ID, key)
	if cfg.Kind == "portable" {
		p.Profile = "portable-v1"
		p.Targets = slices.Clone(cfg.Targets)
		if p.Validate() != nil || len(p.Targets) > 0 && !slices.Contains(p.Targets, c.target()) {
			return
		}
	}
	switch cfg.UpdateProtocol {
	case "", "v1":
		if cfg.TrustRoot != nil {
			return
		}
	case "v2":
		if cfg.Kind != "portable" || trust.ValidateAnchor(cfg.TrustRoot) != nil || !slices.Contains(cfg.Targets, c.target()) {
			return
		}
		dir := m.StateDir
		if dir == "" && m.SettingsPath != "" {
			dir = filepath.Join(filepath.Dir(m.SettingsPath), "trust")
		}
		if dir == "" {
			base, err := os.UserConfigDir()
			if err != nil {
				return
			}
			dir = filepath.Join(base, cfg.ID, "trust")
		}
		c.trust = &trust.Config{InitialRoot: slices.Clone(cfg.TrustRoot), Policy: p, StateDir: dir}
	default:
		return
	}
	c.key = key
}

// A configured v2 application cannot fall back to the legacy catalog. The
// current session holds the trusted snapshot throughout a manual download.
func (c *Controller) check(ctx context.Context, preview bool) (*candidate, verify.Code, error) {
	cfg := c.model.Config
	if c.trust != nil {
		snapshot, err := c.trust.RefreshSite(ctx, c.model.Client.Transport)
		if err != nil {
			return nil, verify.CodeOf(err), err
		}
		session, d, err := portable.Discover(ctx, snapshot, cfg.Version, c.target(), preview)
		if err != nil || session == nil {
			return nil, d.Code, err
		}
		return &candidate{version: d.Subject.Version, page: "https://github.com/" + d.Subject.Repo + "/releases/tag/" + d.Subject.Version, v2: session}, d.Code, nil
	}
	req := update.Request{ID: cfg.ID, Current: cfg.Version, Target: c.target(), Preview: preview, Key: c.key}
	o, d, err := c.model.Client.CheckWithDecision(ctx, req)
	if err != nil || o == nil {
		return nil, d.Code, err
	}
	return &candidate{version: o.Version(), page: o.Page(), v1: o}, d.Code, nil
}

func (c *Controller) download(ctx context.Context, offer *candidate, gen uint64) (stagedFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := c.model.Cache
	storage := verify.Failure{Code: verify.StorageError}
	if dir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return nil, storage
		}
		dir = filepath.Join(cache, c.model.Config.ID, "updates")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, storage
	}
	policy := update.DefaultCachePolicy()
	options := update.StageOptions{Cache: &policy, Progress: func(p update.TransferProgress) { c.progress(ctx, gen, p) }}
	if offer.v2 != nil {
		if err := offer.v2.StageWithOptions(ctx, c.model.Client, dir, options); err != nil {
			return nil, err
		}
		// A signed digest alone does not identify the executable inside an
		// archive. Only v2 provides a signed revision and entry point.
		if _, err := offer.v2.InspectArchive(ctx); err != nil {
			return nil, err
		}
		return offer.v2, nil
	}
	f, err := c.model.Client.StageFileWithOptions(ctx, *offer.v1, dir, options)
	if err != nil {
		return nil, err
	}
	return f, nil
}
