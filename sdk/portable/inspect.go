package portable

import (
	"context"
	"io"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

// InspectArchive verifies this session's exact staged object and the signed
// v2 binding. A failed inspection ends the session. The returned evidence
// supports a diagnosis, never an install or a subsequent open by filename.
func (s *Session) InspectArchive(ctx context.Context) (artifact.Evidence, error) {
	return s.inspect(ctx, nil)
}

// ObserveArchive consumes this session for read-only processing, even if
// the observer fails. Only bytes checked against the signed build binding
// reach it. The reader cannot outlive the callback. The returned evidence
// is valid only after a complete read and another snapshot freshness check.
// This confers no permission to install or execute the archive.
func (s *Session) ObserveArchive(ctx context.Context, visit func(context.Context, io.Reader) error) (artifact.Evidence, error) {
	if visit == nil {
		return artifact.Evidence{}, v.Failure{Code: v.InvalidSchema}
	}
	return s.inspect(ctx, visit)
}

func (s *Session) inspect(ctx context.Context, visit func(context.Context, io.Reader) error) (artifact.Evidence, error) {
	s.mu.Lock()
	if s.closed || s.reading || s.staged == nil || s.offer == nil {
		s.mu.Unlock()
		return artifact.Evidence{}, stale
	}
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.reading = true
	file := s.staged
	offer := s.offer
	s.mu.Unlock()
	defer cancel()
	// Close after the callback even on panic. Successful decisions are
	// finalized under the session lock before any other reader can enter.
	if visit != nil {
		defer s.Close()
	}

	var measured artifact.Evidence
	binding, err := s.snapshot.Bound(offer.Version(), offer.Target(), time.Now())
	if err == nil && binding.Asset != offer.File() {
		err = stale
	}
	if err == nil && visit != nil {
		measured, err = file.ObservePortable(ctx, func(e artifact.Evidence, r io.Reader) error {
			if err := matches(e, binding); err != nil {
				return err
			}
			if err := s.snapshot.Current(time.Now()); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			return visit(ctx, r)
		})
	} else if err == nil {
		measured, err = file.InspectPortable(ctx)
		if err == nil {
			err = matches(measured, binding)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.reading = false
	if s.closed {
		return artifact.Evidence{}, stale
	}
	if err == nil {
		err = s.snapshot.Current(time.Now())
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		_, err = file.DisplayPath()
	}
	if err != nil {
		s.closed = true
		_ = file.Close()
		return artifact.Evidence{}, err
	}
	if visit != nil {
		s.closed = true
		if err := file.Close(); err != nil {
			return artifact.Evidence{}, err
		}
	}
	return measured, nil
}

func matches(a artifact.Evidence, expected trust.BoundAsset) error {
	id := expected.Binding
	if a.Target != id.Target || a.Asset != expected.Asset {
		return v.Failure{Code: v.TargetMismatch}
	}
	return a.Binary.CheckPortableBuild(id.ID, id.Version, id.Revision, id.Entry, "")
}
