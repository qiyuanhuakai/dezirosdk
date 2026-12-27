package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
	"golang.org/x/mod/semver"
)

// Keep the public order from the desktop matrix. A map would sort the
// properties and break byte-for-byte comparison with the published bridge.
type nativeIndex struct {
	Version string         `json:"version"`
	Notes   string         `json:"notes"`
	Empty   struct{}       `json:"platforms"`
	MyGo    orderedTargets `json:"mygo_platforms"`
}

type orderedTargets []orderedTarget

type orderedTarget struct {
	platform string
	file     channelFile
}

func (targets orderedTargets) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, t := range targets {
		key, err := json.Marshal(t.platform)
		if err != nil {
			return nil, err
		}
		file, err := json.Marshal(t.file)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(file)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// prepareNative creates a new, private tree. It never writes to the input
// channels or publishes the files. Only the selected index and, for a
// preview, the two required control aliases can become visible.
func (r *CutoverReport) prepareNative(ctx context.Context, p clipplan.Metadata, q CutoverRequest) error {
	r.PlanDigest = p.PlanDigest
	r.Failed = "output"
	output := filepath.Clean(q.Output)
	storage := v.Failure{Code: v.StorageError}
	conflict := v.Failure{Code: v.CatalogConflict}
	if _, err := os.Lstat(output); err == nil {
		return conflict
	} else if !errors.Is(err, os.ErrNotExist) {
		return storage
	}
	if info, err := os.Stat(filepath.Dir(output)); err != nil || !info.IsDir() {
		return storage
	}

	// Reconstructing the bridge needs just its original dual index. For a
	// successor both published stable files must still be the bridge.
	preview := semver.Prerelease(q.Tag) != ""
	baseline := func() error {
		for i, a := range p.Index {
			r.Failed = a.Name
			if _, err := readBound(q.Channels, a); err != nil {
				if i == 1 && q.Tag == p.Tag && errors.Is(err, os.ErrNotExist) {
					continue
				}
				return err
			}
		}
		return nil
	}
	var index nativeIndex
	index.Version = strings.TrimPrefix(q.Tag, "v")
	name := "native-stable.json"
	if preview {
		name = "native-preview.json"
	}
	if q.Tag == p.Tag {
		r.Failed = p.Index[0].Name
		original, err := readBound(q.Channels, p.Index[0])
		if err != nil {
			return err
		}
		var legacy historicalChannel
		if safejson.Decode(original, &legacy) != nil {
			return hostInvalid
		}
		index.Notes = legacy.Notes
	} else if q.Notes != "" {
		r.Failed = "notes"
		note, err := fsx.Read(q.Notes, 64<<10)
		if err != nil {
			return err
		}
		if !utf8.Valid(note) || bytes.ContainsRune(note, 0) || bytes.HasPrefix(note, []byte("\xef\xbb\xbf")) {
			return hostInvalid
		}
		index.Notes = string(note)
	}

	plan, err := clip.Check(ctx, clip.Request{Tag: q.Tag})
	if err != nil {
		return err
	}
	if plan.Status != v.Allow || plan.Code != v.OK {
		return hostInvalid
	}
	files := map[string][]byte{}
	names := []string{name}
	for _, e := range plan.Entries {
		if e.Variant != clip.MyGo {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		r.Failed = e.Name + ".sig"
		sig, err := fsx.Read(filepath.Join(q.Artifacts, r.Failed), 8192)
		if err != nil {
			return err
		}
		if len(sig) == 0 || !utf8.Valid(sig) {
			return hostInvalid
		}
		url := clipprofile.DownloadURL(q.Tag, e.Name)
		index.MyGo = append(index.MyGo, orderedTarget{e.Platform, channelFile{URL: url, Signature: string(sig)}})
		if preview && strings.HasSuffix(e.Target, "-appimage") {
			route, src := clipprofile.ImageRoute(q.Tag, clip.MyGo, e.Target)
			alias := filepath.Base(route)
			if src != url || !v.ValidFile(alias) || !strings.HasSuffix(alias, ".AppImage.zsync") {
				return hostMismatch
			}
			r.Failed = e.Name + ".zsync"
			data, err := fsx.Read(filepath.Join(q.Artifacts, r.Failed), v.Limit)
			if err != nil {
				return err
			}
			files[alias] = data
			names = append(names, alias)
		}
	}
	if len(index.MyGo) != 6 || preview && len(files) != 2 {
		return hostMissing
	}
	r.Failed = name
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(index); err != nil || body.Len() > clipprofile.IndexLimit {
		return hostInvalid
	}
	files[name] = body.Bytes()
	if q.Previous != "" {
		r.Previous, err = r.priorPreview(ctx, p, q)
		if err != nil {
			return err
		}
	}
	// Readers may still use an older preview. Do not prepare new files over
	// unknown or partially populated endpoints, even for the stable switch.
	unchanged := func() error {
		if r.Previous != nil {
			return r.checkPrevious(p, q)
		}
		if err := baseline(); err != nil {
			return err
		}
		if q.Tag != p.Tag {
			for _, file := range previewNames() {
				r.Failed = file
				if _, err := os.Lstat(filepath.Join(q.Channels, file)); err == nil {
					return conflict
				} else if !errors.Is(err, os.ErrNotExist) {
					return storage
				}
			}
		}
		return nil
	}
	if err := unchanged(); err != nil {
		return err
	}

	r.Failed = "output"
	var prepared []v.Asset
	err = fsx.FreshDir(output, func(stage string) error {
		for _, file := range names {
			if err := fsx.Write(filepath.Join(stage, file), files[file], 0600); err != nil {
				return storage
			}
		}
		if err := r.inspectIndexes(ctx, p, q.Channels, stage, q.Inventory, q.Artifacts); err != nil {
			return err
		}
		verified := map[string]string{name: r.StableDigest}
		if preview {
			verified[name] = r.PreviewDigest
			for _, image := range r.AppImages {
				verified[filepath.Base(image.Route)] = image.Control.SHA256
			}
		}
		// Bind the published projection to exactly what was re-read and
		// validated, including aliases. Do not expose a partial file list.
		for _, file := range names {
			r.Failed = file
			b := files[file]
			a := v.Asset{Name: file, Size: int64(len(b)), SHA256: v.Digest(b)}
			if a.SHA256 != verified[file] {
				return hostDigest
			}
			if _, err := readBound(stage, a); err != nil {
				return err
			}
			prepared = append(prepared, a)
		}
		if err := unchanged(); err != nil {
			return err
		}
		r.Failed = "output"
		entries, err := os.ReadDir(stage)
		if err != nil || len(entries) != len(prepared) {
			return storage
		}
		return ctx.Err()
	})
	if err != nil {
		if r.Failed == "output" {
			return storage
		}
		return err
	}
	r.Prepared = prepared
	return nil
}
