package clip

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestCutover(t *testing.T) {
	for _, c := range []struct {
		tag, phase string
		count      int
	}{
		{"v0.3.0", "dual", 10}, {"v0.3.3-rc.2", "dual", 10}, {"v0.3.3", "final-tauri", 10},
		{"v0.3.4-alpha.1", "mygo-only", 6}, {"v0.3.10", "mygo-only", 6}, {"v0.4.0-beta.1", "mygo-only", 6}, {"v0.4.0", "mygo-only", 6}, {"v1.0.0", "mygo-only", 6},
	} {
		r, err := Check(t.Context(), Request{Tag: c.tag})
		if err != nil || r.Code != v.OK || r.Status != v.Allow || r.Phase != c.phase || r.LastTauri != "v0.3.3" || len(r.Entries) != c.count || r.Checked != 0 || r.ProductionReady || r.Scope != "release_plan" {
			t.Fatal(c, r, err)
		}
		seen := map[string]bool{}
		for _, e := range r.Entries {
			if !v.ValidTarget(e.Target) || !v.ValidFile(e.Name) || e.Verified != nil || seen[e.Variant+e.Platform] || c.count == 6 && e.Variant != MyGo {
				t.Fatal(e)
			}
			seen[e.Variant+e.Platform] = true
		}
	}
	for _, tag := range []string{"v0.2.9", "v00.3.3", "0.3.3", "v0.3.3+metadata", "v0.3", ""} {
		if r, err := Check(t.Context(), Request{Tag: tag}); err != nil || r.Code != v.InvalidSchema || r.Status != v.Deny {
			t.Fatal(tag, r, err)
		}
	}
}

func TestHostAdvice(t *testing.T) {
	const win = "windows-amd64-setup"
	for _, c := range []struct {
		variant, current, tag, target string
		preview                       bool
		code                          v.Code
		advice                        string
	}{
		{Tauri, "0.3.2", "v0.3.3", win, false, v.OK, "final_tauri_release"},
		{Tauri, "0.3.3", "v0.3.3", win, false, v.Current, ""},
		{Tauri, "0.3.2", "v0.4.0", "linux-arm64-appimage", false, v.ManualMigration, "manual_migration_to_mygo"},
		{Tauri, "v0.3.3", "v0.4.0-beta.2", win, false, v.WaitForStable, ""},
		{Tauri, "v0.3.3", "v0.4.0-beta.2", win, true, v.ManualMigration, "manual_migration_to_mygo"},
		{Tauri, "v0.3.4", "v0.4.0", win, false, v.TargetMismatch, ""},
		{Tauri, "0.3.1", "v0.3.3", "darwin-arm64-dmg", false, v.TargetMismatch, ""},
		{MyGo, "0.3.3", "v0.4.0", "darwin-arm64-dmg", false, v.OK, "same_desktop_only"},
		{MyGo, "0.3.2", "v0.3.3", win, false, v.OK, "switch_to_native_channels"},
		{MyGo, "0.3.2", "v0.4.0", win, false, v.BridgeRequired, "upgrade_mygo_bridge_first"},
		{MyGo, "v0.3.3-rc.2", "v0.4.0-rc.1", win, true, v.BridgeRequired, "upgrade_mygo_bridge_first"},
		{MyGo, "0.4.0", "v0.3.3", win, false, v.Current, ""},
		{MyGo, "0.3.3", "v0.4.0", "linux-amd64-deb", false, v.NoTarget, ""},
		{"unknown", "0.3.2", "v0.4.0", win, false, v.InvalidSchema, ""},
		{MyGo, "", "v0.4.0", win, false, v.InvalidSchema, ""},
	} {
		r, err := Check(t.Context(), Request{Tag: c.tag, Target: c.target, Variant: c.variant, Current: c.current, Preview: c.preview})
		if err != nil || r.Code != c.code || r.Advice != c.advice || r.ProductionReady || r.Code == v.ManualMigration && r.Status != v.Pending {
			t.Fatal(c, r, err)
		}
	}
}

// All files below contain inert text and use one ephemeral test key.
func signedChannel(t *testing.T, tag string) (Request, channel) {
	t.Helper()
	key, priv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := key.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.StdEncoding.EncodeToString
	q := Request{Tag: tag, Artifacts: t.TempDir(), PublicKey: encode(raw)}
	c := channel{Version: strings.TrimPrefix(tag, "v"), Native: map[string]channelEntry{}, Legacy: map[string]channelEntry{}}
	for _, e := range matrix(tag) {
		body := []byte("test fixture " + e.Name)
		if err := os.WriteFile(filepath.Join(q.Artifacts, e.Name), body, 0600); err != nil {
			t.Fatal(err)
		}
		reader := minisign.NewReader(bytes.NewReader(body))
		if _, err := io.Copy(io.Discard, reader); err != nil {
			t.Fatal(err)
		}
		sig := reader.SignWithComments(priv, "timestamp:10\tfile:"+e.Name+"\tversion:"+c.Version, "test")
		m := c.Native
		if e.Variant == Tauri {
			m = c.Legacy
		}
		m[e.Platform] = channelEntry{URL: "https://github.com/qiyuanhuakai/dezirclip/releases/download/" + tag + "/" + e.Name, Signature: encode(sig)}
	}
	q.Channel = encodeChannel(t, c)
	return q, c
}
func encodeChannel(t *testing.T, c channel) []byte {
	t.Helper()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReviewSignedChannel(t *testing.T) {
	for _, tag := range []string{"v0.3.3", "v0.4.0"} {
		q, c := signedChannel(t, tag)
		r, err := Check(t.Context(), q)
		if err != nil || r.Code != v.OK || r.Status != v.Allow || r.Scope != "channel_and_signed_files" || r.ProductionReady || r.Checked != len(r.Entries) || r.ChannelDigest != v.Digest(q.Channel) {
			t.Fatal(r, err)
		}
		for _, e := range r.Entries {
			if e.Verified == nil || !e.Verified.Valid() || e.Verified.Name != e.Name {
				t.Fatal(e)
			}
		}
		check := func(q Request, want v.Code) {
			t.Helper()
			r, err := Check(t.Context(), q)
			if err != nil || r.Code != want || r.Status == v.Allow || r.ProductionReady {
				t.Fatal(want, r, err)
			}
		}
		copy := q
		copy.Artifacts, copy.PublicKey = "", ""
		check(copy, v.ProofMissing)
		copy = q
		copy.Channel = []byte(`{"version":"0.4.0","version":"0.4.0"}`)
		check(copy, v.InvalidSchema)
		copy = q
		copy.Tag = "v0.4.1"
		check(copy, v.VersionConflict)
		copy = q
		copy.Artifacts = t.TempDir()
		check(copy, v.ProofMissing)
		for _, tc := range []struct {
			edit func(*channel)
			code v.Code
		}{
			{func(c *channel) { delete(c.Native, "darwin-aarch64") }, v.ProofMissing},
			{func(c *channel) { c.Native["linux-x86_64"] = c.Native["linux-aarch64"] }, v.TargetMismatch},
			{func(c *channel) {
				c.Native["windows-x86_64"] = channelEntry{URL: "https://invalid.invalid/x", Signature: "x"}
			}, v.TargetMismatch},
			{func(c *channel) { c.Legacy["windows-aarch64"] = c.Native["windows-aarch64"] }, v.TargetMismatch},
			{func(c *channel) { c.Native["linux-unknown"] = c.Native["linux-x86_64"] }, v.TargetMismatch},
			{func(c *channel) {
				x := c.Native["windows-x86_64"]
				x.Signature = c.Native["windows-aarch64"].Signature
				c.Native["windows-x86_64"] = x
			}, v.TargetMismatch},
		} {
			var bad channel
			if err := json.Unmarshal(q.Channel, &bad); err != nil {
				t.Fatal(err)
			}
			tc.edit(&bad)
			copy = q
			copy.Channel = encodeChannel(t, bad)
			check(copy, tc.code)
		}
		// The v0.3.3 reader rejects a missing legacy map, even on MyGo.
		if tag == "v0.4.0" {
			copy = q
			copy.Channel = bytes.Replace(q.Channel, []byte(`"platforms":{},`), nil, 1)
			if bytes.Equal(copy.Channel, q.Channel) {
				t.Fatal("fixture")
			}
			check(copy, v.InvalidSchema)
		} else {
			delete(c.Legacy, "windows-x86_64")
			copy = q
			copy.Channel = encodeChannel(t, c)
			check(copy, v.ProofMissing)
		}
		if err := os.WriteFile(filepath.Join(q.Artifacts, r.Entries[0].Name), []byte("edited"), 0600); err != nil {
			t.Fatal(err)
		}
		check(q, v.BadSignature)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if r, err := Check(ctx, q); !errors.Is(err, context.Canceled) || r.Code != v.Cancelled {
			t.Fatal(r, err)
		}
	}
}
