// Package portable connects the v2 trust profile to user-initiated, read-only
// discovery and single-use manual staging. There is no installer handoff.
package portable

import (
	"context"
	"sync"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type Session struct {
	mu                       sync.Mutex
	snapshot                 *trust.Verified
	offer                    *update.Offer
	cancel                   context.CancelFunc
	staged                   *update.StagedFile
	closed, started, reading bool
}

var stale = verify.Failure{Code: verify.SessionStale}

// Discover binds the platform, channel and version to this exact snapshot.
// Close the old session whenever any of these settings changes.
func Discover(ctx context.Context, s *trust.Verified, current, target string, preview bool) (*Session, verify.Decision, error) {
	now := time.Now()
	selected, decision, err := s.Select(ctx, current, target, preview, now)
	if err != nil || decision.Status != verify.Allow {
		return nil, decision, err
	}
	offer, err := update.FromSelection(selected)
	if err != nil {
		return nil, blocked(decision, err), err
	}
	return &Session{snapshot: s, offer: offer}, decision, nil
}

func blocked(d verify.Decision, err error) verify.Decision {
	d.Status = verify.Deny
	d.Code = verify.CodeOf(err)
	return d
}

// Stage consumes this session's single attempt. Call Discover again to retry.
func (s *Session) Stage(ctx context.Context, client update.Client, cache string) error {
	return s.StageWithOptions(ctx, client, cache, update.StageOptions{})
}

// StageWithOptions consumes the same single attempt as Stage, including
// when the transfer is cancelled by an observer.
func (s *Session) StageWithOptions(ctx context.Context, client update.Client, cache string, options update.StageOptions) error {
	s.mu.Lock()
	if s.closed || s.started || s.offer == nil {
		s.mu.Unlock()
		return stale
	}
	s.started = true
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.mu.Unlock()
	defer cancel()
	if err := s.snapshot.Current(time.Now()); err != nil {
		return err
	}
	f, err := client.StageFileWithOptions(ctx, *s.offer, cache, options)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || ctx.Err() != nil {
		_ = f.Close()
		return stale
	}
	if err := s.snapshot.Current(time.Now()); err != nil {
		_ = f.Close()
		return err
	}
	s.staged = f
	return nil
}
func (s *Session) DisplayPath() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.reading || s.staged == nil {
		return "", stale
	}
	if err := s.snapshot.Current(time.Now()); err != nil {
		_ = s.staged.Close()
		s.closed = true
		return "", err
	}
	return s.staged.DisplayPath()
}
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	if s.staged != nil {
		return s.staged.Close()
	}
	return nil
}
