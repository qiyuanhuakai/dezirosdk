package trust_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/trial"
	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type stageBody []byte

func (b stageBody) RoundTrip(q *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(b)), Body: io.NopCloser(bytes.NewReader(b)), Request: q}, nil
}

// Reuse the actual tagged binary assembled by TestRehearsalTaggedBinary.
func checkStagedBinary(t *testing.T, q rehearsal.Request, revision string) {
	const target = "windows-amd64-portable"
	raw, err := os.ReadFile(filepath.Join(q.Artifacts, "v1.0.0", "demo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"valid", "contents", "substitution", "revision", "cancel",
		"observe", "short", "close", "cancel-read", "reject", "bad-history", "observe-revision", "observe-contents", "panic"} {
		t.Run(mode, func(t *testing.T) {
			rev := revision
			if mode == "revision" || mode == "observe-revision" {
				rev = strings.Repeat("2", 40)
			}
			c, b := trust.TaggedFixture(t, raw, rev)
			snap, err := c.Refresh(t.Context(), b, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			s, d, err := portable.Discover(t.Context(), snap, "0.9.0", target, false)
			if err != nil || d.Status != v.Allow {
				t.Fatal(d, err)
			}
			defer s.Close()
			if a, err := s.InspectArchive(t.Context()); v.CodeOf(err) != v.SessionStale || a.Asset.Valid() {
				t.Fatal(err)
			}
			cache := t.TempDir()
			p := update.DefaultCachePolicy()
			if err := s.StageWithOptions(t.Context(), update.Client{Transport: stageBody(raw)}, cache, update.StageOptions{Cache: &p}); err != nil {
				t.Fatal(err)
			}
			filename, err := s.DisplayPath()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var want = v.OK
			switch mode {
			case "contents", "observe-contents":
				info, err := os.Stat(filename)
				if err != nil {
					t.Fatal(err)
				}
				changed := bytes.Clone(raw)
				changed[0] ^= 1
				if err := os.WriteFile(filename, changed, 0600); err != nil {
					t.Fatal(err)
				}
				// Preserve both size and timestamp. Only a fresh digest catches this.
				if err := os.Chtimes(filename, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				want = v.DigestMismatch
			case "substitution":
				if err := os.Rename(filename, filename+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filename, raw, 0600); err != nil {
					t.Fatal(err)
				}
				want = v.SessionStale
			case "revision":
				want = v.TargetMismatch
			case "cancel":
				cancel()
				want = v.Cancelled
			case "short":
				want = v.SizeMismatch
			case "close":
				want = v.SessionStale
			case "cancel-read":
				want = v.Cancelled
			case "bad-history":
				want = v.CatalogConflict
			case "reject":
				want = v.ProofMissing
			case "observe-revision":
				want = v.TargetMismatch
			}
			if !slices.Contains([]string{"valid", "contents", "substitution", "revision", "cancel"}, mode) {
				if _, err := s.ObserveArchive(ctx, nil); v.CodeOf(err) != v.InvalidSchema {
					t.Fatal(err)
				}
				var retained io.Reader
				calls := 0
				visit := func(active context.Context, r io.Reader) error {
					calls++
					retained = r
					if _, ok := r.(io.Seeker); ok {
						t.Fatal("observer can seek")
					}
					if _, ok := r.(*os.File); ok {
						t.Fatal("file exposed")
					}
					if _, err := s.InspectArchive(ctx); v.CodeOf(err) != v.SessionStale {
						t.Fatal(err)
					}
					switch mode {
					case "short":
						return nil
					case "close":
						if err := s.Close(); err != nil {
							t.Fatal(err)
						}
						if active.Err() == nil {
							t.Fatal("close did not cancel")
						}
						return nil
					case "cancel-read":
						cancel()
						if _, err := r.Read(make([]byte, 1)); !errors.Is(err, context.Canceled) {
							t.Fatal(err)
						}
						return nil
					case "reject":
						return v.Failure{Code: v.ProofMissing}
					case "panic":
						panic("observer")
					}
					data, err := io.ReadAll(r)
					if err != nil || !bytes.Equal(data, raw) {
						t.Fatal("wrong copy", err)
					}
					if mode == "bad-history" {
						return os.WriteFile(filepath.Join(c.StateDir, c.Policy.ID+".trusted.json"), []byte("{}"), 0600)
					}
					return nil
				}
				if mode == "panic" {
					func() {
						defer func() {
							if recover() != "observer" {
								t.Fatal("panic not propagated")
							}
						}()
						_, _ = s.ObserveArchive(ctx, visit)
					}()
				} else {
					a, err := s.ObserveArchive(ctx, visit)
					if v.CodeOf(err) != want || a.Asset.Valid() != (want == v.OK) {
						t.Fatal(want, err, a)
					}
				}
				if mode == "observe-revision" || mode == "observe-contents" {
					if calls != 0 {
						t.Fatal("invalid bytes reached observer")
					}
				} else {
					if calls != 1 {
						t.Fatal("expected one observer call")
					}
					if _, err := retained.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
						t.Fatal("reader survived", err)
					}
				}
				if _, err := s.ObserveArchive(ctx, visit); v.CodeOf(err) != v.SessionStale {
					t.Fatal("replay", err)
				}
				if _, err := s.DisplayPath(); v.CodeOf(err) != v.SessionStale {
					t.Fatal("path survived", err)
				}
				if _, err := os.Stat(filename); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("not cleaned", err)
				}
				return
			}
			a, err := s.InspectArchive(ctx)
			if v.CodeOf(err) != want {
				t.Fatal(mode, want, err)
			}
			if want == v.OK {
				if a.Binary.Revision != revision || a.Asset.SHA256 != v.Digest(raw) || a.Binary.Entry != "demo.exe" {
					t.Fatal(a)
				}
				again, err := s.InspectArchive(t.Context())
				if err != nil || again.Binary.SHA256 != a.Binary.SHA256 {
					t.Fatal(again, err)
				}
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			} else if a.Asset.Valid() {
				t.Fatal("leaked evidence for rejected file")
			}
			if _, err := s.DisplayPath(); v.CodeOf(err) != v.SessionStale {
				t.Fatal("still active", err)
			}
			if mode == "substitution" {
				if actual, err := os.ReadFile(filename); err != nil || !bytes.Equal(actual, raw) {
					t.Fatal("removed substitution", err)
				}
			} else if _, err := os.Stat(filename); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("not cleaned", err)
			}
		})
	}
}

func checkPortableTrial(t *testing.T, q rehearsal.Request, code v.Code) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "trial")
	r, err := trial.Run(t.Context(), trial.Request{ID: "dezirocanvas", Tag: "v1.0.0", Current: "0.9.0", Artifacts: q.Artifacts, Out: out})
	if err != nil || r.Code != code || r.Installed || r.ProductionReady {
		t.Fatal(code, r, err)
	}
	if code == v.OK {
		if r.Status != v.Allow || len(r.Staged) != 1 || !r.Cleaned || !r.Retry || !v.ValidDigest(r.Staged[0].ProgramDigest) {
			t.Fatal(r)
		}
		if _, err := os.Stat(filepath.Join(out, "result.json")); err != nil {
			t.Fatal(err)
		}
	} else if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("rejected trial installed state", err)
	}
}
