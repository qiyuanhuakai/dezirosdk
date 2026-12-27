package project

import (
	"bytes"
	"slices"
	"text/template"
)

// Only include validated identifiers and preset names. Neither display names,
// local paths nor embedded update credentials belong in Markdown instructions.
func (p Plan) guide() ([]byte, error) {
	spec := p.Project
	t, err := template.New("README.md.tmpl").Funcs(template.FuncMap{
		"has": func(feature string) bool { return slices.Contains(spec.Capabilities, feature) },
	}).ParseFS(templates, "templates/README.md.tmpl")
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = t.Execute(&out, struct {
		ID, Module, InstallID, Preset, Mode string
	}{spec.ID, spec.Module, spec.InstallID, spec.Preset, p.DependencyMode})
	return out.Bytes(), err
}
