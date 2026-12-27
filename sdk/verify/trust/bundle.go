package trust

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Load reads a host-supplied anchor and policy separately from untrusted data.
// The policy file contains id, repo, key (Base64) and the exact target matrix.
func Load(rootFile, policyFile, stateDir string) (Config, error) {
	c := Config{StateDir: stateDir}
	root, err := fsx.Read(rootFile, maxRootBytes)
	if err != nil {
		return c, err
	}
	policy, err := fsx.Read(policyFile, verify.Limit)
	if err != nil {
		return c, err
	}
	if safejson.Decode(policy, &c.Policy) != nil {
		return c, invalid
	}
	c.InitialRoot = root
	return c, c.validate()
}

// ReadBundle reads an already materialized offline bundle, not a live TUF
// repository. The transport must not choose the anchor or the state directory.
func ReadBundle(dir string) (Bundle, error) {
	var b Bundle
	for name, dst := range map[string]*[]byte{
		"timestamp.json": &b.Timestamp, "snapshot.json": &b.Snapshot,
		"targets.json": &b.Targets, "catalog.json": &b.Catalog,
	} {
		data, err := fsx.Read(filepath.Join(dir, name), verify.Limit)
		if err != nil {
			return Bundle{}, err
		}
		*dst = data
	}
	roots := filepath.Join(dir, "roots")
	info, err := os.Lstat(roots)
	if os.IsNotExist(err) {
		return b, nil
	}
	if err != nil {
		return Bundle{}, err
	}
	if !info.IsDir() {
		return Bundle{}, invalid
	}
	entries, err := os.ReadDir(roots)
	if err != nil {
		return Bundle{}, err
	}
	if len(entries) > maxRoots {
		return Bundle{}, invalid
	}
	numbers := make([]int, 0, len(entries))
	for _, e := range entries {
		prefix, ok := strings.CutSuffix(e.Name(), ".root.json")
		n, err := strconv.Atoi(prefix)
		if !ok || err != nil || n <= 0 || strconv.Itoa(n) != prefix {
			return Bundle{}, invalid
		}
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	for _, n := range numbers {
		data, err := fsx.Read(filepath.Join(roots, strconv.Itoa(n)+".root.json"), maxRootBytes)
		if err != nil {
			return Bundle{}, err
		}
		if version, err := rootVersion(data); err != nil || version != int64(n) {
			return Bundle{}, invalid
		}
		b.Roots = append(b.Roots, data)
	}
	return b, nil
}

func FailureCode(err error) verify.Code {
	if errors.Is(err, os.ErrNotExist) {
		return verify.SourceUnavailable
	}
	if errors.Is(err, fsx.ErrTooLarge) {
		return verify.InvalidSchema
	}
	return verify.CodeOf(err)
}
