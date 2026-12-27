// Command pack writes deterministic ZIPs from an isolated staging tree and
// immediately reads each entry back. Only the caller's explicit file list is
// copied to this tree. No symlink or executable from outside it is followed.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const prefix = "deziro-kit/"
const limit = 256 << 20

// Preserve the Unix execute bit even for ZIPs built on Windows. A path
// elsewhere in the kit must never gain it from archive metadata.
func distributionMode(name string) fs.FileMode {
	switch strings.TrimSuffix(name, ".exe") {
	case "bin/dz", "bin/dzfeed", "bin/dzproof", "bin/DeziroStarter", "bin/DeziroWorkbench":
		return 0755
	}
	return 0644
}

type entry struct {
	name   string
	mode   fs.FileMode
	digest [32]byte
	size   int64
}

func gather(root string) ([]entry, error) {
	var entries []entry
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		key := strings.ToLower(name)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > limit || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\r\n") || seen[key] || key == "kit-sha256sums.txt" {
			return fmt.Errorf("invalid input %q", name)
		}
		seen[key] = true
		mode := distributionMode(name)
		entries = append(entries, entry{name: name, mode: mode, size: info.Size()})
		return nil
	})
	if len(entries) == 0 && err == nil {
		err = errors.New("empty input")
	}
	return entries, err
}
func add(z *zip.Writer, e entry, data []byte) error {
	header := zip.FileHeader{Name: prefix + e.name, Method: zip.Deflate}
	header.SetMode(e.mode)
	header.Modified = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	next, err := z.CreateHeader(&header)
	if err != nil {
		return err
	}
	_, err = next.Write(data)
	return err
}
func pack(dir, dst string) error {
	entries, err := gather(dir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	defer file.Close()
	z := zip.NewWriter(file)
	var sums strings.Builder
	for i, e := range entries {
		data, err := root.ReadFile(filepath.FromSlash(e.name))
		if err != nil {
			return err
		}
		if int64(len(data)) != e.size {
			return errors.New("staging tree changed")
		}
		if err := add(z, e, data); err != nil {
			return err
		}
		entries[i].digest = sha256.Sum256(data)
		fmt.Fprintf(&sums, "%x  %s\n", entries[i].digest, e.name)
	}
	list := []byte(sums.String())
	manifest := entry{"KIT-SHA256SUMS.txt", 0644, sha256.Sum256(list), int64(len(list))}
	if err = add(z, manifest, list); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	check, err := zip.OpenReader(dst)
	if err != nil {
		return err
	}
	defer check.Close()
	entries = append(entries, manifest)
	if len(check.File) != len(entries) {
		return errors.New("entry count changed")
	}
	for i, e := range entries {
		f := check.File[i]
		if f.Name != prefix+e.name || f.Mode().Perm() != e.mode || int64(f.UncompressedSize64) != e.size {
			return errors.New("invalid archive index")
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(in, e.size+1))
		if ce := in.Close(); err == nil {
			err = ce
		}
		if err != nil {
			return err
		}
		if sha256.Sum256(raw) != e.digest {
			return fmt.Errorf("digest mismatch for %s", e.name)
		}
	}
	fmt.Printf("Verified %d entries in %s\n", len(entries), filepath.Base(dst))
	return nil
}
func main() {
	if len(os.Args) == 4 && os.Args[1] == "--unpack" {
		if err := unpack(os.Args[2], os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: go run scripts/pack.go STAGE DEST.zip")
		os.Exit(2)
	}
	if err := pack(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// unpack is used only by the local distribution check. It accepts a fresh
// directory and regular files in the kit namespace, with bounded expansion.
func unpack(src, dst string) error {
	archive, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer archive.Close()
	if len(archive.File) == 0 || len(archive.File) > 2048 {
		return errors.New("invalid file count")
	}
	if err := os.Mkdir(dst, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer root.Close()
	seen := map[string]bool{}
	var total uint64
	for _, f := range archive.File {
		name, ok := strings.CutPrefix(f.Name, prefix)
		key := strings.ToLower(name)
		local, err := filepath.Localize(name)
		if err != nil || !ok || !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\r\n") ||
			!f.Mode().IsRegular() || f.Mode().Perm() != distributionMode(name) || seen[key] || f.UncompressedSize64 > limit {
			return errors.New("invalid archive entry")
		}
		seen[key] = true
		total += f.UncompressedSize64
		if total > limit {
			return errors.New("kit extraction limit exceeded")
		}
		if err := root.MkdirAll(filepath.Dir(local), 0700); err != nil {
			return err
		}
		reader, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(reader, int64(f.UncompressedSize64)+1))
		if closeErr := reader.Close(); err == nil {
			err = closeErr
		}
		if err != nil || uint64(len(data)) != f.UncompressedSize64 {
			return errors.New("archive size or checksum mismatch")
		}
		mode := distributionMode(name) & 0700
		out, err := root.OpenFile(local, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}
