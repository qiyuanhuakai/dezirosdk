// Package signing owns the offline Canvas signing material. There is no key
// import via flags, environment, repository data or CI. Private files contain
// only DPAPI current-user ciphertext. An ordinary issue never opens root/.
package signing

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
	"unsafe"

	"github.com/theupdateframework/go-tuf/v2/metadata"
	"golang.org/x/sys/windows"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

const ID = "dezirocanvas"

var targets = []string{"darwin-amd64-portable", "darwin-arm64-portable", "linux-amd64-portable", "linux-arm64-portable", "windows-amd64-portable", "windows-arm64-portable"}
var daily = []string{"targets", "snapshot", "timestamp", "catalog"}
var unsafeVault = errors.New("unavailable or invalid Windows user key store")

type vault struct{ base string }

func config() (vault, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil || !filepath.IsAbs(dir) {
		return vault{}, unsafeVault
	}
	return vault{filepath.Join(dir, "DeziroRelease")}, nil
}
func restricted(path string, create bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return unsafeVault
	}
	desc, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return unsafeVault
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return unsafeVault
	}
	if create {
		var attrs windows.SecurityAttributes
		attrs.Length = uint32(unsafe.Sizeof(attrs))
		attrs.SecurityDescriptor = desc
		if err = windows.CreateDirectory(p, &attrs); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return unsafeVault
		}
	}
	flags, err := windows.GetFileAttributes(p)
	if err != nil || flags&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || flags&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return unsafeVault
	}
	actual, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil || actual.String() == "" || actual.String() != desc.String() {
		return unsafeVault
	}
	return nil
}
func (s vault) home() string { return filepath.Join(s.base, ID) }
func protection(role string, src []byte, seal bool) ([]byte, error) {
	if len(src) == 0 || len(src) > 8192 {
		return nil, unsafeVault
	}
	entropy := []byte("Deziro/" + ID + "/TUF/" + role + "/1")
	in := windows.DataBlob{Size: uint32(len(src)), Data: &src[0]}
	purpose := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, &purpose, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &purpose, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	runtime.KeepAlive(src)
	runtime.KeepAlive(entropy)
	if err != nil || out.Data == nil {
		return nil, unsafeVault
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	data := unsafe.Slice(out.Data, out.Size)
	defer clear(data)
	if len(data) == 0 || len(data) > 8192 {
		return nil, unsafeVault
	}
	return bytes.Clone(data), nil
}
func keyFile(dir, role string) string {
	if role == "root" {
		return filepath.Join(dir, "root", "root.dpapi")
	}
	return filepath.Join(dir, "daily", role+".dpapi")
}

func loadKey(dir, role string) (ed25519.PrivateKey, error) {
	blob, err := fsx.Read(keyFile(dir, role), 8192)
	if err != nil {
		return nil, unsafeVault
	}
	seed, err := protection(role, blob, false)
	if err != nil {
		return nil, err
	}
	defer clear(seed)
	if len(seed) != ed25519.SeedSize {
		return nil, unsafeVault
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func generate(dir, role string) (ed25519.PrivateKey, error) {
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	seed := key.Seed()
	defer clear(seed)
	sealed, err := protection(role, seed, true)
	if err != nil {
		return nil, err
	}
	if err = fsx.Write(keyFile(dir, role), sealed, 0600); err != nil {
		return nil, err
	}
	checked, err := loadKey(dir, role)
	if err != nil || !key.Equal(checked) {
		clear(checked)
		return nil, unsafeVault
	}
	return checked, nil
}
func (s vault) init(now time.Time) error {
	if err := restricted(s.base, true); err != nil {
		return err
	}
	return fsx.FreshDir(s.home(), func(dir string) error {
		for _, part := range []string{"root", "daily", "public", "issued"} {
			if err := restricted(filepath.Join(dir, part), true); err != nil {
				return err
			}
		}
		root := metadata.Root(now.UTC().Truncate(time.Second).AddDate(5, 0, 0))
		for _, role := range metadata.TOP_LEVEL_ROLE_NAMES {
			key, err := generate(dir, role)
			if err != nil {
				return err
			}
			pub, err := metadata.KeyFromPublicKey(key.Public())
			clear(key)
			if err != nil {
				return err
			}
			if err = root.Signed.AddKey(pub, role); err != nil {
				return err
			}
		}
		key, err := loadKey(dir, "root")
		if err != nil {
			return err
		}
		raw, err := sign(root, key)
		clear(key)
		if err != nil {
			return err
		}
		if err = trust.ValidateAnchor(raw); err != nil {
			return err
		}
		catalog, err := generate(dir, "catalog")
		if err != nil {
			return err
		}
		p := v.Policy{ID: ID, Repo: v.Owner + ID, Key: catalog.Public().(ed25519.PublicKey), Targets: slices.Clone(targets), Profile: "portable-v1"}
		clear(catalog)
		policy, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if err = fsx.Write(filepath.Join(dir, "public", "root.json"), raw, 0600); err != nil {
			return err
		}
		return fsx.Write(filepath.Join(dir, "public", "policy.json"), policy, 0600)
	})
}

type Public struct {
	Anchor []byte
	Policy v.Policy
}

func (s vault) public() (Public, error) {
	if restricted(s.base, false) != nil || restricted(filepath.Join(s.home(), "public"), false) != nil {
		return Public{}, unsafeVault
	}
	if st, err := os.Lstat(s.home()); err != nil || !st.IsDir() {
		return Public{}, unsafeVault
	}
	root, err := fsx.Read(filepath.Join(s.home(), "public", "root.json"), 128<<10)
	if err != nil || trust.ValidateAnchor(root) != nil {
		return Public{}, unsafeVault
	}
	raw, err := fsx.Read(filepath.Join(s.home(), "public", "policy.json"), v.Limit)
	var p v.Policy
	if err != nil || safejson.Decode(raw, &p) != nil || p.Validate() != nil || p.Profile != "portable-v1" || p.ID != ID || !slices.Equal(p.Targets, targets) {
		return Public{}, unsafeVault
	}
	return Public{root, p}, nil
}

// Provision once. Exporting an existing public anchor never re-creates it.
func Provision(init bool, out string) (Public, error) {
	s, err := config()
	if err != nil {
		return Public{}, err
	}
	if init {
		if err = s.init(time.Now()); err != nil {
			return Public{}, err
		}
	}
	p, err := s.public()
	if err != nil {
		return Public{}, err
	}
	raw, err := json.Marshal(p.Policy)
	if err != nil {
		return Public{}, err
	}
	err = fsx.FreshDir(out, func(dir string) error {
		if err := os.WriteFile(filepath.Join(dir, "root.json"), p.Anchor, 0644); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "policy.json"), raw, 0644)
	})
	return p, err
}
