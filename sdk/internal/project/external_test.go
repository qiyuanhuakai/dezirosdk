package project

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestExternalPresets(t *testing.T) {
	o := Options{Owner: "Sample-Team", ID: "sketchpad", Name: "Sketch Pad", Dest: filepath.Join(t.TempDir(), "pad")}
	for preset := range presets {
		o.Preset = preset
		plan, err := Prepare(o)
		p := plan.Project
		if err != nil || p.Repo != "Sample-Team/sketchpad" || p.Docs != "https://github.com/Sample-Team/sketchpad#readme" ||
			p.InstallID != "io.github.sample-team.sketchpad" || p.Module != "github.com/Sample-Team/sketchpad" ||
			p.Policy != "disabled" || p.UpdateProtocol != "" || slices.Contains(p.Capabilities, "updates") || len(p.Targets) != 6 {
			t.Fatal(p, err)
		}
	}
	o.Preset = "desktop"
	o.TrustRoot = "unexpected"
	if _, err := Prepare(o); err == nil {
		t.Fatal("accepted Deziro anchor")
	}
	o.TrustRoot = ""
	o.Key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if _, err := Prepare(o); err == nil {
		t.Fatal("accepted external key for official updates")
	}
}
