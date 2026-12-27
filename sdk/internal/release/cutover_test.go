package release

import (
	"bytes"
	"context"
	"crypto/sha1"
	"debug/elf"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/testrepo"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

func putFixture(t *testing.T, dir, name string, b []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func reviewChannels(ctx context.Context, tag, channels, inventory, artifacts string) (CutoverReport, error) {
	return Cutover(ctx, CutoverRequest{Tag: tag, Channels: channels, Inventory: inventory, Artifacts: artifacts})
}

func TestCutoverBaseline(t *testing.T) {
	const base = "../../testdata/clip-v0.3.3"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := reviewChannels(ctx, clip.FinalTauri, base, "", ""); !errors.Is(err, context.Canceled) || r.Code != v.Cancelled {
		t.Fatal(r, err)
	}
	for _, tag := range []string{"v0.3.3-rc.1", "v0.3.2", "v00.4.0", ""} {
		if r, err := reviewChannels(t.Context(), tag, base, "", ""); err != nil || r.Status != v.Deny || r.Code != v.InvalidSchema {
			t.Fatal(r, err)
		}
	}
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	review := func(tag, snapshot, artifacts string, code v.Code, failed string) {
		t.Helper()
		r, err := reviewChannels(t.Context(), tag, dir, snapshot, artifacts)
		if err != nil || r.Code != code || r.Failed != failed || r.ProductionReady || r.Signed != 0 || r.Status == v.Allow || (r.Status == v.Pending) != (code == v.ProofMissing) {
			t.Fatal(r, err)
		}
		if failed == "" && (!r.LegacyPinned || !r.ChannelValidated || r.StableDigest != p.Index[1].SHA256 || len(r.Evidence) != 6 || r.ReleaseDigest != p.Snapshot) {
			t.Fatal(r)
		}
	}
	for i, name := range []string{"stable.json", "native-stable.json"} {
		review(p.Tag, "", "", v.ProofMissing, name)
		b := bytes.Clone(p.Channel[i])
		putFixture(t, dir, name, append(bytes.Clone(b), ' '))
		review(p.Tag, "", "", v.SizeMismatch, name)
		b[0] ^= 1
		putFixture(t, dir, name, b)
		review(p.Tag, "", "", v.DigestMismatch, name)
		putFixture(t, dir, name, p.Channel[i])
	}
	review(p.Tag, "", "", v.ProofMissing, "")
	review(p.Tag, filepath.Join(base, "github.json"), "", v.ProofMissing, "")
	review(p.Tag, filepath.Join(base, "plan.json"), "", v.DigestMismatch, "github.json")
	review(p.Tag, "", t.TempDir(), v.ProofMissing, "dezirclip/mygo/windows-amd64-setup")
	review("v0.4.0", "", "", v.ProofMissing, "github.json")
	review("v0.4.0-rc.1", "", "", v.ProofMissing, "native-preview.json")
}

func writeNativeJSON(t *testing.T, dir, name string, x any) string {
	data, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return putFixture(t, dir, name, data)
}

func seedNative(t *testing.T, p clipplan.Metadata, channels, files, tag string, priv minisign.PrivateKey, seq int64) (v.PublicRelease, historicalChannel, map[string][]byte) {
	t.Helper()
	ctx := t.Context()
	plan, err := clip.Check(ctx, clip.Request{Tag: tag})
	if err != nil || len(plan.Entries) != 6 {
		t.Fatal(plan, err)
	}
	preview := strings.Contains(tag, "-")
	for i, a := range p.Index {
		putFixture(t, channels, a.Name, p.Channel[i])
	}
	no := false
	when := p.Published.Add(time.Duration(seq) * 24 * time.Hour)
	info := v.PublicRelease{ID: p.ReleaseID + seq, Tag: tag, Draft: &no, Preview: &preview, Published: &when}
	c := historicalChannel{Version: strings.TrimPrefix(tag, "v"), Tauri: map[string]channelFile{}, MyGo: map[string]channelFile{}}
	aliases := map[string][]byte{}
	add := func(name string, b []byte) {
		putFixture(t, files, name, b)
		info.Assets = append(info.Assets, v.PublicAsset{Name: name, Size: int64(len(b)), Digest: "sha256:" + v.Digest(b), ID: seq*100 + int64(len(info.Assets)+1), UpdatedAt: when, State: "uploaded"})
	}
	for _, e := range plan.Entries {
		body := []byte("inert fixture " + e.Name)
		url := "https://github.com/" + v.Owner + p.ID + "/releases/download/" + tag + "/" + e.Name
		if route, source := clipprofile.ImageRoute(tag, clip.MyGo, e.Target); route != "" {
			if source != url {
				t.Fatal(source, url)
			}
			arch := elf.EM_X86_64
			if strings.Contains(e.Target, "-arm64-") {
				arch = elf.EM_AARCH64
			}
			body = testrepo.AppImage(route, arch)
			ctl := []byte(fmt.Sprintf("zsync: 0.6.2\nFilename: %s\nMTime: Sat, 26 Dec 2026 10:36:45 +0000\nBlocksize: 2048\nLength: %d\nHash-Lengths: 2,2,5\nURL: %s\nSHA-1: %x\n\n1234567", e.Name, len(body), url, sha1.Sum(body)))
			add(e.Name+".zsync", ctl)
			if preview {
				name := filepath.Base(route)
				aliases[name] = ctl
				putFixture(t, channels, name, ctl)
			}
		}
		r := minisign.NewReader(bytes.NewReader(body))
		if _, err := io.Copy(io.Discard, r); err != nil {
			t.Fatal(err)
		}
		sig := base64.StdEncoding.EncodeToString(r.SignWithComments(priv, "timestamp:10\tfile:"+e.Name+"\tversion:"+c.Version, "test only"))
		c.MyGo[e.Platform] = channelFile{URL: url, Signature: sig}
		add(e.Name, body)
		add(e.Name+".sig", []byte(sig))
	}

	return info, c, aliases
}

// An ephemeral signing key is accepted only by the private index reader in
// this test. The public API must reject the very same six fixtures.
func TestCutoverNativeOnly(t *testing.T) {
	for _, tag := range []string{"v0.4.0-rc.1", "v0.4.0"} {
		t.Run(tag, func(t *testing.T) {
			ctx := t.Context()
			p, err := clipplan.Load(testdata.ClipBridge)
			if err != nil {
				t.Fatal(err)
			}
			preview := strings.Contains(tag, "-")
			channels, files := t.TempDir(), t.TempDir()
			pub, priv, err := minisign.GenerateEdDSAKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			packet, err := pub.MarshalText()
			if err != nil {
				t.Fatal(err)
			}
			p.PublicKey = base64.StdEncoding.EncodeToString(packet)
			info, c, aliases := seedNative(t, p, channels, files, tag, priv, 1)
			index := "native-stable.json"
			if preview {
				index = "native-preview.json"
			}
			writeNativeJSON(t, channels, index, c)
			snapshot := writeNativeJSON(t, files, "github.json", info)
			testCaptureSuccessor(t, tag, snapshot, channels, index, aliases)
			testStaging(t, p, tag, files, snapshot, index, aliases)
			r, err := reviewChannels(ctx, tag, channels, snapshot, "")
			if err != nil || r.Status != v.Pending || !r.ChannelValidated || r.Index != index || r.Signed != 0 || len(r.Evidence) != 6 || r.ProductionReady {
				t.Fatal(r, err)
			}
			if r, err := reviewChannels(ctx, tag, channels, snapshot, files); err != nil || r.Code != v.BadSignature || r.Status != v.Deny || r.Signed != 0 {
				t.Fatal(r, err)
			}
			audit := func() (CutoverReport, error) {
				out := CutoverReport{Tag: tag}
				err := out.inspectIndexes(ctx, p, channels, channels, snapshot, files)
				return out, err
			}
			ok, err := audit()
			if err != nil || ok.Signed != 6 || ok.ChannelEntries != 6 || len(ok.AppImages) != 2 || ok.Files != 14 || ok.PreviewAliases != len(aliases) || !ok.ChannelValidated || !ok.LegacyPinned {
				t.Fatal(ok, err)
			}
			if preview {
				if ok.StableDigest != p.Index[1].SHA256 || ok.PreviewDigest == "" || len(aliases) != 2 {
					t.Fatal(ok)
				}
				for name, data := range aliases {
					path := filepath.Join(channels, name)
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					if r, err := audit(); !errors.Is(err, os.ErrNotExist) || r.Failed != name {
						t.Fatal(r, err)
					}
					changed := bytes.Clone(data)
					changed[len(changed)-1] ^= 1
					putFixture(t, channels, name, changed)
					if r, err := audit(); v.CodeOf(err) != v.DigestMismatch || r.Failed != name {
						t.Fatal(r, err)
					}
					putFixture(t, channels, name, data)
				}
				writeNativeJSON(t, channels, "native-stable.json", c)
				if r, err := audit(); err == nil || r.Failed != "native-stable.json" {
					t.Fatal(r, err)
				}
				putFixture(t, channels, "native-stable.json", p.Channel[1])
			} else if ok.PreviewDigest != "" || ok.StableDigest == p.Index[1].SHA256 {
				t.Fatal(ok)
			}
			for _, id := range []int64{p.ReleaseID, p.ChannelRelease} {
				old := info
				old.ID = id
				writeNativeJSON(t, files, "github.json", old)
				if _, err := audit(); v.CodeOf(err) != v.TargetMismatch {
					t.Fatal(err)
				}
			}
			older := p.Published.Add(-time.Second)
			info.Published = &older
			writeNativeJSON(t, files, "github.json", info)
			if _, err := audit(); v.CodeOf(err) != v.TargetMismatch {
				t.Fatal(err)
			}
		})
	}
}
