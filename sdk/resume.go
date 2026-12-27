package update

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const maxContinuations = 2

// A continuation exists only while the original hash and file handles are
// live. addr can contain a short-lived asset token. Never log or persist it.
type continuation struct {
	addr, etag string
	offset     int64
}

// Use a conservative subset of RFC 9110 8.8.3. Never send a weak validator,
// a clock value, multiple tags, or arbitrary response text as If-Range.
func strongTag(h http.Header) string {
	values := h.Values("ETag")
	if len(values) != 1 {
		return ""
	}
	tag := values[0]
	if len(tag) < 3 || len(tag) > 256 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return ""
	}
	for i := 1; i < len(tag)-1; i++ {
		if tag[i] < 0x21 || tag[i] > 0x7e || tag[i] == '"' {
			return ""
		}
	}
	return tag
}

func (part *continuation) open(ctx context.Context, c Client, total int64) (io.ReadCloser, error) {
	if part.offset < 0 || part.offset >= total || part.offset > 0 && part.etag == "" {
		return nil, ErrInvalid
	}
	// The caller has already set a deadline for the entire transfer.
	resp, addr, err := c.request(ctx, part.addr, 0, part)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (io.ReadCloser, error) { resp.Body.Close(); return nil, err }
	if resp.Uncompressed || len(resp.Header.Values("Content-Encoding")) > 1 ||
		(resp.Header.Get("Content-Encoding") != "" && !strings.EqualFold(resp.Header.Get("Content-Encoding"), "identity")) {
		return fail(ErrInvalid)
	}
	for _, typ := range resp.Header.Values("Content-Type") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(typ)), "multipart/") {
			return fail(ErrInvalid)
		}
	}
	if resp.ContentLength >= 0 && resp.ContentLength != total-part.offset {
		return fail(verify.Failure{Code: verify.SizeMismatch})
	}
	tag := strongTag(resp.Header)
	ranges := resp.Header.Values("Content-Range")
	if part.offset == 0 {
		if len(ranges) != 0 {
			return fail(ErrInvalid)
		}
		// A server with no strong tag can still complete a single full GET.
		part.addr, part.etag = addr, tag
	} else {
		if tag != part.etag || addr != part.addr {
			return fail(verify.Failure{Code: verify.TargetMismatch})
		}
		want := fmt.Sprintf("bytes %d-%d/%d", part.offset, total-1, total)
		if len(ranges) != 1 || ranges[0] != want {
			return fail(verify.Failure{Code: verify.SizeMismatch})
		}
	}
	return resp.Body, nil
}

// Read at most one excess byte to detect overlong responses. That byte must
// never be written to the cache, progress counter, or digest.
func copyPart(ctx context.Context, body io.ReadCloser, w io.Writer, remaining int64) (int64, error) {
	defer body.Close()
	source := cancelReader{ctx, body}
	n, err := io.Copy(w, io.LimitReader(source, remaining))
	if err == nil && n == remaining {
		var extra [1]byte
		if got, e := io.ReadFull(source, extra[:]); got != 0 {
			n++
		} else if e != io.EOF {
			err = e
		}
	}
	return n, err
}
