// Package update checks signed Deziro releases without depending on a GUI.
// All v1 policy decisions are made by the verify subpackage.
package update

import (
	"context"
	"crypto/ed25519"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const Limit = verify.Limit
const MaxFile = verify.MaxFile

var (
	ErrInvalid     = verify.ErrInvalid
	ErrNoTarget    = verify.ErrNoTarget
	ErrExpired     = verify.ErrExpired
	ErrUnavailable = verify.ErrUnavailable
	ErrIntegrity   = verify.ErrIntegrity
)

type Asset = verify.Asset
type Release = verify.Release
type Envelope = verify.Envelope
type Catalog = verify.Catalog

func ValidID(s string) bool                                    { return verify.ValidID(s) }
func ValidVersion(s string) bool                               { return verify.ValidVersion(s) }
func version(s string) string                                  { return verify.Version(s) }
func Sign(r Release, key ed25519.PrivateKey) (Envelope, error) { return verify.Sign(r, key) }

type Request struct {
	ID, Current, Target string
	Preview             bool
	Key                 ed25519.PublicKey
}

func (q Request) validate() error {
	if verify.V1(q.ID, q.Key).Validate() != nil || !verify.ValidVersion(q.Current) || !verify.ValidTarget(q.Target) {
		return ErrInvalid
	}
	return nil
}

type Offer struct {
	r      Release
	a      Asset
	target string
	native *nativeState
}

func (o Offer) Version() string       { return o.r.Version }
func (o Offer) File() Asset           { return o.a }
func (o Offer) Target() string        { return o.target }
func (o Offer) ValidUntil() time.Time { return o.r.Expires }
func (o Offer) Page() string {
	return "https://github.com/" + verify.Owner + o.r.ID + "/releases/tag/" + o.r.Version
}
func (o Offer) prefix() string {
	return "https://github.com/" + verify.Owner + o.r.ID + "/releases/download/" + o.r.Version + "/"
}
func (o Offer) URL() string { return o.prefix() + o.a.Name }

// FromSelection constructs an offer from the core's opaque selection without
// decoding the catalog again. There is no conversion from a JSON report.
func FromSelection(s verify.Selection) (*Offer, error) {
	r, target := s.Release()
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return &Offer{r: r, a: r.Targets[target], target: target, native: &nativeState{}}, nil
}

// Select retains the 0.1 API. Call Evaluate when distinguishing WAIT_FOR_STABLE
// from a missing platform matters.
func Select(data []byte, q Request, now time.Time) (*Offer, error) {
	o, _, err := Evaluate(context.Background(), data, q, now)
	return o, err
}

// Evaluate returns the same diagnostic as dz verify and a private, typed offer
// only when the discover action is allowed.
func Evaluate(ctx context.Context, data []byte, q Request, now time.Time) (*Offer, verify.Decision, error) {
	d, err := (verify.Engine{}).Evaluate(ctx, verify.Request{Action: verify.Discover, Policy: verify.V1(q.ID, q.Key),
		Catalog: data, Current: q.Current, Target: q.Target, Preview: q.Preview, Now: now})
	if err != nil {
		return nil, d, err
	}
	if d.Status != verify.Allow {
		if d.Code == verify.Current || d.Code == verify.WaitForStable && d.ValidUntil != nil {
			return nil, d, nil
		}
		return nil, d, verify.Failure{Code: d.Code}
	}
	a := *d.Subject.Asset
	r := Release{Schema: 1, ID: q.ID, Version: d.Subject.Version, Expires: *d.ValidUntil, Targets: map[string]Asset{q.Target: a}}
	return &Offer{r: r, a: a, target: q.Target, native: &nativeState{}}, d, nil
}
