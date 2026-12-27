// Package app owns settings, updates and lifecycle without a UI dependency.
package app

import (
	"context"
	"crypto/ed25519"
	"errors"
	"runtime"
	"sync"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type Config struct {
	Repo, InstallID                                            string
	ID, Name, Version, Kind, PublicKey, Preset, UpdateProtocol string
	TrustRoot                                                  []byte
	Capabilities                                               []string
	Targets                                                    []string
}

type Model struct {
	Config                        Config
	Client                        update.Client
	SettingsPath, Cache, StateDir string
}

type Action string

const (
	Check    Action = "check"
	Download Action = "download"
	Cancel   Action = "cancel"
	Stable   Action = "stable"
	Preview  Action = "preview"
	Light    Action = "light"
	Dark     Action = "dark"
	System   Action = "system"
	Chinese  Action = "zh-CN"
	English  Action = "en"
)

var ErrAction = errors.New("action unavailable")

// State contains display values only. Update offers, private paths, cancellation
// and staging handles remain inside the controller.
type State struct {
	Settings
	Phase                                                   string
	Code                                                    verify.Code
	Notice                                                  string
	Candidate                                               string
	Transfer                                                update.TransferProgress
	CanCheck, CanDownload, CanCancel, CanInstall, CanReveal bool
	CanChangeUpdates, CanAutoStage, CanDefer                bool
	Deferred                                                Deferral
	Revision                                                uint64
}
type Controller struct {
	mu          sync.Mutex
	model       Model
	key         ed25519.PublicKey
	state       State
	trust       *trust.Config
	offer       *candidate
	staged      stagedFile
	generation  uint64
	cancel      context.CancelFunc
	closed      bool
	launched    bool
	saved       Settings
	now         func() time.Time
	next        uint64
	subscribers map[uint64]func()
	workers     sync.WaitGroup
}

func (m Model) Start() *Controller {
	settings, notice := loadSettings(m.SettingsPath)
	saved := settings
	if settings.Updates.Product != "" && settings.Updates.Product != m.Config.ID {
		settings, notice = Defaults(), "foreign"
	}
	if settings.Updates.Mode == StageAtStart && m.Config.Kind != "portable" {
		settings.Updates.Mode = ""
	}
	c := &Controller{model: m, state: State{Settings: settings, Notice: notice}, subscribers: map[uint64]func(){}, now: time.Now}
	c.configure()
	c.saved = saved
	c.idle()
	return c
}
func (c *Controller) target() string {
	return runtime.GOOS + "-" + runtime.GOARCH + "-" + c.model.Config.Kind
}
func (c *Controller) idle() {
	c.state.Phase, c.state.Code = "ready", verify.OK
	if c.key == nil {
		c.state.Phase = "development"
		if c.model.Config.PublicKey != "" || c.model.Config.UpdateProtocol == "v2" || c.model.Config.TrustRoot != nil {
			c.state.Code = verify.ConfigError
		}
	}
}
func (c *Controller) snapshot() State {
	s := c.state
	busy := c.cancel != nil
	s.CanCheck = !c.closed && !busy && len(c.key) > 0
	s.CanCancel = !c.closed && busy
	s.CanDownload = s.CanCheck && c.offer != nil && c.model.Config.Kind == "portable"
	s.CanReveal = !c.closed && c.staged != nil
	s.CanInstall = false
	s.CanChangeUpdates = s.CanCheck && c.model.SettingsPath != "" && c.canSave()
	s.CanAutoStage = s.CanChangeUpdates && c.model.Config.Kind == "portable"
	s.CanDefer = s.CanChangeUpdates && s.Updates.Mode != "" && (c.offer != nil || c.staged != nil) && len(s.Candidate) <= 256 && verify.ValidTag(s.Candidate)
	if d := s.Updates.deferred(s.Preview); d.active(c.now()) {
		s.Deferred = d
	}
	return s
}
func (c *Controller) Snapshot() State { c.mu.Lock(); defer c.mu.Unlock(); return c.snapshot() }

// Subscribe notifies listeners after releasing the mutex. Listeners read the
// latest snapshot on their own UI thread, avoiding out-of-order state writes.
func (c *Controller) Subscribe(fn func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fn == nil || c.closed {
		return func() {}
	}
	c.next++
	token := c.next
	c.subscribers[token] = fn
	return func() { c.mu.Lock(); delete(c.subscribers, token); c.mu.Unlock() }
}
func (c *Controller) changed() func() {
	c.state.Revision++
	copy := make([]func(), 0, len(c.subscribers))
	for _, cb := range c.subscribers {
		copy = append(copy, cb)
	}
	return func() {
		for _, cb := range copy {
			cb()
		}
	}
}
func (c *Controller) invalidate() {
	c.generation++
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.offer.close()
	c.offer = nil
	c.state.Candidate = ""
	c.state.Transfer = update.TransferProgress{}
	if c.staged != nil {
		_ = c.staged.Close()
		c.staged = nil
	}
	c.idle()
}
func (c *Controller) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	c.invalidate()
	c.state.Phase = "closed"
	c.subscribers = nil
}

// Drain is called after the native event loop has returned, never from a UI
// callback. It lets canceled file operations remove their temporary objects.
func (c *Controller) Drain() { c.Close(); c.workers.Wait() }

func (c *Controller) Dispatch(ctx context.Context, a Action) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrAction
	}
	s := c.snapshot()
	var task func()
	automatic := a == startup
	if automatic {
		if c.launched {
			c.mu.Unlock()
			return nil
		}
		c.launched = true
		if !s.CanChangeUpdates || c.generation != 0 || s.Updates.Mode == "" {
			c.mu.Unlock()
			return nil
		}
		if !c.currentConsent() {
			notify := c.changed()
			c.mu.Unlock()
			notify()
			return nil
		}
		a = Check
	}
	switch a {
	case Check, Download:
		if (a == Check && !s.CanCheck) || (a == Download && !s.CanDownload) {
			c.mu.Unlock()
			return ErrAction
		}
		c.generation++
		gen := c.generation
		taskCtx, cancel := context.WithCancel(ctx)
		c.cancel = cancel
		c.state.Code = verify.OK
		if a == Check {
			if c.staged != nil {
				_ = c.staged.Close()
				c.staged = nil
			}
			c.offer.close()
			c.offer = nil
			c.state.Candidate = ""
			c.state.Phase = "checking"
			task = func() {
				offer, code, err := c.check(taskCtx, s.Preview)
				c.checked(taskCtx, gen, automatic, offer, code, err)
			}
		} else {
			c.state.Phase = "downloading"
			candidate := c.offer
			task = func() {
				f, err := c.download(taskCtx, candidate, gen)
				c.finish(taskCtx, gen, nil, f, verify.OK, err)
			}
		}
	case Cancel:
		if !s.CanCancel {
			c.mu.Unlock()
			return ErrAction
		}
		c.invalidate()
		c.state.Code = verify.Cancelled
	case ManualOnly, CheckAtStart, StageAtStart, SkipVersion, RemindLater, RestoreVersion:
		if err := c.applyPreference(s, a); err != nil {
			if errors.Is(err, ErrAction) {
				c.mu.Unlock()
				return err
			}
			notify := c.changed()
			c.mu.Unlock()
			notify()
			return err
		}
	case Stable, Preview, Light, Dark, System, English, Chinese:
		prefs := s.Settings
		switch a {
		case Stable, Preview:
			prefs.Preview = a == Preview
		case English, Chinese:
			prefs.Language = string(a)
		default:
			prefs.Theme = string(a)
		}
		if prefs == s.Settings {
			c.mu.Unlock()
			return nil
		}
		if prefs.Preview != s.Preview {
			c.invalidate()
		}
		c.state.Settings = prefs
		if c.canSave() {
			if err := c.persist(prefs); errors.Is(err, errChanged) {
				c.state.Notice = "changed"
			} else if err != nil {
				c.state.Notice = "readonly"
			}
		}
	default:
		c.mu.Unlock()
		return ErrAction
	}
	notify := c.changed()
	if task != nil {
		c.workers.Add(1)
	}
	c.mu.Unlock()
	notify()
	if task != nil {
		go func() { defer c.workers.Done(); task() }()
	}
	return nil
}

// Report only the active transfer. A late update must not repopulate an
// already cancelled task or reset a task in another channel.
func (c *Controller) progress(ctx context.Context, gen uint64, p update.TransferProgress) {
	c.mu.Lock()
	prev := c.state.Transfer
	if c.closed || ctx.Err() != nil || gen != c.generation || c.cancel == nil || c.state.Phase != "downloading" ||
		p.Total <= 0 || p.Total > update.MaxFile || p.Written < prev.Written || p.Written > p.Total || p == prev || prev.Total != 0 && prev.Total != p.Total {
		c.mu.Unlock()
		return
	}
	c.state.Transfer = p
	notify := c.changed()
	c.mu.Unlock()
	notify()
}

func (c *Controller) finish(ctx context.Context, gen uint64, offer *candidate, f stagedFile, code verify.Code, err error) {
	c.mu.Lock()
	if c.closed || c.generation != gen {
		c.mu.Unlock()
		offer.close()
		if f != nil {
			_ = f.Close()
		}
		return
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	c.cancel()
	c.cancel = nil
	c.state.Transfer = update.TransferProgress{}
	switch {
	case err != nil:
		offer.close()
		c.offer.close()
		if f != nil {
			_ = f.Close()
		}
		c.offer = nil
		c.state.Candidate = ""
		c.state.Phase, c.state.Code = "result", verify.CodeOf(err)
	case f != nil:
		c.staged = f
		c.offer = nil
		c.state.Phase, c.state.Code = "staged", verify.OK
	case offer != nil:
		c.offer = offer
		c.state.Candidate = offer.version
		c.state.Phase, c.state.Code = "available", verify.OK
	default:
		c.state.Phase, c.state.Code = "result", code
	}
	notify := c.changed()
	c.mu.Unlock()
	notify()
}
func (c *Controller) DisplayPath() (string, error) {
	c.mu.Lock()
	if c.staged == nil || c.closed {
		c.mu.Unlock()
		return "", ErrAction
	}
	path, err := c.staged.DisplayPath()
	if err == nil {
		c.mu.Unlock()
		return path, nil
	}
	c.invalidate()
	c.state.Phase, c.state.Code = "result", verify.CodeOf(err)
	notify := c.changed()
	c.mu.Unlock()
	notify()
	return "", err
}
func (c *Controller) ReleaseURL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.offer == nil || c.closed {
		return ""
	}
	return c.offer.page
}
