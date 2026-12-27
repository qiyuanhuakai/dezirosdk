package portable

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/mod/semver"
)

// PublicNotice is informational. It contains no asset URL or capability to
// stage an update. In particular, Newer does not assert platform support.
type PublicNotice struct {
	Tag, ReleasePage string
	Newer            bool
}

// PublicLatest reads the public stable release of a Deziro repository.
// Only use it for a deliberate read-only mode. Never fall back to this API
// after a signed refresh failed.
func PublicLatest(ctx context.Context, transport http.RoundTripper, id, current string) (PublicNotice, error) {
	var empty PublicNotice
	if !verify.ValidID(id) || !verify.ValidVersion(current) {
		return empty, verify.Failure{Code: verify.ConfigError}
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	client := &http.Client{Transport: transport, Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	repo := verify.Owner + id
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return empty, verify.Failure{Code: verify.ConfigError}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Deziro-Native-Kit")
	unavailable := verify.Failure{Code: verify.SourceUnavailable}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, unavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests, http.StatusForbidden:
		if res.Header.Get("X-RateLimit-Remaining") == "0" {
			return publicReleasePage(ctx, client, repo, current)
		}
		return empty, verify.Failure{Code: verify.RateLimited}
	default:
		return empty, unavailable
	}
	tooLarge := verify.Failure{Code: verify.SizeMismatch}
	if res.ContentLength > verify.Limit {
		return empty, tooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, verify.Limit+1))
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	if err != nil {
		return empty, unavailable
	}
	if len(raw) > verify.Limit {
		return empty, tooLarge
	}
	// Only read exact keys. GitHub may add nullable fields like author data,
	// asset labels and digests. None are used for update verification.
	var fields map[string]json.RawMessage
	var info verify.PublicRelease
	var page string
	if !safejson.UniqueNullable(raw) || json.Unmarshal(raw, &fields) != nil ||
		json.Unmarshal(fields["tag_name"], &info.Tag) != nil ||
		json.Unmarshal(fields["published_at"], &info.Published) != nil ||
		json.Unmarshal(fields["draft"], &info.Draft) != nil ||
		json.Unmarshal(fields["prerelease"], &info.Preview) != nil ||
		json.Unmarshal(fields["html_url"], &page) != nil ||
		!info.MatchesVersion(info.Tag) || semver.Prerelease(info.Tag) != "" ||
		page != "https://github.com/"+repo+"/releases/tag/"+info.Tag {
		return empty, verify.Failure{Code: verify.InvalidSchema}
	}
	return PublicNotice{Tag: info.Tag, ReleasePage: page, Newer: semver.Compare(info.Tag, verify.Version(current)) > 0}, nil
}

// Public GitHub releases/latest redirects to the selected release page.
// If the shared REST quota is exhausted, read only that redirect. Do not
// follow it, request an asset, or treat it as a signed repository response.
func publicReleasePage(ctx context.Context, client *http.Client, repo, current string) (PublicNotice, error) {
	var empty PublicNotice
	base := "https://github.com/" + repo + "/releases/"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"latest", nil)
	if err != nil {
		return empty, verify.Failure{Code: verify.ConfigError}
	}
	req.Header.Set("User-Agent", "Deziro-Native-Kit")
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, verify.Failure{Code: verify.RateLimited}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		return empty, verify.Failure{Code: verify.RateLimited}
	}
	page := res.Header.Get("Location")
	tag, ok := strings.CutPrefix(page, base+"tag/")
	if len(res.Header.Values("Location")) != 1 || !ok || !verify.ValidTag(tag) || semver.Prerelease(tag) != "" {
		return empty, verify.Failure{Code: verify.InvalidSchema}
	}
	return PublicNotice{Tag: tag, ReleasePage: page, Newer: semver.Compare(tag, verify.Version(current)) > 0}, nil
}
