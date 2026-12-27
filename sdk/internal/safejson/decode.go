// Package safejson decodes the fixed, bounded JSON formats used by the kit.
package safejson

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

var errInvalid = errors.New("invalid JSON document")

// Unique checks the syntax of bounded external metadata before its native
// decoder runs. The external library still owns its schema and signatures.
func Unique(data []byte) bool {
	return unique(data, false)
}

// UniqueNullable is for external, extensible API responses with optional
// null fields. Required fields must still be checked by the caller.
func UniqueNullable(data []byte) bool {
	return unique(data, true)
}

func unique(data []byte, allowNull bool) bool {
	if !utf8.Valid(data) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if !value(d, reflect.TypeFor[any](), 0, allowNull) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

// Decode rejects duplicate (including escaped) keys, nulls, wrong-case aliases,
// noncanonical binary strings and trailing values. encoding/json alone accepts
// ambiguous values for several of these cases. Always pass a fresh destination.
func Decode(data []byte, dst any) error {
	if !utf8.Valid(data) || dst == nil || reflect.TypeOf(dst).Kind() != reflect.Pointer {
		return errInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if !value(dec, reflect.TypeOf(dst).Elem(), 0, false) {
		return errInvalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return errInvalid
	}
	dec = json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errInvalid
	}
	return nil
}

func value(d *json.Decoder, t reflect.Type, depth int, allowNull bool) bool {
	if depth > 20 {
		return false
	}
	tok, err := d.Token()
	if err != nil || tok == nil {
		return err == nil && allowNull
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch tok {
	case json.Delim('{'):
		if t.Kind() != reflect.Struct && t.Kind() != reflect.Map && t.Kind() != reflect.Interface {
			return false
		}
		fields := map[string]reflect.Type{}
		if t.Kind() == reflect.Struct {
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				k, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				if k == "" {
					k = f.Name
				}
				if f.IsExported() && k != "-" {
					fields[k] = f.Type
				}
			}
		}
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			if err != nil || !ok || seen[key] {
				return false
			}
			seen[key] = true
			child := fields[key]
			if t.Kind() == reflect.Map {
				child = t.Elem()
			}
			if t.Kind() == reflect.Interface {
				child = t
			}
			if child == nil || !value(d, child, depth+1, allowNull) {
				return false
			}
		}
		end, err := d.Token()
		return err == nil && end == json.Delim('}')
	case json.Delim('['):
		child := t
		if t.Kind() == reflect.Slice && t.Elem().Kind() != reflect.Uint8 {
			child = t.Elem()
		} else if t.Kind() != reflect.Interface {
			return false
		}
		for d.More() {
			if !value(d, child, depth+1, allowNull) {
				return false
			}
		}
		end, err := d.Token()
		return err == nil && end == json.Delim(']')
	default:
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
			s, ok := tok.(string)
			b, err := base64.StdEncoding.Strict().DecodeString(s)
			return ok && err == nil && base64.StdEncoding.EncodeToString(b) == s
		}
		// The typed second pass checks numbers, booleans and time.Time.
		return true
	}
}
