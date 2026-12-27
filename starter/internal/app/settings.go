package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
)

const settingsSchema = 3
const settingsLimit = 64 << 10

type Settings struct {
	Schema   int            `json:"schema"`
	Theme    string         `json:"theme"`
	Language string         `json:"language"`
	Preview  bool           `json:"preview"`
	Updates  UpdateSettings `json:"updates,omitzero"`
}

func Defaults() Settings { return Settings{Schema: settingsSchema, Theme: "system", Language: "zh-CN"} }
func (s Settings) valid() bool {
	return s.Schema == settingsSchema && s.Updates.valid() && (s.Theme == "system" || s.Theme == "light" || s.Theme == "dark") && (s.Language == "zh-CN" || s.Language == "en")
}

var errFuture = errors.New("newer settings schema")
var errDamaged = errors.New("damaged settings")
var errChanged = errors.New("settings changed in another process")

const prefsLockID = "deziro-preferences"

// encoding/json accepts duplicate keys, case aliases and null scalars. An
// ambiguous settings file must never turn a manual check into a download.
// Schemas 2 and 3 only use lowercase field names, objects and scalar values.
func settingsObject(d *json.Decoder, depth int) bool {
	if depth > 2 {
		return false
	}
	keys := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok || key == "" || keys[key] {
			return false
		}
		for _, ch := range key {
			if ch < 'a' || ch > 'z' {
				return false
			}
		}
		keys[key] = true
		value, err := d.Token()
		if err != nil || value == nil {
			return false
		}
		if marker, ok := value.(json.Delim); ok && (marker != '{' || !settingsObject(d, depth+1)) {
			return false
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}') && (depth != 0 || !keys["updates"] || keys["preview"])
}

func readSettings(path string) (Settings, error) {
	defaults := Defaults()
	if path == "" {
		return defaults, nil
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if !info.Mode().IsRegular() || info.Size() > settingsLimit {
		return defaults, errors.New("settings are not a small regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return defaults, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, settingsLimit+1))
	if err != nil {
		return defaults, err
	}
	var header struct {
		Schema int `json:"schema"`
	}
	if len(raw) > settingsLimit || json.Unmarshal(raw, &header) != nil {
		return defaults, errDamaged
	}
	if header.Schema == 2 || header.Schema == settingsSchema {
		d := json.NewDecoder(bytes.NewReader(raw))
		start, err := d.Token()
		if err != nil || start != json.Delim('{') || !utf8.Valid(raw) || !settingsObject(d, 0) {
			return defaults, errDamaged
		}
	}
	switch {
	case header.Schema > settingsSchema:
		return defaults, errFuture
	case header.Schema == 1:
		var old struct {
			Dark, Preview bool
			Language      string
		}
		if json.Unmarshal(raw, &old) != nil {
			return defaults, errDamaged
		}
		next := defaults
		if old.Dark {
			next.Theme = "dark"
		}
		if old.Language != "" {
			next.Language = old.Language
		}
		next.Preview = old.Preview
		if !next.valid() {
			return defaults, errDamaged
		}
		return next, nil
	case header.Schema == 2:
		var old struct {
			Schema   int    `json:"schema"`
			Theme    string `json:"theme"`
			Language string `json:"language"`
			Preview  bool   `json:"preview"`
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&old) != nil {
			return defaults, errDamaged
		}
		next := defaults
		next.Theme, next.Language, next.Preview = old.Theme, old.Language, old.Preview
		if !next.valid() {
			return defaults, errDamaged
		}
		return next, nil
	default:
		var current Settings
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&current) != nil || !current.valid() {
			return defaults, errDamaged
		}
		return current, nil
	}
}

func loadSettings(path string) (Settings, string) {
	s, err := readSettings(path)
	switch {
	case err == nil:
		return s, ""
	case errors.Is(err, errFuture):
		return s, "newer"
	case errors.Is(err, errDamaged):
		lock, lockErr := update.AcquireInstance(filepath.Dir(path), prefsLockID)
		if lockErr != nil {
			return s, "readonly"
		}
		defer lock.Close()
		if _, again := readSettings(path); !errors.Is(again, errDamaged) {
			return s, "changed"
		}
		backup := path + ".broken-" + time.Now().UTC().Format("20060102T150405.000000000Z")
		if err = os.Rename(path, backup); err == nil {
			return s, "recovered"
		}
	}
	return s, "readonly"
}

func (c *Controller) persist(s Settings) error {
	if err := saveSettings(c.model.SettingsPath, s, &c.saved); err != nil {
		return err
	}
	c.saved = s
	return nil
}

// A second window may have revoked startup permission. Compare the last
// loaded state while holding a short-lived lock across the atomic replace.
func saveSettings(path string, s Settings, expected *Settings) error {
	if !s.valid() {
		return errDamaged
	}
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := update.AcquireInstance(dir, prefsLockID)
	if err != nil {
		return err
	}
	defer lock.Close()
	prev, err := readSettings(path)
	if err != nil {
		return err
	}
	if prev.Updates.Product != "" && prev.Updates.Product != s.Updates.Product {
		return errChanged
	}
	if expected != nil && prev != *expected {
		return errChanged
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(raw, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err != nil {
		return err
	}
	if err := lock.Current(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
