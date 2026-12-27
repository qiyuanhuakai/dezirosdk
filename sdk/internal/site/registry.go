// Package site orchestrates independent product decisions for a static Pages build.
// Marketing JavaScript and GitHub download preferences are never policy inputs.
package site

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type Product struct {
	ID      string   `json:"id"`
	Repo    string   `json:"repo"`
	Name    string   `json:"name"`
	State   string   `json:"state"`
	Policy  string   `json:"policy"`
	Targets []string `json:"targets"`
	Preset  string   `json:"preset"`
	Docs    string   `json:"docs"`
}

type Registry struct {
	Schema   int       `json:"schema"`
	Products []Product `json:"products"`
}

type registration struct {
	Product
	rule verify.Policy
}

func registry(root string) ([]registration, error) {
	var reg Registry
	var keys map[string]string
	for name, dst := range map[string]any{"update-products.json": &reg, "update-keys.json": &keys} {
		raw, err := fsx.Read(filepath.Join(root, name), verify.Limit)
		if err != nil {
			return nil, err
		}
		if safejson.Decode(raw, dst) != nil {
			return nil, fmt.Errorf("invalid %s", name)
		}
	}
	if reg.Schema != 1 || len(reg.Products) == 0 {
		return nil, errors.New("missing product registry or unsupported schema")
	}
	ids := map[string]bool{}
	var products []registration
	for _, p := range reg.Products {
		if !verify.ValidID(p.ID) || ids[p.ID] || !verify.ValidName(p.Name) || p.Repo != verify.Owner+p.ID || len(p.Targets) == 0 {
			return nil, errors.New("invalid or duplicate registered product")
		}
		switch p.State {
		case "active", "pending", "retired", "paused":
		default:
			return nil, fmt.Errorf("unknown state for %s", p.ID)
		}
		if !verify.ValidProfile(p.Policy) {
			return nil, fmt.Errorf("unknown policy for %s", p.ID)
		}
		ids[p.ID] = true
		rule := verify.V1(p.ID, nil)
		rule.Profile = p.Policy
		rule.Targets = p.Targets
		key, exists := keys[p.ID]
		if exists || p.State == "active" {
			k, err := verify.PublicKey(key)
			if err != nil {
				return nil, fmt.Errorf("missing or invalid key for %s", p.ID)
			}
			rule.Key = k
		}
		if rule.ValidateMatrix() != nil {
			return nil, fmt.Errorf("invalid target matrix for %s", p.ID)
		}
		products = append(products, registration{Product: p, rule: rule})
	}
	for id := range keys {
		if !ids[id] {
			return nil, errors.New("unregistered key")
		}
	}
	src := filepath.Join(root, "updates", "v1")
	for _, dir := range []string{filepath.Dir(src), src} {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			break
		}
		if err != nil || !info.IsDir() {
			return nil, errors.New("invalid catalog directory")
		}
	}
	entries, err := os.ReadDir(src)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || len(name) < 6 || name[len(name)-5:] != ".json" || !ids[name[:len(name)-5]] {
			return nil, errors.New("unregistered or invalid catalog entry")
		}
	}
	sort.Slice(products, func(i, j int) bool { return products[i].ID < products[j].ID })
	return products, nil
}
