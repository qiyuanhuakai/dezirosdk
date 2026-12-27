package clip

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestReadOnlyClientIndexes(t *testing.T) {
	for _, c := range []struct {
		variant, version string
		preview          bool
		indexes          []string
		code             v.Code
		bridge           string
	}{
		{Tauri, "v0.3.3", false, []string{"stable.json"}, v.ManualMigration, ""},
		{MyGo, "v0.3.2", true, []string{"stable.json", "preview.json"}, v.BridgeRequired, FinalTauri},
		{MyGo, "v0.3.3", true, []string{"native-stable.json", "native-preview.json"}, v.OK, ""},
		{MyGo, "v0.4.0-rc.1", false, []string{"native-stable.json"}, v.OK, ""},
	} {
		q := Request{Tag: "v0.4.0", Current: c.version, Variant: c.variant, Preview: c.preview, Target: "linux-amd64-appimage"}
		r, err := Check(t.Context(), q)
		if err != nil || r.Code != c.code || !slices.Equal(r.Indexes, c.indexes) || r.Bridge != c.bridge || r.ChannelValidated || r.ProductionReady {
			t.Fatal(c, r, err)
		}
	}
}

func TestNativeAndLegacyIndexes(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile("../../testdata/clip-v0.3.3/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	q := Request{Tag: FinalTauri, Channel: read("stable"), NativeChannel: read("native-stable"), GitHubSnapshot: read("github")}
	r, err := Check(t.Context(), q)
	if err != nil || r.Code != v.ProofMissing || r.Status != v.Pending || !r.ChannelValidated || r.NativeMatches != 6 || r.NativeDigest != v.Digest(q.NativeChannel) || r.Checked != 0 || r.ProductionReady {
		t.Fatal(r, err)
	}
	var omitted map[string]json.RawMessage
	if err := json.Unmarshal(q.NativeChannel, &omitted); err != nil {
		t.Fatal(err)
	}
	delete(omitted, "platforms")
	missing := q
	missing.NativeChannel, err = json.Marshal(omitted)
	if err != nil {
		t.Fatal(err)
	}
	if rejected, err := Check(t.Context(), missing); err != nil || rejected.Code != v.InvalidSchema || rejected.ChannelValidated {
		t.Fatal(rejected, err)
	}
	for _, c := range []struct {
		edit func(*channel)
		code v.Code
	}{
		{func(n *channel) { n.Legacy = map[string]channelEntry{"windows-x86_64": n.Native["windows-x86_64"]} }, v.TargetMismatch},
		{func(n *channel) { delete(n.Native, "linux-x86_64") }, v.TargetMismatch},
		{func(n *channel) { n.Native["darwin-aarch64"] = n.Native["darwin-x86_64"] }, v.TargetMismatch},
		{func(n *channel) { x := n.Native["linux-x86_64"]; x.Signature += "0"; n.Native["linux-x86_64"] = x }, v.TargetMismatch},
		{func(n *channel) { n.Version = "0.4.0" }, v.VersionConflict},
	} {
		var n channel
		if err := json.Unmarshal(q.NativeChannel, &n); err != nil {
			t.Fatal(err)
		}
		c.edit(&n)
		bad := q
		bad.NativeChannel = encodeChannel(t, n)
		if r, err := Check(t.Context(), bad); err != nil || r.Code != c.code || r.Status != v.Deny || r.ChannelValidated || r.ProductionReady {
			t.Fatal(r, err)
		}
	}
	for _, bad := range []Request{{Tag: FinalTauri, NativeChannel: q.NativeChannel}, {Tag: "v0.4.0", Channel: q.Channel, NativeChannel: q.NativeChannel}, {Tag: FinalTauri, Channel: q.Channel, NativeChannel: []byte("{")}} {
		if r, err := Check(t.Context(), bad); err != nil || r.Code != v.InvalidSchema || r.ChannelValidated || r.Status != v.Deny {
			t.Fatal(r, err)
		}
	}
	var both channel
	if err := json.Unmarshal(q.Channel, &both); err != nil {
		t.Fatal(err)
	}
	delete(both.Legacy, "linux-x86_64")
	q.Channel = encodeChannel(t, both)
	if r, err := Check(t.Context(), q); err != nil || r.Code != v.ProofMissing || r.ChannelValidated || r.ProductionReady {
		t.Fatal(r, err)
	}
}
