package safejson

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

type nested struct {
	Value int `json:"value"`
}
type doc struct {
	Version int                `json:"version"`
	Binary  []byte             `json:"binary"`
	At      *time.Time         `json:"at"`
	Matrix  map[string]*nested `json:"matrix"`
	Rows    []nested           `json:"rows"`
	Ignored string             `json:"-"`
}

func TestStrictDocument(t *testing.T) {
	good := []byte(`{"version":1,"binary":"AQI=","at":"2026-12-26T08:00:00Z","matrix":{"a":{"value":5}},"rows":[{"value":8}]}`)
	var d doc
	if !Unique(good) || Decode(good, &d) != nil || d.Version != 1 || !bytes.Equal(d.Binary, []byte{1, 2}) || d.At == nil || d.Matrix["a"].Value != 5 || d.Rows[0].Value != 8 {
		t.Fatal(d)
	}
	if Decode(good, d) == nil || Decode(good, nil) == nil || Decode(good, (*doc)(nil)) == nil {
		t.Fatal("non-writable destination")
	}
	for _, raw := range []string{
		"", "{", "[]", `{} []`, `{"version":1,"Version":2}`, `{"ver\u0073ion":1,"version":2}`,
		`{"Ignored":"x"}`, `{"version":"1"}`, `{"version":null}`, `{"matrix":{"a":null}}`, `{"at":"x"}`,
		`{"matrix":{"a":{"value":1,"value":2}}}`, `{"matrix":{"a":{"value":1},"a":{"value":2}}}`,
		`{"rows":[{"VALUE":1}]}`, `{"rows":[null]}`, `{"binary":[1,2]}`, `{"binary":"AQJ="}`, `{"binary":"AQI=\n"}`,
		`{"binary":"AQI"}`, `{"binary":{}}`, `{"binary":false}`, `{"version":1e2}`, `{"extra":true}`,
	} {
		if Decode([]byte(raw), new(doc)) == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}
func TestExternalShape(t *testing.T) {
	for _, raw := range []string{"", "null", "true false", `{"a":1,"a":1}`, `[{"a":1,"\u0061":2}]`, strings.Repeat("[", 21) + "0" + strings.Repeat("]", 21), string([]byte{34, 0xff, 34})} {
		if Unique([]byte(raw)) {
			t.Errorf("ambiguous external structure %q", raw)
		}
	}
	if !Unique([]byte(`{"arbitrary":[0,true,{"text":"界"}]}`)) {
		t.Fatal("external schema")
	}
}
