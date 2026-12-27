// Package artifact inspects portable archives at build time without executing
// their contents or extracting paths supplied by the archive.
package artifact

import (
	"bytes"
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/mod/module"
)

type Binary struct {
	Entry    string   `json:"entry"`
	Size     int64    `json:"size"`
	SHA256   string   `json:"sha256"`
	OS       string   `json:"os"`
	Arch     []string `json:"architectures"`
	Program  string   `json:"program,omitempty"`
	Module   string   `json:"module,omitempty"`
	Version  string   `json:"version,omitempty"`
	Revision string   `json:"revision,omitempty"`
	Modified *bool    `json:"modified,omitempty"`
}

var errTarget = verify.Failure{Code: verify.TargetMismatch}
var errFormat = verify.Failure{Code: verify.InvalidSchema}

// CheckPortableBuild applies the same clean-build rules at release audit and
// after staging. A build matrix may additionally constrain the exact program.
func (b Binary) CheckPortableBuild(id, tag, revision, entry, program string) error {
	root := verify.ModulePrefix + id
	rev, err := hex.DecodeString(revision)
	if !verify.ValidID(id) || !verify.ValidTag(tag) || err != nil || len(rev) != 20 || hex.EncodeToString(rev) != revision || !verify.ValidFile(entry) ||
		b.Entry != entry || b.Revision != revision || b.Module != root || module.CheckImportPath(b.Program) != nil ||
		b.Program != root && !strings.HasPrefix(b.Program, root+"/") ||
		program != "" && b.Program != program || strings.TrimSuffix(b.Version, "+dirty") != tag {
		return errTarget
	}
	if b.Modified == nil || *b.Modified || b.Version != tag {
		return verify.Failure{Code: verify.ProofMissing}
	}
	return nil
}

func format(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("MZ")):
		return "windows"
	case bytes.HasPrefix(b, []byte("\x7fELF")):
		return "linux"
	case bytes.HasPrefix(b, []byte("\xcf\xfa\xed\xfe")), bytes.HasPrefix(b, []byte("\xca\xfe\xba\xbe")):
		return "darwin"
	}
	return ""
}

func inspectBinary(reader io.ReaderAt, name, osName string) (Binary, error) {
	b := Binary{Entry: name, OS: osName}
	switch osName {
	case "windows":
		f, err := pe.NewFile(reader)
		if err != nil {
			return b, errFormat
		}
		defer f.Close()
		if _, ok := f.OptionalHeader.(*pe.OptionalHeader64); !ok || f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 || f.Characteristics&pe.IMAGE_FILE_DLL != 0 || len(f.Sections) == 0 {
			return b, errTarget
		}
		switch f.Machine {
		case pe.IMAGE_FILE_MACHINE_AMD64:
			b.Arch = []string{"amd64"}
		case pe.IMAGE_FILE_MACHINE_ARM64:
			b.Arch = []string{"arm64"}
		default:
			return b, errTarget
		}
	case "linux":
		f, err := elf.NewFile(reader)
		if err != nil {
			return b, errFormat
		}
		defer f.Close()
		if f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN || f.Entry == 0 || f.OSABI != elf.ELFOSABI_NONE && f.OSABI != elf.ELFOSABI_LINUX {
			return b, errTarget
		}
		switch f.Machine {
		case elf.EM_X86_64:
			b.Arch = []string{"amd64"}
		case elf.EM_AARCH64:
			b.Arch = []string{"arm64"}
		default:
			return b, errTarget
		}
	case "darwin":
		add := func(f *macho.File) error {
			if f.Type != macho.TypeExec || f.Magic != macho.Magic64 || len(f.Sections) == 0 {
				return errTarget
			}
			switch f.Cpu {
			case macho.CpuAmd64:
				b.Arch = append(b.Arch, "amd64")
			case macho.CpuArm64:
				b.Arch = append(b.Arch, "arm64")
			default:
				return errTarget
			}
			return nil
		}
		fat, err := macho.NewFatFile(reader)
		if errors.Is(err, macho.ErrNotFat) {
			f, err := macho.NewFile(reader)
			if err != nil {
				return b, errFormat
			}
			defer f.Close()
			if err := add(f); err != nil {
				return b, err
			}
		} else {
			if err != nil {
				return b, errFormat
			}
			defer fat.Close()
			if len(fat.Arches) != 2 {
				return b, errTarget
			}
			// buildinfo.Read on a fat image exposes only one slice. Inspect
			// each architecture separately and require a shared build identity.
			for i, a := range fat.Arches {
				if a.Cpu != a.File.Cpu || add(a.File) != nil {
					return b, errTarget
				}
				part := Binary{OS: b.OS, Arch: []string{b.Arch[i]}}
				if err := part.readBuild(io.NewSectionReader(reader, int64(a.Offset), int64(a.Size))); err != nil {
					return b, err
				}
				if i == 0 {
					b.Module, b.Program, b.Version, b.Revision, b.Modified = part.Module, part.Program, part.Version, part.Revision, part.Modified
				} else if !b.sameBuild(part) {
					return b, errTarget
				}
			}
			slices.Sort(b.Arch)
			if !slices.Equal(b.Arch, []string{"amd64", "arm64"}) {
				return b, errTarget
			}
			return b, nil
		}
	default:
		return b, errTarget
	}
	if err := b.readBuild(reader); err != nil {
		return b, err
	}
	return b, nil
}

func (b Binary) sameBuild(other Binary) bool {
	return b.Program == other.Program && b.Module == other.Module && b.Version == other.Version &&
		b.Revision == other.Revision && (b.Modified == nil && other.Modified == nil ||
		b.Modified != nil && other.Modified != nil && *b.Modified == *other.Modified)
}

func (b *Binary) readBuild(reader io.ReaderAt) error {
	if info, err := buildinfo.Read(reader); err == nil {
		b.Module, b.Program, b.Version = info.Main.Path, info.Path, info.Main.Version
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				b.Revision = s.Value
			case "vcs.modified":
				modified := s.Value != "false"
				b.Modified = &modified
			case "GOOS":
				if s.Value != b.OS {
					return errTarget
				}
			case "GOARCH":
				if !slices.Contains(b.Arch, s.Value) {
					return errTarget
				}
			}
		}
	}
	return nil
}

func (b Binary) matches(target string) bool {
	platform := strings.TrimSuffix(strings.TrimSuffix(target, "-portable"), "-mygo")
	if platform == "darwin-universal" {
		return b.OS == "darwin" && slices.Equal(b.Arch, []string{"amd64", "arm64"})
	}
	return len(b.Arch) == 1 && platform == strings.Join([]string{b.OS, b.Arch[0]}, "-")
}
