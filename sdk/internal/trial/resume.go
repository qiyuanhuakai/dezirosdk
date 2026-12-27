package trial

import (
	"fmt"
	"io"
	"net/http"
	"os"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type ResumeReceipt struct {
	Scope     string `json:"scope"`
	Offset    int64  `json:"offset"`
	Remaining int64  `json:"remaining"`
	Requests  int    `json:"requests"`
}

// This mock serves only the current local archive. It truncates the initial
// response and requires the real client to continue at the exact byte.
type partialTransfer struct {
	url, path string
	asset     v.Asset
	calls     int
	offset    int64
}

type truncated struct {
	io.Reader
	io.Closer
}

func (p *partialTransfer) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != p.url || req.Header.Get("Accept-Encoding") != "identity" || p.asset.Size < 2 || p.calls >= 2 {
		return nil, invalid
	}
	tag := `"` + p.asset.SHA256 + `"`
	first := p.calls == 0
	if first {
		if len(req.Header.Values("Range")) != 0 || len(req.Header.Values("If-Range")) != 0 {
			return nil, invalid
		}
	} else if len(req.Header.Values("Range")) != 1 || len(req.Header.Values("If-Range")) != 1 ||
		req.Header.Get("Range") != fmt.Sprintf("bytes=%d-", p.offset) || req.Header.Get("If-Range") != tag {
		return nil, mismatch
	}
	resp, err := (localFiles{p.url: p.path}).RoundTrip(req)
	if err != nil {
		return nil, err
	}
	file, ok := resp.Body.(*os.File)
	if !ok || resp.StatusCode != 200 || resp.ContentLength != p.asset.Size {
		resp.Body.Close()
		return nil, mismatch
	}
	resp.Header.Set("ETag", tag)
	if first {
		p.offset = p.asset.Size / 2
		resp.Body = truncated{io.LimitReader(file, p.offset), file}
	} else {
		if _, err := file.Seek(p.offset, io.SeekStart); err != nil {
			file.Close()
			return nil, err
		}
		resp.StatusCode = http.StatusPartialContent
		resp.ContentLength = p.asset.Size - p.offset
		resp.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", p.offset, p.asset.Size-1, p.asset.Size))
	}
	p.calls++
	return resp, nil
}
