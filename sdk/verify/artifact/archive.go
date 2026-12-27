package artifact

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const maxEntries = 4096
const maxExecutable = 256 << 20

type Evidence struct {
	Target    string       `json:"target"`
	Asset     verify.Asset `json:"asset"`
	Binary    Binary       `json:"binary"`
	Helpers   []Binary     `json:"helpers,omitempty"`
	Resources *Resources   `json:"resources,omitempty"`
	Entries   int          `json:"entries"`
}

// Resources summarizes all regular files other than the recognized
// executables. Its digest covers "deziro-resources-v1\n", then one record
// per file in UTF-8 path order: path NUL decimal-size NUL lowercase-SHA256 LF.
// Directory entries, archive order, file modes, timestamps and compression
// are not part of this comparison. The whole-archive hash still covers them.
type Resources struct {
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type scan struct {
	ctx           context.Context
	ev            Evidence
	seen          map[string]bool
	total         int64
	main          string
	helpers       map[string]bool
	resources     []string
	resourceBytes int64
}

func (s *scan) summary() *Resources {
	if len(s.resources) == 0 {
		return nil
	}
	slices.Sort(s.resources)
	h := sha256.New()
	io.WriteString(h, "deziro-resources-v1\n")
	for _, row := range s.resources {
		io.WriteString(h, row)
	}
	return &Resources{Files: len(s.resources), Bytes: s.resourceBytes, SHA256: hex.EncodeToString(h.Sum(nil))}
}

type interruptible struct {
	ctx context.Context
	r   io.Reader
}

func (r interruptible) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(buf)
}

// Measure reads one bounded, regular file. It grants no permission to install
// or later reopen that file. The archive scanner retains its own private copy.
func Measure(ctx context.Context, path string) (verify.Asset, error) {
	return measure(ctx, path, nil, nil)
}
func measure(ctx context.Context, path string, copyTo io.Writer, proof *minisignProof) (verify.Asset, error) {
	if err := ctx.Err(); err != nil {
		return verify.Asset{}, err
	}
	name := filepath.Base(path)
	if !verify.ValidFile(name) {
		return verify.Asset{}, errFormat
	}
	info, err := os.Lstat(path)
	if err != nil {
		return verify.Asset{}, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > verify.MaxFile {
		return verify.Asset{}, errFormat
	}
	f, err := os.Open(path)
	if err != nil {
		return verify.Asset{}, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return verify.Asset{}, err
	}
	if !actual.Mode().IsRegular() || !os.SameFile(info, actual) || info.Size() != actual.Size() {
		return verify.Asset{}, errFormat
	}
	return measureStream(ctx, f, name, info.Size(), copyTo, proof)
}

func measureStream(ctx context.Context, f io.Reader, name string, size int64, copyTo io.Writer, proof *minisignProof) (verify.Asset, error) {
	h := sha256.New()
	var sink io.Writer = h
	if copyTo != nil {
		sink = io.MultiWriter(copyTo, h)
	}
	source := io.LimitReader(interruptible{ctx, f}, size+1)
	if proof != nil {
		source = proof.wrap(source)
	}
	n, err := io.Copy(sink, source)
	if err != nil {
		return verify.Asset{}, err
	}
	if n != size {
		return verify.Asset{}, verify.Failure{Code: verify.SizeMismatch}
	}
	if err := ctx.Err(); err != nil {
		return verify.Asset{}, err
	}
	if proof != nil && !proof.valid() {
		return verify.Asset{}, verify.Failure{Code: verify.BadSignature}
	}
	return verify.Asset{Name: name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// Inspect hashes a private copy and examines that same object. No original
// path is re-opened to derive binary evidence.
func Inspect(ctx context.Context, path, target string) (Evidence, error) {
	if !verify.ValidTarget(target) && target != "darwin-universal-portable" || !strings.HasSuffix(target, "-portable") {
		return Evidence{}, errTarget
	}
	return inspect(ctx, path, target, "", nil)
}

// InspectNative checks an exact executable set in a MyGo full archive. It does
// not interpret the archive as a portable package or as an install permit.
func InspectNative(ctx context.Context, path, platform, entry string, helpers []string) (Evidence, error) {
	if (!verify.ValidTarget(platform+"-mygo") && platform != "darwin-universal") || !fs.ValidPath(entry) || entry == "." {
		return Evidence{}, errTarget
	}
	allowed := map[string]bool{}
	for _, name := range helpers {
		if !fs.ValidPath(name) || name == entry || allowed[name] {
			return Evidence{}, errTarget
		}
		allowed[name] = true
	}
	return inspect(ctx, path, platform+"-mygo", entry, allowed)
}
func inspect(ctx context.Context, path, target, entry string, helpers map[string]bool) (Evidence, error) {
	spool, err := fsx.Scratch()
	if err != nil {
		return Evidence{}, err
	}
	defer spool.Close()
	a, err := measure(ctx, path, spool, nil)
	if err != nil {
		return Evidence{}, err
	}
	return inspectCopy(ctx, spool, a, target, entry, helpers)
}

// InspectStream rechecks a signed portable asset without reopening its path.
// No unverified bytes reach the archive decoder. The result is a measurement
// of this read only. Consumers must never use it to authorize a future path.
func InspectStream(ctx context.Context, source io.Reader, expected verify.Asset, target string) (Evidence, error) {
	return VisitStream(ctx, source, expected, target, nil)
}

// VisitStream lets a read-only observer consume the exact private copy that
// passed InspectStream. The reader is sequential and expires at return. No
// path or seekable file is exposed. A partial read is a failed observation.
func VisitStream(ctx context.Context, source io.Reader, expected verify.Asset, target string, visit func(Evidence, io.Reader) error) (ev Evidence, err error) {
	if source == nil || !expected.Valid() || !verify.ValidTarget(target) || !strings.HasSuffix(target, "-portable") {
		return Evidence{}, errTarget
	}
	if err := ctx.Err(); err != nil {
		return Evidence{}, err
	}
	spool, err := fsx.Scratch()
	if err != nil {
		return Evidence{}, err
	}
	defer func() {
		if e := spool.Close(); err == nil && e != nil {
			ev, err = Evidence{}, e
		}
	}()
	got, err := measureStream(ctx, source, expected.Name, expected.Size, spool, nil)
	if err != nil {
		return Evidence{}, err
	}
	if got != expected {
		return Evidence{}, verify.Failure{Code: verify.DigestMismatch}
	}
	ev, err = inspectCopy(ctx, spool, got, target, "", nil)
	if err != nil || visit == nil {
		return ev, err
	}
	if err := ctx.Err(); err != nil {
		return Evidence{}, err
	}
	r := &observation{ctx: ctx, r: io.NewSectionReader(spool, 0, got.Size), left: got.Size}
	defer r.finish()
	public := ev
	public.Binary.Arch = slices.Clone(ev.Binary.Arch)
	if ev.Binary.Modified != nil {
		modified := *ev.Binary.Modified
		public.Binary.Modified = &modified
	}
	if ev.Resources != nil {
		resources := *ev.Resources
		public.Resources = &resources
	}
	if err := visit(public, r); err != nil {
		return Evidence{}, err
	}
	remaining := r.finish()
	if err := ctx.Err(); err != nil {
		return Evidence{}, err
	}
	if remaining != 0 {
		return Evidence{}, verify.Failure{Code: verify.SizeMismatch}
	}
	return ev, nil
}

type observation struct {
	mu   sync.Mutex
	ctx  context.Context
	r    io.Reader
	left int64
}

func (o *observation) Read(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.r == nil {
		return 0, os.ErrClosed
	}
	if err := o.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := o.r.Read(b)
	o.left -= int64(n)
	return n, err
}

func (o *observation) finish() int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.r = nil
	return o.left
}

func inspectCopy(ctx context.Context, spool *os.File, a verify.Asset, target, entry string, helpers map[string]bool) (Evidence, error) {
	var err error
	n := a.Size
	s := scan{ctx: ctx, ev: Evidence{Target: target, Asset: a}, seen: map[string]bool{}, main: entry, helpers: helpers}
	switch {
	case entry != "":
		err = s.tar(io.NewSectionReader(spool, 0, n))
	case strings.HasSuffix(a.Name, ".zip"):
		err = s.zip(spool, n)
	case strings.HasSuffix(a.Name, ".tar.gz"):
		err = s.tar(io.NewSectionReader(spool, 0, n))
	default:
		err = errFormat
	}
	if ctx.Err() != nil {
		return Evidence{}, ctx.Err()
	}
	if err != nil {
		return Evidence{}, err
	}
	if !s.ev.Binary.matches(target) || len(s.ev.Helpers) != len(helpers) {
		return Evidence{}, errTarget
	}
	s.ev.Resources = s.summary()
	return s.ev, nil
}

func (s *scan) zip(r io.ReaderAt, size int64) error {
	z, err := zip.NewReader(r, size)
	if err != nil || len(z.File) > maxEntries {
		return errFormat
	}
	for _, f := range z.File {
		if f.UncompressedSize64 > verify.MaxFile || f.Flags&1 != 0 {
			return errFormat
		}
		body, err := f.Open()
		if err != nil {
			return errFormat
		}
		err = s.visit(f.Name, f.Mode(), int64(f.UncompressedSize64), body)
		closeErr := body.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return errFormat
		}
	}
	return nil
}

func (s *scan) tar(r io.Reader) error {
	src := bufio.NewReader(r)
	gz, err := gzip.NewReader(src)
	if err != nil {
		return errFormat
	}
	defer gz.Close()
	gz.Multistream(false)
	// Bound metadata and padding as well as regular file data.
	bound := &io.LimitedReader{R: interruptible{s.ctx, gz}, N: verify.MaxFile + (32 << 20)}
	tr := tar.NewReader(bound)
	for {
		f, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || f.Typeflag != tar.TypeDir && f.Typeflag != tar.TypeReg && f.Typeflag != tar.TypeRegA {
			return errFormat
		}
		if err = s.visit(f.Name, f.FileInfo().Mode(), f.Size, tr); err != nil {
			return err
		}
	}
	// Consume the gzip checksum, accepting only zero padding after the end marker.
	rest, err := io.ReadAll(io.LimitReader(bound, (1<<20)+1))
	if err != nil || len(rest) > 1<<20 || bound.N == 0 {
		return errFormat
	}
	for _, v := range rest {
		if v != 0 {
			return errFormat
		}
	}
	if _, err := src.ReadByte(); err != io.EOF {
		return errFormat
	}
	return nil
}

func (s *scan) visit(raw string, mode fs.FileMode, size int64, r io.Reader) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	name := strings.TrimSuffix(strings.TrimPrefix(raw, "./"), "/")
	if raw == "./" && mode.IsDir() {
		name = "."
	}
	if len(name) > 1024 || !utf8.ValidString(name) || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || !mode.IsRegular() && !mode.IsDir() {
		return errFormat
	}
	key := strings.ToLower(name)
	s.ev.Entries++
	if s.seen[key] || s.ev.Entries > maxEntries || size < 0 || size > verify.MaxFile-s.total {
		return errFormat
	}
	s.seen[key] = true
	s.total += size
	if mode.IsDir() {
		if size != 0 {
			return errFormat
		}
		return nil
	}
	if name == "." {
		return errFormat
	}
	reader := bufio.NewReader(io.LimitReader(interruptible{s.ctx, r}, size+1))
	magic, _ := reader.Peek(4)
	kind := format(magic)
	if kind == "" {
		if strings.HasSuffix(key, ".exe") {
			return errTarget
		}
		h := sha256.New()
		n, err := io.Copy(h, reader)
		if err != nil || n != size {
			return errFormat
		}
		s.resources = append(s.resources, fmt.Sprintf("%s\x00%d\x00%x\n", name, n, h.Sum(nil)))
		s.resourceBytes += n
		return nil
	}
	helper := s.helpers[name]
	if (!helper && (s.ev.Binary.OS != "" || s.main != "" && name != s.main)) || size > maxExecutable {
		return errTarget
	}
	f, err := fsx.Scratch()
	if err != nil {
		return err
	}
	defer f.Close()
	// Record the exact executable bytes while filling our private reader.
	// Container digests alone cannot distinguish build differences from a
	// change in compression, file timestamps, or bundled documentation.
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, digest), reader)
	if err != nil || n != size {
		return errFormat
	}
	binary, err := inspectBinary(f, name, kind)
	if err != nil {
		return err
	}
	if !binary.matches(s.ev.Target) {
		return errTarget
	}
	binary.Size, binary.SHA256 = n, hex.EncodeToString(digest.Sum(nil))
	if helper {
		s.ev.Helpers = append(s.ev.Helpers, binary)
	} else {
		s.ev.Binary = binary
	}
	return nil
}
