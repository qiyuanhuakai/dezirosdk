package scaffold

import (
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"testing"
)

func TestNamespace(t *testing.T) {
	for _, bad := range []string{"foo/bar", "a--b", "-x", "x-", ".", "not OK", "%20", "⌂", "QiyuanHuakai", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		if _, err := GitHub(bad, "notes"); err == nil {
			t.Fatal(bad)
		}
	}
	for _, who := range []string{"", "qiyuanhuakai", "Example-Team", "a"} {
		x, err := GitHub(who, "notes")
		if err != nil || x.Deziro != (who == "" || who == "qiyuanhuakai") {
			t.Fatal(x, err)
		}
		y, err := Read("notes", x.Repo, x.Module, x.InstallID)
		if err != nil || x != y {
			t.Fatal(x, y, err)
		}
		if _, err := Read("other", x.Repo, x.Module, x.InstallID); err == nil {
			t.Fatal("mixed ID")
		}
		if _, err := Read("notes", x.Repo, x.Module, x.InstallID+".other"); err == nil {
			t.Fatal("mixed install ID")
		}
		if _, err := Read("notes", x.Repo, x.Module+"/extra", x.InstallID); err == nil {
			t.Fatal("mixed module")
		}
		p := v.Policy{ID: "notes", Repo: x.Repo, Profile: "portable-v1"}
		if (p.ValidateMatrix() == nil) != x.Deziro {
			t.Fatal("scaffolding changed release trust", x)
		}
	}
}
