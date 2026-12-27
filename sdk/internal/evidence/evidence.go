// Package evidence carries observations between trusted in-process providers
// and the decision engine. A Reference describes a check. Only a Session
// contains the private, short-lived binding to a complete publication.
package evidence

import (
	"encoding/hex"
	"slices"
	"strings"
	"time"
)

const (
	Snapshot   = "trusted_snapshot"
	Ledger     = "release_ledger"
	Artifact   = "artifact_evidence"
	Public     = "public_release"
	Provenance = "build_provenance"
	Native     = "native_manifest"
	Host       = "host_inventory"
	Bridge     = "clip_transition"
	Trial      = "client_trial"
)

// Reference is safe to serialize. It is never accepted as an authorization.
type Reference struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Version  string `json:"version,omitempty"`
	Target   string `json:"target,omitempty"`
	Name     string `json:"name,omitempty"`
	Size     int64  `json:"size,omitempty"`
	SHA256   string `json:"sha256"`
	Revision string `json:"revision,omitempty"`
	Entry    string `json:"entry,omitempty"`
	Source   string `json:"source"`
}

func Revision(s string) bool {
	if len(s) != 40 || strings.ToLower(s) != s || s == strings.Repeat("0", 40) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

type Scope struct {
	Product, Repo, Policy, Catalog string
	Observed, Until                time.Time
}

// A Session cannot be created by decoding a saved report, even inside the
// module. Each collector seals one copy for this catalog, policy and clock.
type Session struct {
	scope Scope
	refs  []Reference
}

func Collect(scope Scope, refs []Reference) *Session {
	return &Session{scope: scope, refs: slices.Clone(refs)}
}

func (s *Session) Read() (Scope, []Reference) {
	if s == nil {
		return Scope{}, nil
	}
	return s.scope, slices.Clone(s.refs)
}
