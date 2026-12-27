package clipplan

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestPinnedMetadata(t *testing.T) {
	p, err := Load(testdata.ClipBridge)
	if err != nil || p.PlanDigest != SHA256 || len(p.Files) != 53 || p.Index[0].Name != "stable.json" || p.Index[1].Name != "native-stable.json" || p.ReleaseID != 498288254 {
		t.Fatal(p.PlanDigest, p.ReleaseID, err)
	}
	for _, name := range []string{"plan.json", "github.json", "stable.json", "native-stable.json"} {
		t.Run(name, func(t *testing.T) {
			try := func(transform func([]byte) ([]byte, error)) error {
				_, err := Load(func(path string) ([]byte, error) {
					b, err := testdata.ClipBridge(path)
					if err != nil || path != name {
						return b, err
					}
					return transform(bytes.Clone(b))
				})
				return err
			}
			if err := try(func([]byte) ([]byte, error) { return nil, io.ErrUnexpectedEOF }); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatal(err)
			}
			if err := try(func(b []byte) ([]byte, error) { b[len(b)/2] ^= 1; return b, nil }); v.CodeOf(err) != v.DigestMismatch {
				t.Fatal(err)
			}
			if name == p.Index[0].Name || name == p.Index[1].Name {
				if err := try(func(b []byte) ([]byte, error) { return b[1:], nil }); v.CodeOf(err) != v.SizeMismatch {
					t.Fatal(err)
				}
			}
		})
	}
}
