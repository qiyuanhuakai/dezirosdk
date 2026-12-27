package trust

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

// A URL can never come from a downloaded manifest. Only the repository name
// from the host policy, verified version numbers and digests form paths.
const origin = "https://deziro.qiyuaner.moe/updates/v2/"

type getter func(path string, limit int64) ([]byte, error)

var missing = errors.New("no such object at the repository")
var unavailable = verify.Failure{Code: verify.SourceUnavailable}

func versioned(version int64, name string) string { return strconv.FormatInt(version, 10) + "." + name }
func catalogObject(hash []byte) string            { return hex.EncodeToString(hash) + ".catalog.json" }

// RefreshSite uses the same history and policy as Refresh. The transport may
// supply the host proxy, never alternate endpoints or a v1 fallback.
func (c Config) RefreshSite(ctx context.Context, transport http.RoundTripper) (*Verified, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	client := &http.Client{Transport: transport, Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, limit int64) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+c.Policy.ID+"/"+path, nil)
		if err != nil {
			return nil, invalid
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Encoding", "identity")
		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, unavailable
		}
		defer res.Body.Close()
		switch res.StatusCode {
		case http.StatusOK:
		case http.StatusNotFound:
			return nil, missing
		case http.StatusTooManyRequests:
			return nil, verify.Failure{Code: verify.RateLimited}
		default:
			return nil, unavailable
		}
		if res.ContentLength > limit {
			return nil, verify.Failure{Code: verify.SizeMismatch}
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, unavailable
		}
		if int64(len(raw)) > limit {
			return nil, verify.Failure{Code: verify.SizeMismatch}
		}
		return raw, nil
	}
	s, err := c.refresh(ctx, Bundle{}, time.Now().UTC(), get, nil)
	if errors.Is(err, missing) {
		return nil, unavailable
	}
	return s, err
}

func roleBytes(get getter, raw []byte, name string, length int64) ([]byte, error) {
	if length <= 0 || length > verify.Limit {
		return nil, invalid
	}
	var err error
	if get != nil {
		raw, err = get(name, length)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) == 0 || len(raw) > verify.Limit {
		return nil, invalid
	}
	return raw, nil
}

func linkedRole(get getter, raw []byte, refs map[string]*metadata.MetaFiles, name string) ([]byte, error) {
	m := refs[name]
	if len(refs) != 1 || m == nil || m.Version < 1 || len(m.Hashes["sha256"]) != 32 {
		return nil, invalid
	}
	b, err := roleBytes(get, raw, versioned(m.Version, name), m.Length)
	if err != nil {
		return nil, err
	}
	if m.Length != int64(len(b)) {
		return nil, verify.Failure{Code: verify.SizeMismatch}
	}
	if m.VerifyLengthHashes(b) != nil {
		return nil, verify.Failure{Code: verify.DigestMismatch}
	}
	return b, nil
}
