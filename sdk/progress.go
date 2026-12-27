package update

import (
	"context"
	"io"
	"time"
)

// TransferProgress is a display-only count, never a verification result.
// Total is taken from signed metadata, not the server's Content-Length.
type TransferProgress struct {
	Written, Total int64
}

// StageOptions applies only to one manual download. Progress runs on the
// transfer goroutine without any session lock. It should return promptly.
// The final digest and snapshot may still fail after all bytes have arrived.
type StageOptions struct {
	Progress func(TransferProgress)
	// Cache enables an isolated, bounded cache. Nil keeps the caller-owned
	// temporary directory behavior of StageFile.
	Cache *CachePolicy
	// Resume permits up to two conditional range requests for the same
	// GitHub attachment within this transfer. No partial file survives a
	// failed or cancelled session. Mirrors keep their full-file contract.
	Resume bool
}

type progressWriter struct {
	ctx    context.Context
	w      io.Writer
	state  TransferProgress
	next   time.Time
	report func(TransferProgress)
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	if err != nil || n != len(p) || n == 0 || w.ctx.Err() != nil {
		return n, err
	}
	// fetch reads at most one extra byte to detect oversized responses.
	// Never render an impossible byte count for those.
	if int64(n) > w.state.Total-w.state.Written {
		return n, err
	}
	w.state.Written += int64(n)
	now := time.Now()
	if w.state.Written == w.state.Total || !now.Before(w.next) {
		w.next = now.Add(100 * time.Millisecond)
		w.report(w.state)
	}
	return n, err
}
