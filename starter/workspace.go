package main

import (
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

// The draft outlives tab and theme changes, but is never put in settings.
func workspace() func(*ui.Context, controls.Kit, locale) {
	draft := ui.NewSignal("")
	return func(c *ui.Context, k controls.Kit, l locale) {

		k.Card(c).Style(s.Width(s.Fill), s.Padding(21), s.Gap(15)).Children(func() {
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				ui.Text(l.text("counter")).Style(s.FontSize(20), s.FontWeight(650))
				ui.Spacer()
				k.Button(c, controls.ButtonOptions{Label: l.text("clear")}).Disabled(func() bool { return draft.Get() == "" }).OnClick(func() { draft.Set("") })
			})
			input := k.TextArea(c, draft, controls.FieldOptions{Label: l.text("field"), Placeholder: l.text("placeholder")})
			input.Style(s.Width(s.Fill), s.Height(98), s.Padding(12, 14), s.FontSize(16))
			ui.Row().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
				metric := func(label string, count func(string) int) {
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
						ui.Text(func() string { return strconv.Itoa(count(draft.Get())) }).Style(s.TextColor(func() s.Color { return k.Theme(c).Accent }), s.FontSize(25), s.FontWeight(650))
						ui.Text(l.text(label)).Style(s.FontSize(13), s.TextColor(func() s.Color { return k.Theme(c).TextMuted }))
					})
				}
				metric("runes", utf8.RuneCountInString)
				metric("bytes", func(s string) int { return len(s) })
				metric("lines", func(s string) int {
					if s == "" {
						return 0
					}
					return 1 + strings.Count(s, "\n")
				})
			})
		})
	}
}
