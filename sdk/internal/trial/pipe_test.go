package trial

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func testMessage(b []byte) header {
	return header{pipeSchema, v.Digest([]byte("nonce")), v.Digest([]byte("subject")), time.Now().Add(time.Minute).UnixMilli(), int64(len(b)), v.Digest(b)}
}
func TestReceiptScopeAndLifetime(t *testing.T) {
	body := []byte("one archive")
	h := testMessage(body)
	head, err := h.frame()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := ReadPipe(io.MultiReader(bytes.NewReader(head), bytes.NewReader(body)), &out); err != nil {
		t.Fatal(err)
	}
	candidate := out.Bytes()
	now := time.Now()
	p, err := h.receipt(candidate, now)
	if err != nil || p.Scope != "read_only_pipe" || p.Size != h.Size || p.SHA256 != h.SHA256 {
		t.Fatal(p, err)
	}
	raw, err := json.Marshal(p)
	if err != nil || bytes.Contains(raw, []byte(h.Nonce)) || bytes.Contains(raw, []byte(h.Subject)) {
		t.Fatal("persistent receipt leaked session fields")
	}
	check := func(expect v.Code, h header, raw []byte, now time.Time) {
		t.Helper()
		if p, err := h.receipt(raw, now); p != nil || v.CodeOf(err) != expect {
			t.Fatal(expect, p, err)
		}
	}
	check(v.InvalidSchema, h, raw, now)
	check(v.Expired, h, candidate, time.UnixMilli(h.Until))
	check(v.ClockUncertain, h, candidate, now.Add(-timeout))
	for _, tc := range []struct {
		code   v.Code
		change func(*header)
	}{
		{v.InvalidSchema, func(h *header) { h.Schema++ }},
		{v.SessionStale, func(h *header) { h.Nonce = v.Digest([]byte("next")) }},
		{v.SessionStale, func(h *header) { h.Subject = v.Digest([]byte("different snapshot")) }},
		{v.SizeMismatch, func(h *header) { h.Size++ }},
		{v.DigestMismatch, func(h *header) { h.SHA256 = v.Digest([]byte("new bytes")) }},
	} {
		different := h
		tc.change(&different)
		check(tc.code, different, candidate, now)
	}
	for _, bad := range [][]byte{bytes.Repeat([]byte(" "), maxMessage+1), append(bytes.Clone(candidate), candidate...), []byte("{}"), bytes.Replace(candidate, []byte(`"schema":1`), []byte(`"schema":1,"schema":1`), 1)} {
		check(v.InvalidSchema, h, bad, now)
	}
	out.Reset()
	if err := ReadPipe(bytes.NewReader(candidate), &out); err == nil || out.Len() != 0 {
		t.Fatal("receipt accepted as stream")
	}
}
func TestRejectPipeInputs(t *testing.T) {
	body := []byte("archive")
	h := testMessage(body)
	prefix, _ := h.frame()
	fail := func(data []byte, want v.Code) {
		t.Helper()
		var reply bytes.Buffer
		if err := ReadPipe(bytes.NewReader(data), &reply); v.CodeOf(err) != want || reply.Len() != 0 {
			t.Fatal(want, err, reply.Len())
		}
	}
	for _, data := range [][]byte{nil, prefix[:3], prefix[:len(prefix)-1], binary.BigEndian.AppendUint32(nil, 0), binary.BigEndian.AppendUint32(nil, maxMessage+1), append([]byte{0, 0, 0, 2}, 'n', 'o')} {
		fail(data, v.InvalidSchema)
	}
	for _, mutate := range []func(*header){
		func(h *header) { h.Nonce = "" }, func(h *header) { h.Subject = "path/to/update" }, func(h *header) { h.SHA256 = "123" },
		func(h *header) { h.Size = 0 }, func(h *header) { h.Size = v.MaxFile + 1 }, func(h *header) { h.Schema = 0 },
	} {
		next := h
		mutate(&next)
		bad, _ := next.frame()
		fail(append(bad, body...), v.InvalidSchema)
	}
	expired := h
	expired.Until = time.Now().UnixMilli()
	head, _ := expired.frame()
	fail(append(head, body...), v.Expired)
	fail(append(bytes.Clone(prefix), body[:len(body)-1]...), v.SizeMismatch)
	fail(append(append(bytes.Clone(prefix), body...), 0), v.SizeMismatch)
	fail(append(bytes.Clone(prefix), []byte("Archive")...), v.DigestMismatch)
	var result bytes.Buffer
	writer := boundedWriter{&result}
	var source io.Reader = io.LimitReader(bytes.NewReader(make([]byte, maxMessage+1)), maxMessage+1)
	if _, err := io.Copy(writer, source); !errors.Is(err, invalid) || result.Len() > maxMessage {
		t.Fatal("response was not bounded", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := pipeCheck(ctx, nil, v.Decision{}, "", false, nil); r != nil || v.CodeOf(err) != v.Cancelled {
		t.Fatal(r, err)
	}
	if r, err := pipeCheck(t.Context(), nil, v.Decision{}, "", false, nil); r != nil || v.CodeOf(err) != v.InvalidSchema {
		t.Fatal(r, err)
	}
}
