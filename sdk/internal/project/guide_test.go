package project

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectGuide(t *testing.T) {
	for _, tc := range []struct {
		preset, version   string
		with              []string
		required, missing []string
	}{
		{"minimal", "", nil, []string{"main_test.go", ".github/workflows/check.yml"}, []string{"-tools", "go work", "workspace.go", "dezirosdk/sdk"}},
		{"desktop", "", nil, []string{"go work init .", "packaging/check.yml.example", "workspace.go"}, []string{"-tools", "-info"}},
		{"workbench", "", []string{"resident", "hybrid", "cli"}, []string{"-tools", "workbench.go", "resident.go", "hybrid.go", "-info"}, []string{"overlay.go"}},
		{"overlay", "v1.2.3", nil, []string{"-tools", "overlay.go", ".github/workflows/check.yml", "go.mod"}, []string{"go work", "check.yml.example"}},
	} {
		t.Run(tc.preset, func(t *testing.T) {
			plan, err := Prepare(Options{Owner: "Sample-Team", ID: "example-app", Name: "![image](https://invalid.example)", Preset: tc.preset, With: tc.with, SDKVersion: tc.version, Dest: filepath.Join(t.TempDir(), "app")})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := plan.guide()
			if err != nil {
				t.Fatal(err)
			}
			got := string(raw)
			for _, token := range append(tc.required, "github.com/Sample-Team/example-app", "io.github.sample-team.example-app", "go test ./...", "go run . -snapshot preview.png", "[MITNC-1.0](LICENSE-Deziro-Native-Kit.txt)") {
				if !strings.Contains(got, token) {
					t.Errorf("missing %q", token)
				}
			}
			for _, token := range append(tc.missing, "invalid.example", plan.Destination, plan.Kit, "<no value>") {
				if strings.Contains(got, token) {
					t.Errorf("unwanted %q", token)
				}
			}
			if !strings.HasSuffix(got, "\n") {
				t.Error("missing final newline")
			}
		})
	}
}
