package update

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestCheckDetailed(t *testing.T) {
	q, k := fixture(t)
	b := encode(t, k, release("v1.0.0"))
	q.Current = "1.1.0-beta.2"
	client := Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, string(b)) })}
	o, d, err := client.CheckWithDecision(t.Context(), q)
	if err != nil || o != nil || d.Code != verify.WaitForStable || d.Status != verify.NoChange || d.ValidUntil == nil {
		t.Fatal(o, d, err)
	}
	if o, err := client.Check(t.Context(), q); err != nil || o != nil {
		t.Fatal("legacy API changed", o, err)
	}
	client.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return reply(429, "") })
	if o, d, err := client.CheckWithDecision(t.Context(), q); o != nil || d.Code != verify.RateLimited || d.Status != verify.Deny || !errors.Is(err, ErrUnavailable) {
		t.Fatal(o, d, err)
	}
}

type fullDisk struct{}

func (fullDisk) Write(b []byte) (int, error) { return 0, io.ErrShortWrite }
func TestStorageError(t *testing.T) {
	q, k := fixture(t)
	o, err := Select(encode(t, k, release("v1.0.0")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, data) })}
	if err := c.fetch(t.Context(), *o, fullDisk{}); verify.CodeOf(err) != verify.StorageError {
		t.Fatal(err)
	}
	if verify.CodeOf(ErrMirror) != verify.MirrorUnavailable {
		t.Fatal("mirror failure is ambiguous")
	}
}

func TestS02PinnedReplica(t *testing.T) {
	q, k := fixture(t)
	b := encode(t, k, release("v1.0.0"))
	calls := 0
	c := Client{RawFallback: true, Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host == "deziro.qiyuaner.moe" {
			return reply(503, "")
		}
		if strings.Contains(req.URL.Path, "/main/") {
			t.Fatal("mutable fallback")
		}
		return reply(200, string(b))
	})}
	if _, err := c.Check(context.Background(), q); !errors.Is(err, ErrUnavailable) || calls != 1 {
		t.Fatal(calls, err)
	}
	c.FallbackCommit = strings.Repeat("a", 40)
	c.FallbackSHA256 = verify.Digest([]byte("unrelated"))
	if _, err := c.Check(context.Background(), q); verify.CodeOf(err) != verify.CatalogConflict || calls != 3 {
		t.Fatal(calls, err)
	}
	c.FallbackSHA256 = verify.Digest(b)
	if o, err := c.Check(context.Background(), q); err != nil || o.Version() != "v1.0.0" {
		t.Fatal(o, err)
	}
}

func TestS03StagedReplacement(t *testing.T) {
	q, k := fixture(t)
	o, err := Select(encode(t, k, release("v1.0.0")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, data) })}
	stage, err := c.StageFile(context.Background(), *o, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path, err := stage.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := stage.DisplayPath(); verify.CodeOf(err) != verify.SessionStale {
		t.Fatal("accepted replacement", err)
	}
	if err := stage.Close(); verify.CodeOf(err) != verify.SessionStale {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("deleted unrelated file", err)
	}
}
