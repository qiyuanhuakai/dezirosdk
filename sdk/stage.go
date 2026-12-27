package update

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

type cancelReader struct {
	ctx  context.Context
	body io.Reader
}

func (r cancelReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.body.Read(b)
}

// StagedFile owns a single temporary download. Its path is for display only.
// Neither a filename nor the metadata check below authorizes installation.
type StagedFile struct {
	mu        sync.Mutex
	path      string
	info      os.FileInfo
	dir       os.FileInfo
	lease     *cacheGuard
	expires   time.Time
	asset     Asset
	target    string
	closed    bool
	observing bool
}

func (s *StagedFile) same() bool {
	if s.path == "" || s.info == nil || s.dir == nil {
		return false
	}
	d, err := os.Lstat(filepath.Dir(s.path))
	if err != nil || !d.IsDir() || !os.SameFile(s.dir, d) || !s.lease.owns(filepath.Dir(s.path)) {
		return false
	}
	f, err := os.Lstat(s.path)
	return err == nil && f.Mode().IsRegular() && os.SameFile(s.info, f) && s.info.Size() == f.Size() && s.info.ModTime().Equal(f.ModTime())
}
func (s *StagedFile) DisplayPath() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.same() {
		return "", verify.Failure{Code: verify.SessionStale}
	}
	if !time.Now().Before(s.expires) {
		return "", ErrExpired
	}
	return s.path, nil
}

// Close removes only the object we staged, never a substituted file or an
// unrelated addition to the directory. Repeated close is safe.
func (s *StagedFile) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	defer s.lease.close()
	s.closed = true
	if !s.same() {
		return verify.Failure{Code: verify.SessionStale}
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.lease.unmark(filepath.Dir(s.path)); err != nil {
		return err
	}
	return os.Remove(filepath.Dir(s.path))
}

// Stage is the 0.1 compatibility API. The caller owns cleanup after success.
// New code should retain the StagedFile from StageFile and close it explicitly.
func (c Client) Stage(ctx context.Context, o Offer, cache string) (string, error) {
	f, err := c.StageFile(ctx, o, cache)
	if err != nil {
		return "", err
	}
	return f.path, nil
}

func (c Client) StageFile(ctx context.Context, o Offer, cache string) (*StagedFile, error) {
	return c.StageFileWithOptions(ctx, o, cache, StageOptions{})
}

// StageFileWithOptions checks and stages one offer. A non-nil progress
// callback does not relax any content, expiry or cancellation checks.
func (c Client) StageFileWithOptions(ctx context.Context, o Offer, cache string, options StageOptions) (*StagedFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.HasSuffix(o.target, "-managed") || strings.HasSuffix(o.target, "-deb") || strings.HasSuffix(o.target, "-rpm") {
		return nil, verify.Failure{Code: verify.ManagedInstall}
	}
	if cache == "" || strings.HasSuffix(o.target, "-mygo") || !filepath.IsLocal(o.a.Name) || !verify.ValidFile(o.a.Name) {
		return nil, ErrInvalid
	}

	if o.r.Validate() != nil || o.r.Targets[o.target] != o.a {
		return nil, ErrInvalid
	}
	if !time.Now().Before(o.r.Expires) {
		return nil, ErrExpired
	}
	base, err := filepath.Abs(cache)
	if err != nil {
		return nil, storageError()
	}
	info, err := os.Lstat(base)
	if err != nil || !info.IsDir() {
		return nil, storageError()
	}
	var lease *cacheGuard
	if options.Cache != nil {
		policy := *options.Cache
		lease, _, err = policy.acquire(ctx, base, o.a.Size)
		if err != nil {
			return nil, err
		}
		base = lease.dir
	}
	var dir, path string
	var directory, original os.FileInfo
	var file *os.File
	committed := false
	defer func() {
		if committed {
			return
		}
		if file != nil {
			_ = file.Close()
		}
		defer lease.close()
		if directory == nil {
			return
		}
		d, e := os.Lstat(dir)
		if e != nil || !d.IsDir() || !os.SameFile(d, directory) {
			return
		}
		if original != nil && sameEntry(dir, filepath.Base(path), original) {
			_ = os.Remove(path)
		}
		_ = lease.unmark(dir)
		_ = os.Remove(dir)
	}()
	dir, err = os.MkdirTemp(base, "deziro-")
	if err != nil {
		return nil, storageError()
	}
	directory, err = os.Lstat(dir)
	if err != nil || !directory.IsDir() {
		return nil, storageError()
	}
	path = filepath.Join(dir, partialName)
	file, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, storageError()
	}
	original, err = file.Stat()
	if err != nil {
		return nil, storageError()
	}
	if err = lease.mark(dir, original, o); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	var sink io.Writer = file
	if options.Progress != nil {
		initial := TransferProgress{Total: o.a.Size}
		options.Progress(initial)
		sink = &progressWriter{ctx: ctx, w: file, state: initial, report: options.Progress}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = c.transfer(ctx, o, sink, options.Resume); err != nil {
		return nil, err
	}
	if err = file.Sync(); err != nil {
		return nil, storageError()
	}
	fi, err := file.Stat()
	if err != nil {
		return nil, storageError()
	}
	if err = file.Close(); err != nil {
		return nil, storageError()
	}
	file = nil
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	dest := filepath.Join(dir, o.a.Name)
	// A path substituted during a lengthy network transfer may not become
	// the committed artifact or be removed by a later cleanup.
	if d, e := os.Lstat(dir); e != nil || !os.SameFile(directory, d) || !sameEntry(dir, partialName, original) || !lease.owns(dir) {
		return nil, verify.Failure{Code: verify.SessionStale}
	}
	if _, err = os.Lstat(dest); !os.IsNotExist(err) {
		return nil, verify.Failure{Code: verify.SessionStale}
	}
	if err = fsx.MoveNew(path, dest); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, verify.Failure{Code: verify.SessionStale}
		}
		return nil, storageError()
	}
	path = dest
	staged := &StagedFile{path: path, info: fi, dir: directory, expires: o.r.Expires, lease: lease, asset: o.a, target: o.target}
	if _, err = staged.DisplayPath(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	committed = true
	return staged, nil
}

// InspectPortable measures the original staged object again, including its
// embedded program. Only an evidence record leaves this method.
func (s *StagedFile) InspectPortable(ctx context.Context) (artifact.Evidence, error) {
	return s.ObservePortable(ctx, nil)
}

// ObservePortable reads the same measured copy as InspectPortable. The
// observer never holds a staging lock and cannot retain the read handle.
// This layer measures bytes. Use portable.Session for signed v2 bindings.
func (s *StagedFile) ObservePortable(ctx context.Context, visit func(artifact.Evidence, io.Reader) error) (artifact.Evidence, error) {
	if err := ctx.Err(); err != nil {
		return artifact.Evidence{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stale := verify.Failure{Code: verify.SessionStale}
	if s.closed || s.observing || !s.same() {
		return artifact.Evidence{}, stale
	}
	if !time.Now().Before(s.expires) {
		return artifact.Evidence{}, ErrExpired
	}
	f, err := os.Open(s.path)
	if err != nil {
		return artifact.Evidence{}, storageError()
	}
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(st, s.info) || st.Size() != s.asset.Size {
		return artifact.Evidence{}, stale
	}
	var observe func(artifact.Evidence, io.Reader) error
	if visit != nil {
		observe = func(e artifact.Evidence, r io.Reader) error {
			if err := f.Close(); err != nil {
				return storageError()
			}
			f = nil
			if !s.same() {
				return stale
			}
			if !time.Now().Before(s.expires) {
				return ErrExpired
			}
			s.observing = true
			s.mu.Unlock()
			defer func() { s.mu.Lock(); s.observing = false }()
			return visit(e, r)
		}
	}
	a, err := artifact.VisitStream(ctx, f, s.asset, s.target, observe)
	if err != nil {
		return artifact.Evidence{}, err
	}
	if s.closed || !s.same() {
		return artifact.Evidence{}, stale
	}
	if !time.Now().Before(s.expires) {
		return artifact.Evidence{}, ErrExpired
	}
	if err := ctx.Err(); err != nil {
		return artifact.Evidence{}, err
	}
	return a, nil
}
