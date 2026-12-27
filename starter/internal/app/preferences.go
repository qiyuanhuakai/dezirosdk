package app

import (
	"context"
	"errors"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const (
	startup        Action = "startup"
	ManualOnly     Action = "manualOnly"
	CheckAtStart   Action = "checkAtStart"
	StageAtStart   Action = "stageAtStart"
	SkipVersion    Action = "skipVersion"
	RemindLater    Action = "remindLater"
	RestoreVersion Action = "restoreVersion"
)

// The zero value never starts network work. This record is bound to one
// product. Each channel remembers only the last version the user deferred.
type UpdateSettings struct {
	Product string   `json:"product"`
	Mode    Action   `json:"mode,omitempty"`
	Stable  Deferral `json:"stable,omitzero"`
	Preview Deferral `json:"preview,omitzero"`
}

type Deferral struct {
	Version string `json:"version"`
	Until   int64  `json:"until,omitempty"`
}

func (d Deferral) valid() bool {
	if d.Version == "" {
		return d.Until == 0
	}
	return len(d.Version) <= 256 && verify.ValidTag(d.Version) && d.Until >= 0 && d.Until <= 253402300799
}
func (d Deferral) active(now time.Time) bool {
	return d.Version != "" && (d.Until == 0 || now.Unix() < d.Until)
}
func (u UpdateSettings) valid() bool {
	if u.Product == "" {
		return u == UpdateSettings{}
	}
	return verify.ValidID(u.Product) && (u.Mode == "" || u.Mode == CheckAtStart || u.Mode == StageAtStart) && u.Stable.valid() && u.Preview.valid()
}
func (u UpdateSettings) StartupMode() Action {
	if u.Mode == "" {
		return ManualOnly
	}
	return u.Mode
}
func (u UpdateSettings) deferred(preview bool) Deferral {
	if preview {
		return u.Preview
	}
	return u.Stable
}
func (c *Controller) canSave() bool {
	return c.state.Notice != "newer" && c.state.Notice != "readonly" && c.state.Notice != "foreign" && c.state.Notice != "changed"
}

// Re-check consent before each automatic operation. Manual requests still
// work if a cooperating window has a different current preference.
func (c *Controller) currentConsent() bool {
	if !c.canSave() {
		return false
	}
	disk, err := readSettings(c.model.SettingsPath)
	if err != nil || disk.Updates != c.saved.Updates || disk.Preview != c.saved.Preview {
		c.state.Notice = "changed"
		return false
	}
	return true
}

// OnLaunch is called once after native startup. Constructing a model,
// rendering a snapshot and switching tabs never implicitly check for updates.
func (c *Controller) OnLaunch(ctx context.Context) error {
	return c.Dispatch(ctx, startup)
}

// applyPreference is called under the controller mutex. A failed save can
// never switch on a new network preference. A skipped offer remains visible
// until its setting is committed.
func (c *Controller) applyPreference(s State, a Action) error {
	if !s.CanChangeUpdates {
		return ErrAction
	}
	next := s.Settings
	p := &next.Updates
	p.Product = c.model.Config.ID
	target := &p.Stable
	if s.Preview {
		target = &p.Preview
	}
	switch a {
	case ManualOnly:
		p.Mode = ""
	case CheckAtStart:
		p.Mode = CheckAtStart
	case StageAtStart:
		if !s.CanAutoStage {
			return ErrAction
		}
		p.Mode = StageAtStart
	case SkipVersion, RemindLater:
		if !s.CanDefer {
			return ErrAction
		}
		*target = Deferral{Version: s.Candidate}
		if a == RemindLater {
			target.Until = c.now().Add(24 * time.Hour).Unix()
		}
	case RestoreVersion:
		if target.Version == "" {
			return ErrAction
		}
		*target = Deferral{}
	default:
		return ErrAction
	}
	if !next.valid() {
		return ErrAction
	}
	if err := c.persist(next); err != nil {
		c.state.Notice = "saveFailed"
		if errors.Is(err, errChanged) {
			c.state.Notice = "changed"
		}
		return verify.Failure{Code: verify.StorageError}
	}
	if c.state.Notice == "saveFailed" {
		c.state.Notice = ""
	}
	c.state.Settings = next
	if a == SkipVersion || a == RemindLater || a == RestoreVersion && c.state.Phase == "deferred" {
		c.invalidate()
		if a != RestoreVersion {
			c.state.Phase = "deferred"
		}
	}
	return nil
}

// A startup check can continue as a download in the same generation. Never
// create a second task or release the cancellation handle between the two.
func (c *Controller) checked(ctx context.Context, gen uint64, automatic bool, offer *candidate, code verify.Code, err error) {
	if !automatic || err != nil || offer == nil {
		c.finish(ctx, gen, offer, nil, code, err)
		return
	}
	c.mu.Lock()
	if c.closed || c.generation != gen || ctx.Err() != nil {
		c.mu.Unlock()
		c.finish(ctx, gen, offer, nil, code, err)
		return
	}
	deferred := c.state.Updates.deferred(c.state.Preview)
	if deferred.Version == offer.version && deferred.active(c.now()) {
		c.cancel()
		c.cancel = nil
		c.state.Phase, c.state.Code = "deferred", verify.OK
		notify := c.changed()
		c.mu.Unlock()
		offer.close()
		notify()
		return
	}
	if c.state.Updates.Mode != StageAtStart || c.model.Config.Kind != "portable" || !c.currentConsent() {
		c.mu.Unlock()
		c.finish(ctx, gen, offer, nil, code, err)
		return
	}
	c.offer = offer
	c.state.Candidate = offer.version
	c.state.Phase = "downloading"
	notify := c.changed()
	c.mu.Unlock()
	notify()
	f, downloadErr := c.download(ctx, offer, gen)
	c.finish(ctx, gen, nil, f, verify.OK, downloadErr)
}
