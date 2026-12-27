// Package verify is the UI-independent authority for Deziro product identities,
// signed catalogs and action-scoped update decisions.
package verify

import (
	"crypto/ed25519"
	"encoding/base64"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const ModulePrefix = "github.com/qiyuanhuakai/"
const Owner = "qiyuanhuakai/"

var (
	idRE     = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	deviceRE = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)
	fileRE   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,199}$`)
	targetRE = regexp.MustCompile(`^(windows|linux|darwin)-(amd64|arm64)-(portable|mygo|setup|appimage|deb|rpm|dmg|managed)$`)
)

// ValidID is used for registration, paths, signing and verification on every OS.
func ValidID(id string) bool {
	if !idRE.MatchString(id) || strings.HasSuffix(id, "-") || deviceRE.MatchString(id) {
		return false
	}
	switch id {
	case "deziro", "deziro-update", "deziro-ui", "deziro-release", "deziro-app", "deziro-native-template", "dezirosdk":
		return false
	}
	return module.CheckPath(ModulePrefix+id) == nil
}

func ValidName(s string) bool {
	if !utf8.ValidString(s) || strings.TrimSpace(s) != s || s == "" || utf8.RuneCountInString(s) > 80 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' {
			return false
		}
	}
	return true
}

func PublicKey(encoded string) (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != ed25519.PublicKeySize || base64.StdEncoding.EncodeToString(key) != encoded {
		return nil, ErrInvalid
	}
	return ed25519.PublicKey(key), nil
}

func Version(s string) string { return "v" + strings.TrimPrefix(s, "v") }
func ValidVersion(s string) bool {
	v := Version(s)
	return semver.IsValid(v) && semver.Canonical(v) == v
}
func ValidTag(s string) bool { return strings.HasPrefix(s, "v") && ValidVersion(s) }
func ValidFile(s string) bool {
	return fileRE.MatchString(s) && !strings.HasSuffix(s, ".") && !deviceRE.MatchString(s)
}
func ValidTarget(s string) bool {
	if !targetRE.MatchString(s) {
		return false
	}
	switch strings.Split(s, "-")[2] {
	case "deb", "rpm", "appimage":
		return strings.HasPrefix(s, "linux-")
	case "dmg":
		return strings.HasPrefix(s, "darwin-")
	}
	return true
}

// Conflicting explicit labels invalidate a record. A matching file name alone
// never counts as binary architecture evidence.
func matchesName(target, name string) bool {
	if strings.HasSuffix(target, "-mygo") {
		return name == "update-"+strings.TrimSuffix(target, "-mygo")+".json"
	}
	parts := strings.Split(target, "-")
	lower := strings.ReplaceAll(strings.ToLower(name), "x86_64", "amd64")
	for _, tok := range strings.FieldsFunc(lower, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == '+' }) {
		switch tok {
		case "windows", "win", "win32":
			if parts[0] != "windows" {
				return false
			}
		case "darwin", "macos", "osx":
			if parts[0] != "darwin" {
				return false
			}
		case "linux":
			if parts[0] != "linux" {
				return false
			}
		case "amd64", "x64":
			if parts[1] != "amd64" {
				return false
			}
		case "arm64", "aarch64":
			if parts[1] != "arm64" {
				return false
			}
		case "universal", "i386", "386", "armv7":
			return false
		}
	}
	return true
}
