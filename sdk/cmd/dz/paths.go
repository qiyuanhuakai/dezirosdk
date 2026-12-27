package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Resolve existing ancestors even when output directories do not yet exist.
// A report must never overwrite a catalog, a private trust store, an input plan
// or one of the artifacts being inspected.
func resolved(name string) (string, error) {
	p, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	var rest []string
	for {
		_, e := os.Lstat(p)
		if e == nil {
			real, e := filepath.EvalSymlinks(p)
			if e != nil {
				return "", e
			}
			for i := len(rest) - 1; i >= 0; i-- {
				real = filepath.Join(real, rest[i])
			}
			return real, nil
		}
		if !os.IsNotExist(e) || filepath.Dir(p) == p {
			return "", e
		}
		rest = append(rest, filepath.Base(p))
		p = filepath.Dir(p)
	}
}
func outside(name string, protected ...string) error {
	if name == "" {
		return nil
	}
	p, err := resolved(name)
	if err != nil {
		return err
	}
	for _, path := range protected {
		if path == "" {
			continue
		}
		root, err := resolved(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err == nil && (rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return errors.New("output or trust configuration overlaps protected inputs")
		}
	}
	return nil
}

func protectReport(name string, paths ...string) error {
	if name == "" {
		return nil
	}
	if info, err := os.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return errors.New("report must be a regular file")
	}
	return outside(name, paths...)
}
