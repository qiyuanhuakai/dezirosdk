package portable

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

// Manual wraps the stable portable flow for an existing desktop application.
// It never schedules a check, opens URLs, executes a file or starts an install.
// A host calls Check and Download from separate user actions, reads State on
// the UI thread, and calls Close at shutdown followed by Wait off the UI loop.
type Manual struct {
	cfg     ManualConfig
	mu      sync.Mutex
	wg      sync.WaitGroup
	state   ManualState
	cancel  context.CancelFunc
	session *Session
}

type ManualConfig struct {
	ID, Current string
	// PublicOnly is explicit and cannot be combined with a signed policy.
	PublicOnly       bool
	Trust            trust.Config
	Target, CacheDir string
	Transport        http.RoundTripper
	// Notify requests a repaint after background changes. It may run on
	// a worker. Post to the UI thread and read State there. Never wait on it.
	Notify func()
}

type Step uint8

const (
	Idle Step = iota
	Checking
	UpToDate
	Notice
	Offered
	Downloading
	Verified
	Failed
	Closed
)

// ManualState is for presentation only. The session cannot be reconstructed
// from it. A Notice is never eligible for Download.
type ManualState struct {
	Step             Step
	PublicOnly       bool
	Tag, ReleasePage string
	Code             verify.Code
	Progress         update.TransferProgress
}

func NewManual(cfg ManualConfig) (*Manual, error) {
	bad := verify.Failure{Code: verify.ConfigError}
	if !verify.ValidID(cfg.ID) || !verify.ValidVersion(cfg.Current) {
		return nil, bad
	}
	p := &cfg.Trust.Policy
	if cfg.PublicOnly {
		if p.ID != "" || p.Repo != "" || p.Profile != "" || p.Key != nil || p.Targets != nil ||
			cfg.Trust.InitialRoot != nil || cfg.Trust.StateDir != "" || cfg.Target != "" || cfg.CacheDir != "" {
			return nil, bad
		}
	} else {
		if p.ID != cfg.ID || p.Profile != "portable-v1" || p.Validate() != nil ||
			!strings.HasSuffix(cfg.Target, "-portable") || !slices.Contains(p.Targets, cfg.Target) ||
			trust.ValidateAnchor(cfg.Trust.InitialRoot) != nil ||
			!filepath.IsAbs(cfg.Trust.StateDir) || !filepath.IsAbs(cfg.CacheDir) ||
			filepath.Clean(cfg.Trust.StateDir) == filepath.Clean(cfg.CacheDir) {
			return nil, bad
		}
		p.Key = slices.Clone(p.Key)
		p.Targets = slices.Clone(p.Targets)
		cfg.Trust.InitialRoot = slices.Clone(cfg.Trust.InitialRoot)
	}
	return &Manual{cfg: cfg, state: ManualState{PublicOnly: cfg.PublicOnly}}, nil
}

func (m *Manual) State() ManualState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

func (m *Manual) notify() {
	if m.cfg.Notify != nil {
		m.cfg.Notify()
	}
}

// Check discards any previous offer and temporary file. It returns false
// if another operation is still in progress or the controller is closed.
func (m *Manual) Check() bool { return m.start(Checking) }

// Download consumes a verified offer exactly once. Use Check to retry.
func (m *Manual) Download() bool { return m.start(Downloading) }

func (m *Manual) start(step Step) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.Step == Closed || m.cancel != nil ||
		step == Downloading && (m.state.Step != Offered || m.session == nil) {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	s := m.session
	m.session = nil // owned by the worker until finish
	if step == Checking {
		m.state = ManualState{PublicOnly: m.cfg.PublicOnly}
	}
	m.state.Step = step
	state := m.state
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		if step == Checking {
			if s != nil {
				_ = s.Close()
			}
			next, session, err := m.check(ctx)
			m.finish(ctx, next, session, err)
		} else {
			err := m.stage(ctx, s)
			state.Step = Verified
			m.finish(ctx, state, s, err)
		}
	}()
	return true
}

func (m *Manual) check(ctx context.Context) (ManualState, *Session, error) {
	c := m.cfg
	state := ManualState{Step: UpToDate, PublicOnly: c.PublicOnly}
	if c.PublicOnly {
		n, err := PublicLatest(ctx, c.Transport, c.ID, c.Current)
		state.Tag, state.ReleasePage = n.Tag, n.ReleasePage
		if n.Newer {
			state.Step = Notice
		}
		return state, nil, err
	}
	snapshot, err := c.Trust.RefreshSite(ctx, c.Transport)
	if err != nil {
		return state, nil, err
	}
	s, d, err := Discover(ctx, snapshot, c.Current, c.Target, false)
	if err != nil {
		return state, nil, err
	}
	if s == nil {
		if d.Code != verify.Current && d.Code != verify.WaitForStable {
			return state, nil, verify.Failure{Code: d.Code}
		}
		state.Code = d.Code
		return state, nil, nil
	}
	state.Step, state.Tag = Offered, d.Subject.Version
	state.ReleasePage = "https://github.com/" + d.Subject.Repo + "/releases/tag/" + state.Tag
	return state, s, nil
}

func (m *Manual) stage(ctx context.Context, s *Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(m.cfg.CacheDir, 0700); err != nil {
		return verify.Failure{Code: verify.StorageError}
	}
	policy := update.DefaultCachePolicy()
	opts := update.StageOptions{Cache: &policy, Resume: true, Progress: func(p update.TransferProgress) {
		m.mu.Lock()
		show := m.state.Step == Downloading && ctx.Err() == nil
		if show {
			m.state.Progress = p
		}
		m.mu.Unlock()
		if show {
			m.notify()
		}
	}}
	if err := s.StageWithOptions(ctx, update.Client{Transport: m.cfg.Transport}, m.cfg.CacheDir, opts); err != nil {
		return err
	}
	_, err := s.InspectArchive(ctx)
	return err
}

func (m *Manual) finish(ctx context.Context, next ManualState, s *Session, err error) {
	m.mu.Lock()
	closed := m.state.Step == Closed
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if !closed {
		if err != nil {
			next = ManualState{Step: Failed, Code: verify.CodeOf(err), PublicOnly: m.cfg.PublicOnly}
		} else {
			m.session = s
			s = nil
		}
		m.state = next
	}
	m.cancel = nil
	m.mu.Unlock()
	if s != nil {
		_ = s.Close()
	}
	if !closed {
		m.notify()
	}
}

// DisplayPath rechecks the live handle. The path is suitable for showing a
// folder only. Do not use it to reopen or execute the file.
func (m *Manual) DisplayPath() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.Step != Verified || m.session == nil {
		return "", stale
	}
	path, err := m.session.DisplayPath()
	if err != nil {
		_ = m.session.Close()
		m.session = nil
		m.state = ManualState{Step: Failed, Code: verify.CodeOf(err)}
	}
	return path, err
}

func (m *Manual) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *Manual) Close() error {
	m.mu.Lock()
	s := m.session
	m.session = nil
	m.state = ManualState{Step: Closed}
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
	if s != nil {
		return s.Close()
	}
	return nil
}

// Wait is for shutdown and tests. Finish issuing commands before calling it.
func (m *Manual) Wait() { m.wg.Wait() }
