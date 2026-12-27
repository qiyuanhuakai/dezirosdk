package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func testCaptureSource(t *testing.T) (map[string][]byte, publicListing) {
	t.Helper()
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		t.Fatal(err)
	}
	var rel publicListing
	if err := json.Unmarshal(p.Inventory, &rel); err != nil {
		t.Fatal(err)
	}
	no, yes := false, true
	channels := publicListing{ID: p.ChannelRelease, Tag: "updater-channels", Preview: &yes, Draft: &no, Published: p.Published}
	reply := map[string][]byte{"tags/" + p.Tag: p.Inventory}
	for i, a := range p.Channels {
		channels.Assets = append(channels.Assets, publicAsset{a.Name, a.ID, a.Size, a.State, a.Digest, a.UpdatedAt})
		reply["assets/"+strconv.FormatInt(a.ID, 10)] = p.Channel[i]
	}
	preview := clipplan.LegacyPreview()
	prior, err := readBound("../../testdata/clip-v0.3.3", preview)
	if err != nil {
		t.Fatal(err)
	}
	channels.Assets = append(channels.Assets, publicAsset{preview.Name, 915382265, preview.Size, "uploaded", "sha256:" + preview.SHA256, p.Published.Add(-time.Hour)})
	reply["assets/915382265"] = prior
	reply["tags/updater-channels"], _ = json.Marshal(channels)
	for _, tag := range []publicListing{rel, channels} {
		reply[strconv.FormatInt(tag.ID, 10)+"/assets?per_page=100&page=1"], _ = json.Marshal(tag.Assets)
	}
	return reply, channels
}

func TestCaptureBounded(t *testing.T) {
	var b boundedReply
	if n, err := b.Write(make([]byte, v.Limit)); n != v.Limit || err != nil || b.exceeded {
		t.Fatal(n, err)
	}
	if n, err := b.Write([]byte{42}); n != 0 || v.CodeOf(err) != v.SizeMismatch || !b.exceeded || b.buf.Len() != v.Limit {
		t.Fatal(n, err)
	}
}

func TestPublicCapture(t *testing.T) {
	const tag = "v0.3.3"
	for _, tc := range []struct {
		scenario string
		code     v.Code
	}{
		{"complete", v.OK}, {"existing", v.CatalogConflict}, {"timeout", v.SourceUnavailable},
		{"draft", v.InvalidSchema}, {"wrong_tag", v.InvalidSchema}, {"truncated", v.ProofMissing},
		{"extra", v.CatalogConflict}, {"stale_release", v.CatalogConflict}, {"stale_channel", v.CatalogConflict},
		{"changed", v.DigestMismatch}, {"short", v.SizeMismatch}, {"missing", v.SourceUnavailable},
		{"duplicate", v.InvalidSchema}, {"channel_id", v.TargetMismatch},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			replies, channels := testCaptureSource(t)
			parent := t.TempDir()
			out := filepath.Join(parent, "样本")
			if tc.scenario == "existing" {
				putFixture(t, parent, "样本", []byte("preserve"))
			}
			requests := map[string]int{}
			get := func(ctx context.Context, path, fields string) ([]byte, error) {
				t.Helper()
				requests[path]++
				data, ok := replies[path]
				if !ok || ctx.Err() != nil {
					t.Fatal("unexpected request", path, ctx.Err())
				}
				switch {
				case strings.HasPrefix(path, "tags/"):
					if fields != tagFields {
						t.Fatal(fields)
					}
				case strings.HasPrefix(path, "assets/"):
					if fields != "" {
						t.Fatal(fields)
					}
				default:
					if fields != listFields {
						t.Fatal(fields)
					}
				}
				switch tc.scenario {
				case "timeout":
					return nil, context.DeadlineExceeded
				case "draft":
					if path == "tags/"+tag {
						return bytes.Replace(data, []byte("\"draft\": false"), []byte("\"draft\": true"), 1), nil
					}
				case "wrong_tag":
					if path == "tags/"+tag {
						return bytes.Replace(data, []byte(tag), []byte("v0.4.0"), 1), nil
					}
				case "truncated", "extra":
					if strings.HasPrefix(path, "498288254/") {
						var assets []publicAsset
						if json.Unmarshal(data, &assets) != nil {
							t.Fatal("bad fixture")
						}
						if tc.scenario == "truncated" {
							assets = assets[:len(assets)-1]
						} else {
							assets = append(assets, assets[0])
						}
						return json.Marshal(assets)
					}
				case "stale_release", "stale_channel":
					if requests[path] == 2 && ((tc.scenario == "stale_release" && path == "tags/"+tag) || (tc.scenario == "stale_channel" && path == "tags/updater-channels")) {
						return bytes.Replace(data, []byte("uploaded"), []byte("changed"), 1), nil
					}
				case "changed", "short", "missing":
					if path == "assets/915382265" {
						if tc.scenario == "missing" {
							return nil, v.Failure{Code: v.SourceUnavailable}
						}
						if tc.scenario == "short" {
							return data[1:], nil
						}
						bad := bytes.Clone(data)
						bad[1] ^= 1
						return bad, nil
					}
				case "duplicate":
					if path == "tags/"+tag {
						return append([]byte("{\"id\":2,"), data[1:]...), nil
					}
				case "channel_id":
					if path == "tags/updater-channels" {
						channels.ID++
						replies[strconv.FormatInt(channels.ID, 10)+"/assets?per_page=100&page=1"], _ = json.Marshal(channels.Assets)
						return json.Marshal(channels)
					}
				}
				return data, nil
			}
			r, err := capture(t.Context(), tag, out, get)
			if err != nil || r.Code != tc.code || r.ProductionReady || r.Written != (tc.code == v.OK) || (r.Status == v.Allow) != r.Written {
				t.Fatal(r, err)
			}
			ls, err := os.ReadDir(parent)
			if err != nil {
				t.Fatal(err)
			}
			if tc.scenario == "existing" {
				b, err := os.ReadFile(out)
				if len(requests) != 0 || err != nil || string(b) != "preserve" {
					t.Fatal(requests, err)
				}
			} else if !r.Written {
				if len(ls) != 0 || len(r.Active) > 0 || r.Observed != nil {
					t.Fatal("partial capture", ls, r)
				}
			} else {
				if len(ls) != 1 || r.Observed == nil || len(r.Active) != 3 || r.ReleaseFiles != 53 || r.ChannelCount != 3 {
					t.Fatal(r)
				}
				if b, err := os.ReadFile(filepath.Join(out, "github.json")); err != nil || !bytes.Equal(b, replies["tags/"+tag]) {
					t.Fatal("inventory drift", err)
				}
				for _, a := range r.Active {
					b, err := os.ReadFile(filepath.Join(out, "channels", a.Name))
					if err != nil || !bytes.Equal(b, replies["assets/"+strconv.FormatInt(a.ID, 10)]) {
						t.Fatal(a, err)
					}
				}
				audit, err := reviewChannels(t.Context(), tag, filepath.Join(out, "channels"), filepath.Join(out, "github.json"), "")
				if err != nil || !audit.ChannelValidated || !audit.LegacyPinned || audit.LegacyPreview != clipplan.LegacyPreview().SHA256 || audit.Status != v.Pending {
					t.Fatal(audit, err)
				}
			}
		})
	}
	blocked := func(context.Context, string, string) ([]byte, error) { t.Fatal("unexpected network"); return nil, nil }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := capture(ctx, tag, "unused", blocked); !errors.Is(err, context.Canceled) || r.Code != v.Cancelled {
		t.Fatal(r, err)
	}
	for _, bad := range []string{"v0.3.2", "v0.3.3/other", "../v0.4.0", "--help", "v0.4.0?x=y"} {
		if r, err := capture(t.Context(), bad, "unused", blocked); err != nil || r.Code != v.InvalidSchema {
			t.Fatal(r, err)
		}
	}
}

func testCaptureSuccessor(t *testing.T, tag, snapshot, channels, index string, aliases map[string][]byte) {
	t.Helper()
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	data := map[string][]byte{"stable.json": p.Channel[0], "native-stable.json": p.Channel[1]}
	data["preview.json"], err = readBound("../../testdata/clip-v0.3.3", clipplan.LegacyPreview())
	if err != nil {
		t.Fatal(err)
	}
	data[index], err = os.ReadFile(filepath.Join(channels, index))
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range aliases {
		data[name] = b
	}
	r := CaptureReport{Tag: tag}
	if err := r.checkCaptured(t.Context(), p, raw, data); err != nil {
		t.Fatal(err)
	}
	for name, b := range aliases {
		data[name] = []byte("different release")
		if err := r.checkCaptured(t.Context(), p, raw, data); v.CodeOf(err) != v.DigestMismatch || r.Failed != name {
			t.Fatal(err, r)
		}
		data[name] = b
	}
	data[index] = p.Channel[0]
	if err := r.checkCaptured(t.Context(), p, raw, data); v.CodeOf(err) != v.TargetMismatch {
		t.Fatal(err)
	}
	data["preview.json"] = []byte("changed legacy preview")
	if err := r.checkCaptured(t.Context(), p, raw, data); v.CodeOf(err) != v.DigestMismatch {
		t.Fatal(err)
	}
}

func TestSelectActiveChannels(t *testing.T) {
	_, set := testCaptureSource(t)
	items := set.Assets
	check := func(assets []publicAsset, code v.Code) {
		t.Helper()
		active, err := selectChannels(assets)
		if v.CodeOf(err) != code || err == nil && len(active) != len(assets) {
			t.Fatal(active, err, code)
		}
	}
	check(items, v.OK)
	check(items[1:], v.ProofMissing)
	check(append(items, items[0]), v.InvalidSchema)
	add := func(list []publicAsset, name string) []publicAsset {
		a := items[0]
		a.ID = int64(len(list))
		a.Name = name
		return append(list, a)
	}
	check(add(items, "native-preview-pending-012345.json"), v.CatalogConflict)
	check(add(items, "STABLE.JSON"), v.InvalidSchema)
	for _, name := range []string{"native-preview.json", "DezirClip-MyGo-preview-amd64.AppImage.zsync", "DezirClip-MyGo-preview-aarch64.AppImage.zsync"} {
		items = add(items, name)
	}
	check(items[:4], v.ProofMissing)
	check(items[:5], v.ProofMissing)
	check(items, v.OK)
	items[3].Size = 256*1024 + 1
	check(items, v.InvalidSchema)
}

func TestPublicCapturePagination(t *testing.T) {
	for _, count := range []int{99, 100, 101, 200, 201} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			_, rel := testCaptureSource(t)
			for len(rel.Assets) < count {
				n := len(rel.Assets)
				rel.Assets = append(rel.Assets, publicAsset{Name: fmt.Sprintf("old-%d.json", n), ID: int64(n), Updated: rel.Published, State: "uploaded"})
			}
			calls := 0
			get := func(ctx context.Context, path, selector string) ([]byte, error) {
				if path == "tags/"+rel.Tag {
					return json.Marshal(rel)
				}
				calls++
				if path != fmt.Sprintf("%d/assets?per_page=100&page=%d", rel.ID, calls) {
					t.Fatal(path)
				}
				return json.Marshal(rel.Assets[(calls-1)*100 : min(count, calls*100)])
			}
			if list, err := observe(t.Context(), rel.Tag, get); err != nil || len(list.Assets) != count || calls != count/100+1 {
				t.Fatal(count, calls, err)
			}
		})
	}
}
