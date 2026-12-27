package verify

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"golang.org/x/mod/semver"
)

const Build = "0.2.0-dev.2"
const PolicyVersion = "deziro.v1.2"

type Action string
type Status string
type Code string

const (
	Inspect  Action = "inspect"
	Discover Action = "discover"
	Publish  Action = "publish"
	Stage    Action = "stage"

	Allow    Status = "allow"
	Deny     Status = "deny"
	Pending  Status = "pending"
	NoChange Status = "no_change"

	OK                Code = "OK"
	Current           Code = "CURRENT"
	WaitForStable     Code = "WAIT_FOR_STABLE"
	NoTarget          Code = "NO_TARGET"
	SourceUnavailable Code = "SOURCE_UNAVAILABLE"
	MirrorUnavailable Code = "MIRROR_UNAVAILABLE"
	StorageError      Code = "STORAGE_ERROR"
	CacheBusy         Code = "CACHE_BUSY"
	HostBusy          Code = "HOST_BUSY"
	ConsentRequired   Code = "CONSENT_REQUIRED"
	RecoveryRequired  Code = "RECOVERY_REQUIRED"
	CacheFull         Code = "CACHE_FULL"
	RateLimited       Code = "RATE_LIMITED"
	InvalidSchema     Code = "INVALID_SCHEMA"
	BadSignature      Code = "BAD_SIGNATURE"
	ProofMissing      Code = "PROOF_MISSING"
	Expired           Code = "EXPIRED"
	ClockUncertain    Code = "CLOCK_UNCERTAIN"
	CatalogRollback   Code = "CATALOG_ROLLBACK"
	CatalogConflict   Code = "CATALOG_CONFLICT"
	TargetMismatch    Code = "TARGET_MISMATCH"
	DigestMismatch    Code = "DIGEST_MISMATCH"
	SizeMismatch      Code = "SIZE_MISMATCH"
	VersionConflict   Code = "VERSION_CONFLICT"
	ManagedInstall    Code = "MANAGED_INSTALL"
	ManualMigration   Code = "MANUAL_MIGRATION"
	BridgeRequired    Code = "BRIDGE_REQUIRED"
	SessionStale      Code = "SESSION_STALE"
	PolicyChanged     Code = "POLICY_CHANGED"
	Cancelled         Code = "CANCELLED"
	ConfigError       Code = "CONFIG_ERROR"
)

type Failure struct{ Code Code }

func (e Failure) Error() string { return string(e.Code) }
func (e Failure) Unwrap() error {
	switch e.Code {
	case Expired:
		return ErrExpired
	case NoTarget, WaitForStable:
		return ErrNoTarget
	case DigestMismatch, SizeMismatch:
		return ErrIntegrity
	case SourceUnavailable, MirrorUnavailable, RateLimited:
		return ErrUnavailable
	case Cancelled:
		return context.Canceled
	case StorageError, CacheBusy, CacheFull, HostBusy, ConsentRequired, RecoveryRequired:
		return nil
	default:
		return ErrInvalid
	}
}
func failure(code Code) error { return Failure{Code: code} }
func CodeOf(err error) Code {
	var f Failure
	switch {
	case err == nil:
		return OK
	case errors.As(err, &f):
		return f.Code
	case errors.Is(err, context.Canceled):
		return Cancelled
	case errors.Is(err, context.DeadlineExceeded):
		return SourceUnavailable
	case errors.Is(err, ErrExpired):
		return Expired
	case errors.Is(err, ErrUnavailable):
		return SourceUnavailable
	case errors.Is(err, ErrNoTarget):
		return NoTarget
	case errors.Is(err, ErrInvalid):
		return InvalidSchema
	case errors.Is(err, ErrIntegrity):
		return DigestMismatch
	}
	return ConfigError
}

// Policy comes from the host/registry, never the feed. Targets is the allowed
// matrix. An empty matrix is supported only for v1 callers without a registry.
type Policy struct {
	ID      string            `json:"id"`
	Repo    string            `json:"repo"`
	Profile string            `json:"profile,omitempty"`
	Key     ed25519.PublicKey `json:"key"`
	Targets []string          `json:"targets,omitempty"`
}

func V1(id string, key ed25519.PublicKey) Policy { return Policy{ID: id, Repo: Owner + id, Key: key} }
func ValidProfile(profile string) bool {
	switch profile {
	case "portable-v1", "discovery-v1", "mygo-v1", "manifest-proof-v1", "sigstore-v1", "hybrid-v1":
		return true
	}
	return false
}

// ValidateMatrix also applies to pending registrations without a public key.
func (p Policy) ValidateMatrix() error {
	if !ValidID(p.ID) || p.Repo != Owner+p.ID || p.Profile != "" && !ValidProfile(p.Profile) {
		return failure(InvalidSchema)
	}
	// DezirClip's portable archives are for its separate dzc command.
	// They must never acquire the app/native identity of a GUI update.
	// Untyped v1 readers still need to inspect the original CLI artifacts.
	if p.ID == clipprofile.ID && p.Profile == "portable-v1" {
		return failure(TargetMismatch)
	}
	seen := map[string]bool{}
	for _, t := range p.Targets {
		if !ValidTarget(t) || seen[t] {
			return failure(InvalidSchema)
		}
		if p.Profile == "portable-v1" && !strings.HasSuffix(t, "-portable") ||
			(p.Profile == "manifest-proof-v1" || p.Profile == "mygo-v1") && !strings.HasSuffix(t, "-mygo") && !strings.HasSuffix(t, "-managed") {
			return failure(TargetMismatch)
		}
		seen[t] = true
	}
	return nil
}
func (p Policy) Validate() error {
	if len(p.Key) != ed25519.PublicKeySize {
		return failure(InvalidSchema)
	}
	return p.ValidateMatrix()
}
func (p Policy) Digest() string {
	p.Targets = slices.Clone(p.Targets)
	slices.Sort(p.Targets)
	raw, _ := json.Marshal(p)
	version := PolicyVersion
	if p.ID == clipprofile.ID {
		version += "/mygo-after-" + clipprofile.FinalTauri
	}
	return Digest(append([]byte(version+"\n"), raw...))
}

type Request struct {
	// Publication is supplied only by the release pipeline, never a JSON report.
	Publication     *evidence.Session `json:"-"`
	Action          Action
	Policy          Policy
	Catalog         []byte
	Current, Target string
	Preview         bool
	Now             time.Time
}
type Subject struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"`
	Target  string `json:"target,omitempty"`
	Version string `json:"version,omitempty"`
	Asset   *Asset `json:"asset,omitempty"`
}

// Decision is diagnostic data. It is not a download or installer capability.
type Decision struct {
	EngineBuild   string        `json:"engineBuild"`
	PolicyDigest  string        `json:"policyDigest"`
	CatalogDigest string        `json:"catalogDigest"`
	Action        Action        `json:"action"`
	Status        Status        `json:"status"`
	Code          Code          `json:"code"`
	FailedCheck   string        `json:"failedCheck,omitempty"` // Publication diagnostic only. Never an input to authorization.
	Subject       Subject       `json:"subject"`
	ValidUntil    *time.Time    `json:"validUntil,omitempty"`
	Missing       []string      `json:"missing,omitempty"`
	Evidence      []EvidenceRef `json:"evidence,omitempty"`
}
type Engine struct{}

// Evaluate distinguishes v1 catalog inspection from publication. Only inspect
// and discover can allow an action based solely on a v1 signed catalog.
func (Engine) Evaluate(ctx context.Context, q Request) (Decision, error) {
	return evaluate(ctx, q, nil)
}

// Review authenticates the original payloads once. A review of a pending
// publication can be used to check assets but never to authorize publication.
// Discoveries still apply their own current time, version and channel.
func (Engine) Review(ctx context.Context, q Request) (Decision, *CatalogView, error) {
	var view CatalogView
	d, err := evaluate(ctx, q, &view)
	if err != nil || len(view.records) == 0 || d.Status != Allow && d.Status != Pending {
		return d, nil, err
	}
	return d, &view, nil
}

// CatalogView retains only verified data. JSON reports and externally modified
// copies of the records cannot create or alter a usable view.
type CatalogView struct {
	records []Release
	base    Decision
}

func (c *CatalogView) Records() []Release {
	if c == nil {
		return nil
	}
	out := slices.Clone(c.records)
	for i := range out {
		out[i].Targets = maps.Clone(out[i].Targets)
	}
	return out
}

// Selection is a process-local, read-only v1 selection, never install authority.
type Selection struct {
	id, version, target string
	file                Asset
	expires             time.Time
}

func (s Selection) Release() (Release, string) {
	if s.id == "" {
		return Release{}, ""
	}
	return Release{Schema: 1, ID: s.id, Version: s.version, Expires: s.expires, Targets: map[string]Asset{s.target: s.file}}, s.target
}

// Select applies the caller's earlier deadline (e.g. a TUF role's expiry).
// Only an inspected catalog can be used as a cached selection source.
func (c *CatalogView) Select(ctx context.Context, current, target string, preview bool, now, deadline time.Time) (Selection, Decision, error) {
	if c == nil || len(c.records) == 0 || c.base.Action != Inspect {
		return Selection{}, Decision{Action: Discover, Status: Deny, Code: InvalidSchema}, nil
	}
	d := c.base
	d.Action = Discover
	d.Subject.Target = target
	if err := ctx.Err(); err != nil {
		d.Code = Cancelled
		return Selection{}, d, err
	}
	if now.IsZero() {
		d.Code = ClockUncertain
		return Selection{}, d, nil
	}
	if !ValidTarget(target) || !ValidVersion(current) {
		return Selection{}, d, nil
	}
	if !deadline.IsZero() && !now.Before(deadline) {
		d.Code = Expired
		return Selection{}, d, nil
	}
	d = selectOffer(d, Request{Current: current, Target: target, Preview: preview, Now: now}, c.records)
	if !deadline.IsZero() && d.ValidUntil != nil && deadline.Before(*d.ValidUntil) {
		d.ValidUntil = &deadline
	}
	if d.Status != Allow {
		return Selection{}, d, nil
	}
	return Selection{d.Subject.ID, d.Subject.Version, target, *d.Subject.Asset, *d.ValidUntil}, d, nil
}

func evaluate(ctx context.Context, q Request, view *CatalogView) (Decision, error) {
	d := Decision{EngineBuild: Build, Action: q.Action, Status: Deny, Code: InvalidSchema,
		PolicyDigest: q.Policy.Digest(), Subject: Subject{ID: q.Policy.ID, Repo: q.Policy.Repo, Target: q.Target}}
	if q.Action == Publish {
		d.FailedCheck = "catalog"
	}
	if ctx.Err() != nil {
		d.Code = Cancelled
		return d, ctx.Err()
	}
	if len(q.Catalog) > Limit {
		return d, nil
	}
	d.CatalogDigest = Digest(q.Catalog)
	if q.Now.IsZero() {
		d.Code = ClockUncertain
		return d, nil
	}
	switch q.Action {
	case Discover:
		if !ValidTarget(q.Target) || !ValidVersion(q.Current) {
			return d, nil
		}
	case Inspect, Publish:
		if q.Current != "" || q.Target != "" || q.Preview {
			return d, nil
		}
	default:
		return d, nil
	}
	_, records, err := Parse(q.Catalog, q.Policy)
	if err != nil {
		d.Code = CodeOf(err)
		return d, nil
	}
	if ctx.Err() != nil {
		d.Code = Cancelled
		return d, ctx.Err()
	}
	if q.Action == Discover {
		return selectOffer(d, q, records), nil
	}
	if view != nil {
		view.base = d
		view.records = records
	}
	// For an active product, each declared target must have live coverage.
	until := map[string]time.Time{}
	for _, r := range records {
		for t := range r.Targets {
			if r.Expires.After(until[t]) {
				until[t] = r.Expires
			}
		}
	}
	for _, t := range q.Policy.Targets {
		if _, ok := until[t]; !ok {
			d.Code = NoTarget
			return d, nil
		}
	}
	for _, end := range until {
		if !q.Now.Before(end) {
			if len(q.Policy.Targets) > 0 {
				d.Code = Expired
				d.ValidUntil = nil
				return d, nil
			}
			continue
		}
		if d.ValidUntil == nil || end.Before(*d.ValidUntil) {
			v := end.UTC()
			d.ValidUntil = &v
		}
	}
	if d.ValidUntil == nil {
		d.Code = Expired
		return d, nil
	}
	if q.Action == Publish {
		return publish(q, d, records), nil
	}
	d.Status, d.Code = Allow, OK
	return d, nil
}

func selectOffer(d Decision, q Request, records []Release) Decision {
	var best *Release
	expired, preview := false, false
	for i := range records {
		r := &records[i]
		if _, ok := r.Targets[q.Target]; !ok {
			continue
		}
		if !q.Now.Before(r.Expires) {
			expired = true
			continue
		}
		if !q.Preview && semver.Prerelease(r.Version) != "" {
			preview = true
			continue
		}
		if best == nil || semver.Compare(r.Version, best.Version) > 0 {
			best = r
		}
	}
	if best == nil {
		switch {
		case preview:
			d.Status, d.Code = NoChange, WaitForStable
		case expired:
			d.Code = Expired
		default:
			d.Status, d.Code = NoChange, NoTarget
		}
		return d
	}
	end := best.Expires.UTC()
	d.ValidUntil = &end
	if semver.Compare(best.Version, Version(q.Current)) <= 0 {
		d.Status, d.Code = NoChange, Current
		if !q.Preview && semver.Prerelease(Version(q.Current)) != "" {
			d.Code = WaitForStable
		}
		return d
	}
	asset := best.Targets[q.Target]
	d.Subject.Version, d.Subject.Asset = best.Version, &asset
	d.Status, d.Code = Allow, OK
	return d
}
