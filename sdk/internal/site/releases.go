package site

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// ReleaseSource is used for public attachment checks. It never grants an
// installation or a publish permit.
type ReleaseSource interface {
	Check(context.Context, string, verify.Release) verify.Code
}

type GitHub struct {
	Transport http.RoundTripper
	Token     string
}

func (g GitHub) Check(ctx context.Context, repo string, r verify.Release) verify.Code {
	if r.Validate() != nil || repo != verify.Owner+r.ID {
		return verify.InvalidSchema
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+repo+"/releases/tags/"+r.Version, nil)
	if err != nil {
		return verify.InvalidSchema
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	client := http.Client{Transport: g.Transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return verify.SourceUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests, http.StatusForbidden:
		return verify.RateLimited
	default:
		return verify.SourceUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, verify.Limit+1))
	if err != nil {
		return verify.SourceUnavailable
	}
	var info verify.PublicRelease
	if len(b) > verify.Limit || json.Unmarshal(b, &info) != nil {
		return verify.InvalidSchema
	}
	return info.Compare(r)
}
