package artifact

import (
	"bytes"
	"context"
	"crypto/sha1" // zsync protocol identifier only. Trust uses Minisign and pinned SHA-256.
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// ImageUpdate describes a signed AppImage and its expected companion file.
// The control data is not an installation permit or a verified delta.
type ImageUpdate struct {
	Asset     v.Asset `json:"asset"`
	Control   v.Asset `json:"control"`
	Arch      string  `json:"architecture"`
	Route     string  `json:"route"`
	BlockSize int     `json:"blockSize"`
}

// InspectAppImage authenticates a single bounded read and inspects the private
// copy afterwards. The caller supplies the exact expected route and compares
// BOTH measurements to the independent release inventory.
func InspectAppImage(ctx context.Context, path, tag, key, signature, arch, route, url string, control []byte) (ImageUpdate, error) {
	var r ImageUpdate
	if arch != "amd64" && arch != "arm64" || route == "" || len(route) >= 1024 || len(control) > v.Limit || !strings.HasSuffix(path, ".AppImage") {
		return r, errTarget
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	spool, err := fsx.Scratch()
	if err != nil {
		return r, err
	}
	defer spool.Close()
	id := sha1.New()
	a, err := measureSigned(ctx, path, tag, key, signature, io.MultiWriter(spool, id))
	if err != nil {
		return r, err
	}
	if err := checkImage(spool, a.Size, arch, route); err != nil {
		return r, err
	}
	block, err := checkControl(control, filepath.Base(path), url, a.Size, hex.EncodeToString(id.Sum(nil)))
	if err != nil {
		return r, err
	}
	r = ImageUpdate{Asset: a, Arch: arch, Route: route, BlockSize: block, Control: v.Asset{Name: a.Name + ".zsync", Size: int64(len(control)), SHA256: v.Digest(control)}}
	return r, ctx.Err()
}

// Type 2 AppImages use the ELF identification padding for the AI marker.
func checkImage(src io.ReaderAt, size int64, arch, route string) error {
	var hdr [64]byte
	if _, err := src.ReadAt(hdr[:], 0); err != nil || !bytes.Equal(hdr[8:11], []byte{'A', 'I', 2}) {
		return errFormat
	}
	le := binary.LittleEndian
	table := le.Uint64(hdr[40:])
	count := le.Uint16(hdr[60:])
	if le.Uint16(hdr[58:]) != 64 || count == 0 || count > 4096 || table < 64 || table > uint64(size) || uint64(count)*64 > uint64(size)-table || le.Uint16(hdr[62:]) >= count {
		return errFormat
	}
	f, err := elf.NewFile(src)
	if err != nil {
		return errFormat
	}
	defer f.Close()
	if f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || (f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN) ||
		arch == "amd64" && f.Machine != elf.EM_X86_64 || arch == "arm64" && f.Machine != elf.EM_AARCH64 {
		return errTarget
	}
	var found bool
	for _, section := range f.Sections {
		if section.Name != ".upd_info" {
			continue
		}
		if found || section.Type != elf.SHT_PROGBITS || section.Size != 1024 || section.FileSize != 1024 || section.Flags&elf.SHF_COMPRESSED != 0 || section.Offset < 64 || section.Offset > table || 1024 > table-section.Offset {
			return errFormat
		}
		var actual, want [1024]byte
		copy(want[:], route)
		if _, err := src.ReadAt(actual[:], int64(section.Offset)); err != nil || actual != want {
			return errTarget
		}
		found = true
	}
	if !found {
		return errTarget
	}
	return nil
}

var zsyncVersion = regexp.MustCompile(`^0\.6\.[0-9]+$`)
var lengths = regexp.MustCompile(`^[12],([1-4]),([1-9]|1[0-6])$`)

func checkControl(b []byte, name, url string, size int64, sha string) (int, error) {
	end := bytes.Index(b, []byte("\n\n"))
	if end <= 0 || end > 2048 || len(b) > v.Limit || size < 1 || size > v.MaxFile {
		return 0, errFormat
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(b[:end]), "\n") {
		k, val, ok := strings.Cut(line, ": ")
		if !ok || k == "" || val == "" || fields[k] != "" || strings.ContainsAny(line, "\r\x00") {
			return 0, errFormat
		}
		fields[k] = val
	}
	if len(fields) != 8 || !zsyncVersion.MatchString(fields["zsync"]) {
		return 0, errFormat
	}
	if _, err := time.Parse(time.RFC1123Z, fields["MTime"]); err != nil {
		return 0, errFormat
	}
	if fields["Filename"] != name || fields["URL"] != url {
		return 0, errTarget
	}
	if fields["Length"] != strconv.FormatInt(size, 10) {
		return 0, v.Failure{Code: v.SizeMismatch}
	}
	if fields["SHA-1"] != sha {
		return 0, v.Failure{Code: v.DigestMismatch}
	}
	match := lengths.FindStringSubmatch(fields["Hash-Lengths"])
	if match == nil || fields["Blocksize"] != "2048" && fields["Blocksize"] != "4096" {
		return 0, errFormat
	}
	block, _ := strconv.Atoi(fields["Blocksize"])
	weak, _ := strconv.Atoi(match[1])
	strong, _ := strconv.Atoi(match[2])
	if int64(len(b)-end-2) != (size+int64(block)-1)/int64(block)*int64(weak+strong) {
		return 0, v.Failure{Code: v.SizeMismatch}
	}
	return block, nil
}
