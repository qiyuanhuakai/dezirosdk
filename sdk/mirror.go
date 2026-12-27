package update

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Mirror delivers the exact full asset in a signed offer. Stage always verifies it.
type Mirror interface {
	Open(context.Context, Offer) (io.ReadCloser, error)
}

var ErrMirror error = verify.Failure{Code: verify.MirrorUnavailable}

// MirrorChyan requires project-specific mappings from onboarding, including
// the approved CDN host names. GetCDK should read the OS credential store.
// Never log the credential, request, response, CDN URL or transport errors.
type MirrorChyan struct {
	RID, Target, OS, Arch, Channel string
	CDNHosts                       []string
	GetCDK                         func(context.Context) (string, error)
	Transport                      http.RoundTripper
}

func (m MirrorChyan) Open(ctx context.Context, o Offer) (io.ReadCloser, error) {
	if !verify.ValidFile(m.RID) || m.Target != o.target || m.GetCDK == nil || len(m.CDNHosts) == 0 || !slices.Contains([]string{"stable", "beta", "alpha"}, m.Channel) {
		return nil, ErrMirror
	}
	secret, err := m.GetCDK(ctx)
	if err != nil || secret == "" {
		return nil, ErrMirror
	}
	args := url.Values{"current_version": {""}, "cdk": {secret}, "channel": {m.Channel}}
	if m.OS != "" {
		args.Set("os", m.OS)
	}
	if m.Arch != "" {
		args.Set("arch", m.Arch)
	}
	api := "https://mirrorchyan.com/api/resources/" + m.RID + "/latest?" + args.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", api, nil)
	if err != nil {
		return nil, ErrMirror
	}
	hc := http.Client{Transport: m.Transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Do(req)
	if err != nil {
		return nil, ErrMirror
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, ErrMirror
	}
	var reply struct {
		Code *int `json:"code"`
		Data struct {
			Version string `json:"version_name"`
			Kind    string `json:"update_type"`
			URL     string `json:"url"`
			SHA     string `json:"sha256"`
			Size    int64  `json:"filesize"`
		} `json:"data"`
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, Limit+1))
	if err != nil || len(raw) > Limit || json.Unmarshal(raw, &reply) != nil || reply.Code == nil || *reply.Code != 0 {
		return nil, ErrMirror
	}
	d := reply.Data
	if version(d.Version) != o.Version() || d.Kind != "full" || d.Size != 0 && d.Size != o.a.Size || d.SHA != "" && !strings.EqualFold(d.SHA, o.a.SHA256) {
		return nil, ErrMirror
	}
	cdnOK := func(u *url.URL) bool {
		return u.Scheme == "https" && u.User == nil && u.Fragment == "" && u.Host != "" && slices.Contains(m.CDNHosts, u.Host)
	}
	req, err = http.NewRequestWithContext(ctx, "GET", d.URL, nil)
	if err != nil || !cdnOK(req.URL) {
		return nil, ErrMirror
	}
	dl := http.Client{Transport: m.Transport, Timeout: 15 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !cdnOK(r.URL) {
			return ErrMirror
		}
		r.Header.Del("Referer")
		return nil
	}}
	file, err := dl.Do(req)
	if err != nil {
		return nil, ErrMirror
	}
	if file.StatusCode != 200 {
		file.Body.Close()
		return nil, ErrMirror
	}
	return file.Body, nil
}
