// Package demo produces short-lived local fixtures. The product ID, payloads,
// targets and signing keys cannot be supplied by a caller.
package demo

import (
	"archive/zip"
	"bytes"
	"fmt"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
	"strings"
)

const id = "deziro-offline-demo"
const target = "windows-amd64-portable"
const entry = "README.txt"

type item struct {
	tag     string
	file    v.Asset
	content []byte
}

func newItem(number int) (item, error) {
	tag := fmt.Sprintf("v%d.0.0", number)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create(entry)
	if err != nil {
		return item{}, err
	}
	if _, err = fmt.Fprintf(f, "Deziro Native Kit %s\nOffline demonstration only. This archive contains no application or installer.\n", tag); err != nil {
		return item{}, err
	}
	if err = w.Close(); err != nil {
		return item{}, err
	}
	return item{tag, v.Asset{Name: "demo-" + tag + ".zip", Size: int64(buf.Len()), SHA256: v.Digest(buf.Bytes())}, buf.Bytes()}, nil
}

func (i item) bound() trust.BoundAsset {
	return trust.BoundAsset{Asset: i.file, Binding: trust.Binding{Schema: 1, ID: id, Repo: v.Owner + id, Component: "app", Variant: "native", Owner: "user",
		Version: i.tag, Target: target, Revision: strings.Repeat("0", 40), Entry: entry}}
}
