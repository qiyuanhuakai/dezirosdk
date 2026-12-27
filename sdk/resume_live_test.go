package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

// Explicit network diagnostic. Only the public, pinned v0.3.3 Native package
// can be requested. The temporary local catalog is a test transport fixture,
// not a DezirClip catalog. No executable is run or retained.
func TestPublicRangeDownload(t *testing.T) {
	if os.Getenv("DZ_TEST_PUBLIC_RANGE") != "dezirclip-v0.3.3" {
		t.Skip("optional live HTTPS sample")
	}
	const platform = "windows-amd64-setup"
	const offset = 1048576
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		t.Fatal(err)
	}
	a := p.Files[clipprofile.File(clip.FinalTauri, clip.MyGo, platform)]
	if !a.Valid() || a.Size != 19050825 {
		t.Fatal("unexpected release")
	}
	q, key := fixture(t)
	q.ID, q.Target, q.Current = clipprofile.ID, platform, "v0.3.2"
	r := Release{Schema: 1, ID: q.ID, Version: clip.FinalTauri, Expires: time.Now().Add(10 * time.Minute), Targets: map[string]Asset{platform: a}}
	o, err := Select(encode(t, key, r), q, time.Now())
	if err != nil || o == nil || o.File() != a {
		t.Fatal("unexpected offer", err)
	}
	var full, partial int
	type responseInfo struct {
		Host   string `json:"host"`
		Status int    `json:"status"`
		Bytes  int64  `json:"bytes"`
		Strong bool   `json:"strongTag"`
	}
	var requests []responseInfo
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	client := Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Fatal("unexpected credentials")
		}
		resp, err := transport.RoundTrip(req)
		if err != nil {
			return nil, ErrUnavailable
		}
		requests = append(requests, responseInfo{req.URL.Hostname(), resp.StatusCode, resp.ContentLength, strongTag(resp.Header) != ""})
		switch resp.StatusCode {
		case http.StatusOK:
			full++
			if full != 1 || strongTag(resp.Header) == "" || req.Header.Get("Range") != "" {
				resp.Body.Close()
				return nil, ErrUnavailable
			}
			resp.Body = struct {
				io.Reader
				io.Closer
			}{io.LimitReader(resp.Body, offset), resp.Body}
		case http.StatusPartialContent:
			partial++
			if req.Header.Get("Range") != fmt.Sprintf("bytes=%d-", offset) || req.Header.Get("If-Range") == "" {
				resp.Body.Close()
				return nil, ErrInvalid
			}
		}
		return resp, nil
	})}
	dir := t.TempDir()
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Minute)
	defer stop()
	policy := DefaultCachePolicy()
	f, err := client.StageFileWithOptions(ctx, *o, dir, StageOptions{Cache: &policy, Resume: true})
	if err != nil {
		t.Fatal(v.CodeOf(err))
	}
	defer f.Close()
	if full != 1 || partial != 1 {
		t.Fatal(full, partial)
	}
	path, err := f.DisplayPath()
	if err != nil {
		t.Fatal("missing staged file")
	}
	got, err := clip.CheckDownload(ctx, platform, path)
	if err != nil || got.Code != v.OK || !got.Signed || got.Verified == nil || *got.Verified != a {
		t.Fatal(got.Code)
	}
	if err := f.Close(); err != nil {
		t.Fatal("staging cleanup failed")
	}
	check, err := policy.Prune(ctx, dir)
	if err != nil || check != (CacheReport{}) {
		t.Fatal("partial file retained")
	}
	result := map[string]any{"scope": "single_public_asset_ephemeral_catalog", "asset": a, "offset": offset, "requests": requests,
		"minisignVerified": got.Signed, "temporaryFilesRemoved": true, "installed": false, "productionReady": false}
	if name := os.Getenv("DZ_TEST_RANGE_REPORT"); name != "" {
		out, err := os.OpenFile(name, os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
		if err != nil {
			t.Fatal("cannot create new public range report")
		}
		err = json.NewEncoder(out).Encode(result)
		if closeErr := out.Close(); err != nil || closeErr != nil {
			t.Fatal("report write failed")
		}
	}
	t.Logf("verified %s at offset %d, temporary files removed", a.Name, offset)
}
