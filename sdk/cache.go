package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// CachePolicy limits the retained download bytes in one private application
// cache. Never share this directory with an installer or a privileged process.
type CachePolicy struct {
	MaxBytes int64
	MaxAge   time.Duration
}

// DefaultCachePolicy permits one maximum-size offer. A live staging handle
// prevents another writer or sweeper from entering the same cache.
func DefaultCachePolicy() CachePolicy {
	return CachePolicy{MaxBytes: MaxFile, MaxAge: 24 * time.Hour}
}

// CacheReport includes only counts. Skipped objects require manual review.
// Unknown entries are never deleted to make room for new downloads.
type CacheReport struct {
	Removed, Retained, Skipped  int
	RemovedBytes, RetainedBytes int64
}

const cacheName = ".deziro-staging-v1"
const cacheLock = ".writer"
const receiptName = ".transfer.json"
const anchorName = ".owned"
const partialName = ".partial"
const maxTransfers = 1024

type transferRecord struct {
	Schema    int       `json:"schema"`
	Directory string    `json:"directory"`
	Created   time.Time `json:"created"`
	Expires   time.Time `json:"expires"`
	Asset     Asset     `json:"asset"`
}

type cacheGuard struct {
	dir     string
	lock    *os.File
	receipt os.FileInfo
	anchor  os.FileInfo
}

func storageError() error { return verify.Failure{Code: verify.StorageError} }
func cacheError(err error) error {
	if err == nil || verify.CodeOf(err) != verify.ConfigError {
		return err
	}
	return storageError()
}
func (g *cacheGuard) close() {
	if g != nil && g.lock != nil {
		_ = g.lock.Close()
		g.lock = nil
	}
}

func (g *cacheGuard) mark(dir string, file os.FileInfo, o Offer) error {
	if g == nil {
		return nil
	}
	folder, err := os.OpenRoot(dir)
	if err != nil {
		return storageError()
	}
	defer folder.Close()
	if err := folder.Link(partialName, anchorName); err != nil {
		return storageError()
	}
	g.anchor, err = folder.Lstat(anchorName)
	if err != nil || !g.anchor.Mode().IsRegular() || !os.SameFile(g.anchor, file) {
		g.anchor = nil
		return storageError()
	}
	meta, err := json.Marshal(transferRecord{Schema: 1, Directory: filepath.Base(dir), Created: time.Now().UTC(), Expires: o.r.Expires, Asset: o.a})
	if err != nil {
		return storageError()
	}
	f, err := folder.OpenFile(receiptName, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return storageError()
	}
	g.receipt, err = f.Stat()
	if err == nil {
		_, err = f.Write(meta)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err != nil || e != nil {
		return storageError()
	}
	return nil
}

func sameEntry(dir, name string, expected os.FileInfo) bool {
	current, err := os.Lstat(filepath.Join(dir, name))
	return err == nil && current.Mode().IsRegular() && expected != nil && os.SameFile(current, expected)
}

func (g *cacheGuard) owns(dir string) bool {
	return g == nil || sameEntry(dir, anchorName, g.anchor) && sameEntry(dir, receiptName, g.receipt)
}

func (g *cacheGuard) unmark(dir string) error {
	if g == nil {
		return nil
	}
	for _, p := range []struct {
		name string
		info os.FileInfo
	}{{anchorName, g.anchor}, {receiptName, g.receipt}} {
		if p.info == nil {
			continue
		}
		if !sameEntry(dir, p.name, p.info) {
			return verify.Failure{Code: verify.SessionStale}
		}
		if e := os.Remove(filepath.Join(dir, p.name)); e != nil {
			return storageError()
		}
	}
	return nil
}

// Prune inspects only directories created with this cache policy. Older
// caller-owned files, settings and trust history are outside this namespace.
func (p CachePolicy) Prune(ctx context.Context, cache string) (CacheReport, error) {
	g, r, err := p.acquire(ctx, cache, 0)
	g.close()
	return r, err
}

func (p CachePolicy) acquire(ctx context.Context, base string, need int64) (g *cacheGuard, report CacheReport, err error) {
	if err := ctx.Err(); err != nil {
		return nil, report, err
	}
	if p.MaxBytes <= 0 || p.MaxAge <= 0 || base == "" || need < 0 {
		return nil, report, ErrInvalid
	}
	if need > p.MaxBytes {
		return nil, report, verify.Failure{Code: verify.CacheFull}
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return nil, report, storageError()
	}
	info, err := os.Lstat(base)
	if err != nil || !info.IsDir() {
		return nil, report, storageError()
	}
	dir := filepath.Join(base, cacheName)
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return nil, report, storageError()
	}
	info, err = os.Lstat(dir)
	if err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, report, storageError()
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, report, storageError()
	}
	defer root.Close()
	if current, e := root.Stat("."); e != nil || !os.SameFile(info, current) {
		return nil, report, storageError()
	}
	if st, e := root.Lstat(cacheLock); e == nil && (!st.Mode().IsRegular() || st.Size() != 0) || e != nil && !os.IsNotExist(e) {
		return nil, report, storageError()
	}
	file, err := root.OpenFile(cacheLock, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, report, storageError()
	}
	lease := &cacheGuard{dir: dir, lock: file}
	defer func() {
		if err != nil {
			lease.close()
		}
	}()
	if err = lockCacheFile(file); err != nil {
		return nil, report, cacheError(err)
	}
	actual, e := file.Stat()
	stored, ferr := root.Lstat(cacheLock)
	if e != nil || ferr != nil || !stored.Mode().IsRegular() || !os.SameFile(stored, actual) || actual.Size() != 0 {
		return nil, report, storageError()
	}
	report, err = p.scan(ctx, root, time.Now())
	if err != nil {
		return nil, report, cacheError(err)
	}
	if need > 0 && (report.RetainedBytes > p.MaxBytes-need || report.Retained+report.Skipped >= maxTransfers) {
		return nil, report, verify.Failure{Code: verify.CacheFull}
	}
	return lease, report, nil
}

func names(root *os.Root, limit int) ([]string, error) {
	f, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	items, err := f.Readdirnames(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(items) > limit {
		return nil, verify.Failure{Code: verify.CacheFull}
	}
	return items, nil
}
func (p CachePolicy) scan(ctx context.Context, root *os.Root, now time.Time) (CacheReport, error) {
	var r CacheReport
	entries, err := names(root, maxTransfers+1)
	if err != nil {
		return r, err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if entry == cacheLock {
			continue
		}
		removed, size, known, err := p.inspect(ctx, root, entry, now)
		if err != nil {
			return r, err
		}
		if !known {
			r.Skipped++
			// Even when ownership cannot be established, count any identifiable
			// reserved bytes. A substituted file is not ours to unlink.
			r.RetainedBytes += size
		} else if removed {
			r.Removed++
			r.RemovedBytes += size
		} else {
			r.Retained++
			r.RetainedBytes += size
		}
	}
	return r, nil
}

// A trusted application owns the parent. We still require an exact layout,
// a bounded receipt and a hard-link witness of the original data object. A
// file at a reused path (even with matching bytes) is never enough.
func (p CachePolicy) inspect(ctx context.Context, parent *os.Root, entry string, now time.Time) (removed bool, size int64, known bool, err error) {
	if !strings.HasPrefix(entry, "deziro-") || len(entry) > 32 {
		return
	}
	info, e := parent.Lstat(entry)
	if e != nil || !info.IsDir() {
		return
	}
	root, e := parent.OpenRoot(entry)
	if e != nil {
		return
	}
	defer func() {
		if root != nil {
			_ = root.Close()
		}
	}()
	if dir, e := root.Stat("."); e != nil || !os.SameFile(info, dir) {
		return
	}
	anchor, e := root.Lstat(anchorName)
	if e != nil || !anchor.Mode().IsRegular() || anchor.Size() > MaxFile {
		return
	}
	size = anchor.Size()
	entries, e := names(root, 3)
	if e != nil || len(entries) != 3 {
		return
	}
	rec, e := readTransfer(root)
	if e != nil || rec.Schema != 1 || rec.Directory != entry || !rec.Asset.Valid() || rec.Created.IsZero() || rec.Created.After(now) || rec.Expires.IsZero() {
		return
	}
	item := partialName
	if _, e := root.Lstat(item); os.IsNotExist(e) {
		item = rec.Asset.Name
	}
	data, e := root.Lstat(item)
	if e != nil || !data.Mode().IsRegular() || !os.SameFile(anchor, data) || size > rec.Asset.Size {
		return
	}
	if now.Before(rec.Created.Add(p.MaxAge)) && now.Before(rec.Expires) {
		return false, size, true, nil
	}
	if item != partialName {
		if size != rec.Asset.Size {
			return
		}
		file, e := root.Open(item)
		if e != nil {
			return
		}
		st, e := file.Stat()
		if e != nil || !os.SameFile(st, data) {
			file.Close()
			return
		}
		digest := sha256.New()
		n, e := io.Copy(digest, io.LimitReader(cancelReader{ctx, file}, size+1))
		file.Close()
		if ctx.Err() != nil {
			return false, size, false, ctx.Err()
		}
		if e != nil || n != size || hex.EncodeToString(digest.Sum(nil)) != rec.Asset.SHA256 {
			return
		}
	}
	if e := ctx.Err(); e != nil {
		return false, size, false, e
	}
	current, e := root.Lstat(item)
	if e != nil || !os.SameFile(current, data) || current.Size() != size || !current.ModTime().Equal(data.ModTime()) {
		return
	}
	if e := root.Remove(item); e != nil {
		return false, size, false, e
	}
	if e := root.Remove(anchorName); e != nil {
		return false, size, false, e
	}
	if e := root.Remove(receiptName); e != nil {
		return false, size, false, e
	}
	e = root.Close()
	root = nil
	if e != nil {
		return false, size, false, e
	}
	current, e = parent.Lstat(entry)
	if e != nil || !os.SameFile(info, current) {
		return false, size, false, storageError()
	}
	if e := parent.Remove(entry); e != nil {
		return false, size, false, e
	}
	return true, size, true, nil
}

func readTransfer(root *os.Root) (transferRecord, error) {
	var rec transferRecord
	st, err := root.Lstat(receiptName)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 2048 {
		return rec, ErrInvalid
	}
	f, err := root.Open(receiptName)
	if err != nil {
		return rec, err
	}
	defer f.Close()
	if actual, e := f.Stat(); e != nil || !os.SameFile(st, actual) {
		return rec, ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(f, 2049))
	if err != nil || int64(len(b)) != st.Size() || safejson.Decode(b, &rec) != nil {
		return rec, ErrInvalid
	}
	return rec, nil
}
