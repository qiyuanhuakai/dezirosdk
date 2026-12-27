// Package scaffold defines project names for generated MyGo applications.
// It grants no access to the Deziro signing or publishing infrastructure.
package scaffold

import (
	"regexp"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/mod/module"
)

type Identity struct {
	Module, Repo, InstallID string
	Deziro                  bool
}

var ownerRE = regexp.MustCompile(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`)

// GitHub keeps the historical Deziro IDs when no owner is supplied. For
// other projects the install ID is based on the owner's GitHub namespace.
func GitHub(owner, id string) (Identity, error) {
	if owner == "" {
		owner = strings.TrimSuffix(verify.Owner, "/")
	}
	if !verify.ValidID(id) || len(owner) > 39 || !ownerRE.MatchString(owner) {
		return Identity{}, verify.ErrInvalid
	}
	repo := owner + "/" + id
	if module.CheckPath("github.com/"+repo) != nil {
		return Identity{}, verify.ErrInvalid
	}
	official := owner+"/" == verify.Owner
	if !official && strings.EqualFold(owner+"/", verify.Owner) {
		return Identity{}, verify.ErrInvalid
	}
	install := "io.github." + strings.ToLower(owner) + "." + id
	if official {
		install = "moe.qiyuaner." + id
	}
	return Identity{Module: "github.com/" + repo, Repo: repo, InstallID: install, Deziro: official}, nil
}

// Read validates all three identity fields together, without inferring an
// owner from an untrusted URL or accepting alternate module path prefixes.
func Read(id, repo, mod, install string) (Identity, error) {
	owner, _, ok := strings.Cut(repo, "/")
	x, err := GitHub(owner, id)
	if !ok || err != nil || repo != x.Repo || mod != x.Module || install != x.InstallID {
		return Identity{}, verify.ErrInvalid
	}
	return x, nil
}
