package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const entity = `"build-88"`

func resumeOffer(t *testing.T) Offer {
	t.Helper()
	q, key := fixture(t)
	o, err := Select(encode(t, key, release("v1.0.0")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return *o
}

type failedReader struct{}

func (failedReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

type partBody struct {
	io.Reader
	closed bool
}

func (b *partBody) Close() error { b.closed = true; return nil }

func segment(from, to int) *http.Response {
	head := http.Header{}
	head.Set("ETag", entity)
	status := 200
	if from > 0 {
		status = 206
		head.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(data)-1, len(data)))
	}
	var r io.Reader = strings.NewReader(data[from:to])
	if to < len(data) {
		r = io.MultiReader(r, failedReader{})
	}
	return &http.Response{StatusCode: status, Header: head, Body: &partBody{Reader: r}, ContentLength: int64(len(data) - from)}
}

func TestResumeWithinTransfer(t *testing.T) {
	o := resumeOffer(t)
	dir := t.TempDir()
	const tokenURL = "https://release-assets.githubusercontent.com/repo/x?sig=temporary"
	var calls int
	var deadline time.Time
	var bodies []*partBody
	c := Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		until, ok := req.Context().Deadline()
		if !ok || !deadline.IsZero() && !deadline.Equal(until) {
			t.Fatal("deadline changed")
		}
		deadline = until
		if req.Header.Get("Accept-Encoding") != "identity" || req.Header.Get("Referer") != "" {
			t.Fatal("unexpected headers")
		}
		if calls == 1 {
			if req.URL.String() != o.URL() {
				t.Fatal("wrong offer")
			}
			resp, _ := reply(302, "")
			resp.Header.Set("Location", tokenURL)
			return resp, nil
		}
		if req.URL.String() != tokenURL || calls > 4 {
			t.Fatal("unexpected request")
		}
		if len(bodies) > 0 && !bodies[len(bodies)-1].closed {
			t.Fatal("previous body still open")
		}
		from, to := []int{0, 3, 8}[calls-2], []int{3, 8, len(data)}[calls-2]
		wantRange, wantTag := "", ""
		if from > 0 {
			wantRange = fmt.Sprintf("bytes=%d-", from)
			wantTag = entity
		}
		if req.Header.Get("Range") != wantRange || req.Header.Get("If-Range") != wantTag {
			t.Fatal("wrong offset or validator")
		}
		resp := segment(from, to)
		bodies = append(bodies, resp.Body.(*partBody))
		return resp, nil
	})}
	var seen []int64
	policy := DefaultCachePolicy()
	policy.MaxBytes = int64(len(data))
	f, err := c.StageFileWithOptions(t.Context(), o, dir, StageOptions{Cache: &policy, Resume: true, Progress: func(p TransferProgress) {
		if p.Total != int64(len(data)) || len(seen) > 0 && p.Written <= seen[len(seen)-1] {
			t.Fatal("non-monotonic", seen, p)
		}
		seen = append(seen, p.Written)
	}})
	if err != nil || calls != 4 || seen[0] != 0 || seen[len(seen)-1] != int64(len(data)) {
		t.Fatal(err, calls, seen)
	}
	defer f.Close()
	if !bodies[2].closed {
		t.Fatal("leaked response")
	}
	path, err := f.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != data {
		t.Fatal("wrong file", err)
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(path), receiptName))
	if err != nil || strings.Contains(string(b), "temporary") || strings.Contains(string(b), "build-88") {
		t.Fatal("transport data in cache receipt", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	report, err := policy.Prune(t.Context(), dir)
	if err != nil || report != (CacheReport{}) {
		t.Fatal(report, err)
	}
}

func TestResumeRejectsInconsistentResponses(t *testing.T) {
	o := resumeOffer(t)
	const split = 3
	for _, tc := range []struct {
		name   string
		change func(*http.Response)
		code   v.Code
	}{
		{"ignored-range", func(r *http.Response) { r.StatusCode = 200 }, v.SourceUnavailable},
		{"unsatisfiable", func(r *http.Response) { r.StatusCode = 416 }, v.SourceUnavailable},
		{"rate-limited", func(r *http.Response) { r.StatusCode = 429 }, v.RateLimited},
		{"redirect", func(r *http.Response) {
			r.StatusCode = 302
			r.Header.Set("Location", "https://objects.githubusercontent.com/other?secret=333")
		}, v.InvalidSchema},
		{"no-validator", func(r *http.Response) { r.Header.Del("ETag") }, v.TargetMismatch},
		{"other-tag", func(r *http.Response) { r.Header.Set("ETag", `"diff"`) }, v.TargetMismatch},
		{"weak-tag", func(r *http.Response) { r.Header.Set("ETag", "W/"+entity) }, v.TargetMismatch},
		{"two-tags", func(r *http.Response) { r.Header.Add("ETag", entity) }, v.TargetMismatch},
		{"no-range", func(r *http.Response) { r.Header.Del("Content-Range") }, v.SizeMismatch},
		{"wrong-total", func(r *http.Response) { r.Header.Set("Content-Range", "bytes 3-13/15") }, v.SizeMismatch},
		{"wrong-start", func(r *http.Response) { r.Header.Set("Content-Range", "bytes 2-13/14") }, v.SizeMismatch},
		{"wrong-end", func(r *http.Response) { r.Header.Set("Content-Range", "bytes 3-12/14") }, v.SizeMismatch},
		{"two-ranges", func(r *http.Response) { r.Header.Add("Content-Range", r.Header.Get("Content-Range")) }, v.SizeMismatch},
		{"length", func(r *http.Response) { r.ContentLength++ }, v.SizeMismatch},
		{"multipart", func(r *http.Response) { r.Header.Set("Content-Type", "multipart/byteranges; boundary=b") }, v.InvalidSchema},
		{"gzip", func(r *http.Response) { r.Header.Set("Content-Encoding", "gzip") }, v.InvalidSchema},
		{"decoded", func(r *http.Response) { r.Uncompressed = true }, v.InvalidSchema},
		{"excess", func(r *http.Response) {
			r.ContentLength = -1
			r.Body = io.NopCloser(strings.NewReader(data[split:] + "!"))
		}, v.SizeMismatch},
		{"modified", func(r *http.Response) { r.Body = io.NopCloser(strings.NewReader("!" + data[split+1:])) }, v.DigestMismatch},
		{"no-progress", func(r *http.Response) { r.Body = io.NopCloser(failedReader{}) }, v.SourceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			dir := t.TempDir()
			c := Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return segment(0, split), nil
				}
				if calls != 2 {
					t.Fatal("unexpected retry")
				}
				r := segment(split, len(data))
				tc.change(r)
				return r, nil
			})}
			f, err := c.StageFileWithOptions(t.Context(), o, dir, StageOptions{Resume: true})
			if f != nil || calls != 2 || v.CodeOf(err) != tc.code || strings.Contains(err.Error(), "secret") {
				t.Fatal(calls, err)
			}
			if names, err := os.ReadDir(dir); err != nil || len(names) > 0 {
				t.Fatal("partial file leaked", names, err)
			}
		})
	}
}

func TestResumeBoundaries(t *testing.T) {
	o := resumeOffer(t)
	for _, tc := range []struct {
		name string
		hit  int
		want v.Code
	}{
		{"default", 1, v.SourceUnavailable}, {"limit", 3, v.SourceUnavailable}, {"weak", 1, v.SourceUnavailable},
		{"cancel", 1, v.Cancelled}, {"disk", 1, v.StorageError}, {"bad-initial", 1, v.InvalidSchema},
		{"full-without-tag", 1, v.OK}, {"transport", 2, v.SourceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			c := Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				if tc.name == "transport" && calls == 2 {
					return nil, errors.New("temporary secret")
				}
				r := segment(calls-1, calls)
				switch tc.name {
				case "full-without-tag":
					r = segment(0, len(data))
					r.Header.Del("ETag")
				case "weak":
					r.Header.Set("ETag", "W/"+entity)
				case "bad-initial":
					r.Header.Set("Content-Range", "bytes 0-1/2")
				}
				return r, nil
			})}
			var err error
			if tc.name == "disk" {
				err = c.transfer(ctx, o, fullDisk{}, true)
			} else {
				var f *StagedFile
				f, err = c.StageFileWithOptions(ctx, o, t.TempDir(), StageOptions{Resume: tc.name != "default", Progress: func(p TransferProgress) {
					if tc.name == "cancel" && p.Written > 0 {
						cancel()
					}
				}})
				if f != nil {
					defer f.Close()
				}
			}
			if calls != tc.hit || v.CodeOf(err) != tc.want || err != nil && strings.Contains(err.Error(), "secret") {
				t.Fatal(calls, err)
			}
		})
	}
	for _, tag := range []string{"", "*", "Wed, 21 Oct 2015 07:28:00 GMT", "weak", "W/" + entity, `"abc","xyz"`, `"a b"`, "\"a\nb\"", "\"" + strings.Repeat("a", 256) + "\""} {
		header := http.Header{}
		header.Set("ETag", tag)
		if strongTag(header) != "" {
			t.Fatalf("unsafe validator %q", tag)
		}
	}
}
