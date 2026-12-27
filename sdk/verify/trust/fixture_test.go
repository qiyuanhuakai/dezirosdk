package trust

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const testID = "dezirocanvas"
const testTarget = "windows-amd64-portable"

var now = time.Now().UTC().Truncate(time.Second)

type authorities map[string]ed25519.PrivateKey

func keys(t *testing.T) authorities {
	t.Helper()
	all := authorities{}
	for _, role := range []string{"root", "targets", "timestamp", "snapshot", "feed"} {
		_, k, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		all[role] = k
	}
	return all
}

func signed[T metadata.Roles](t *testing.T, m *metadata.Metadata[T], ks ...ed25519.PrivateKey) []byte {
	t.Helper()
	for _, key := range ks {
		signer, err := signature.LoadED25519Signer(key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Sign(signer); err != nil {
			t.Fatal(err)
		}
	}
	b, err := m.ToBytes(false)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func root(t *testing.T, k authorities, n int64, old ...ed25519.PrivateKey) []byte {
	t.Helper()
	m := metadata.Root(now.Add(24 * time.Hour))
	m.Signed.Version = n
	for _, role := range metadata.TOP_LEVEL_ROLE_NAMES {
		key, err := metadata.KeyFromPublicKey(k[role].Public())
		if err != nil {
			t.Fatal(err)
		}
		if err = m.Signed.AddKey(key, role); err != nil {
			t.Fatal(err)
		}
	}
	return signed(t, m, append(old, k["root"])...)
}
func config(t *testing.T, k authorities) Config {
	t.Helper()
	p := verify.V1(testID, k["feed"].Public().(ed25519.PublicKey))
	p.Targets = []string{testTarget}
	return Config{InitialRoot: root(t, k, 1), Policy: p, StateDir: t.TempDir()}
}
func ref(n int64, data []byte) *metadata.MetaFiles {
	d := sha256.Sum256(data)
	return &metadata.MetaFiles{Version: n, Length: int64(len(data)), Hashes: metadata.Hashes{"sha256": d[:]}}
}
func makeBundle(t *testing.T, k authorities, versions [3]int64, body string, tags ...string) Bundle {
	return makeForTargets(t, k, versions, body, []string{testTarget}, tags...)
}
func makeForTargets(t *testing.T, k authorities, versions [3]int64, body string, matrix []string, tags ...string) Bundle {
	return makeWithBinding(t, k, versions, body, matrix, func(*Binding) {}, tags...)
}
func makeWithBinding(t *testing.T, k authorities, versions [3]int64, body string, matrix []string, change func(*Binding), tags ...string) Bundle {
	t.Helper()
	var b Bundle
	var catalog verify.Catalog
	targets := metadata.Targets(now.Add(12 * time.Hour))
	targets.Signed.Version = versions[2]
	for _, tag := range tags {
		assets := map[string]verify.Asset{}
		for _, target := range matrix {
			filename := "demo.zip"
			if len(matrix) > 1 {
				filename = "demo-" + target + ".zip"
			}
			a := verify.Asset{Name: filename, Size: int64(len(body)), SHA256: verify.Digest([]byte(body))}
			assets[target] = a
			name := AssetPath(testID, tag, target, a.Name)
			f, err := metadata.TargetFile().FromBytes(name, []byte(body), "sha256")
			if err != nil {
				t.Fatal(err)
			}
			custom := Binding{Schema: 1, ID: testID, Repo: verify.Owner + testID, Component: "app", Variant: "native", Owner: "user", Target: target, Version: tag, Revision: strings.Repeat("a", 40), Entry: "demo.exe"}
			change(&custom)
			binding, err := json.Marshal(custom)
			if err != nil {
				t.Fatal(err)
			}
			f.Custom = (*json.RawMessage)(&binding)
			targets.Signed.Targets[name] = f
		}
		e, err := verify.Sign(verify.Release{Schema: 1, ID: testID, Version: tag, Expires: now.Add(10 * time.Hour), Targets: assets}, k["feed"])
		if err != nil {
			t.Fatal(err)
		}
		catalog = append(catalog, e)
	}
	var err error
	b.Catalog, err = json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	name := CatalogPath(testID)
	targets.Signed.Targets[name], err = metadata.TargetFile().FromBytes(name, b.Catalog, "sha256")
	if err != nil {
		t.Fatal(err)
	}
	b.Targets = signed(t, targets, k["targets"])
	snap := metadata.Snapshot(now.Add(6 * time.Hour))
	snap.Signed.Version = versions[1]
	snap.Signed.Meta["targets.json"] = ref(versions[2], b.Targets)
	b.Snapshot = signed(t, snap, k["snapshot"])
	stamp := metadata.Timestamp(now.Add(time.Hour))
	stamp.Signed.Version = versions[0]
	stamp.Signed.Meta["snapshot.json"] = ref(versions[1], b.Snapshot)
	b.Timestamp = signed(t, stamp, k["timestamp"])
	return b
}
