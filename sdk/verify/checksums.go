package verify

import "strings"

// ParseChecksums reads the two-space SHA-256 format used by the public release
// sets. Plain checksums do not authenticate a release or its builder.
func ParseChecksums(b []byte) (map[string]string, error) {
	if len(b) > Limit {
		return nil, failure(InvalidSchema)
	}
	names := map[string]string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		digest, name, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "  ")
		lower := strings.ToLower(name)
		if !ok || !ValidFile(name) || !ValidDigest(digest) || seen[lower] || lower == "sha256sums.txt" {
			return nil, failure(InvalidSchema)
		}
		seen[lower] = true
		names[name] = digest
	}
	return names, nil
}
