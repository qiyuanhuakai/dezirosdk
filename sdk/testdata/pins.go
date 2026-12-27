// Package testdata exposes the four public metadata files used by the offline
// DezirClip download check. It embeds no binaries, signing keys or user files.
package testdata

import "embed"

//go:embed clip-v0.3.3/plan.json clip-v0.3.3/github.json clip-v0.3.3/stable.json clip-v0.3.3/native-stable.json
var metadata embed.FS

func ClipBridge(name string) ([]byte, error) {
	return metadata.ReadFile("clip-v0.3.3/" + name)
}
