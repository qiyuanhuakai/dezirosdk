package main

import (
	_ "embed"
	"encoding/json"
	"log"

	"example.org/deziro-starter/internal/app"
	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/scaffold"
)

//go:embed deziro.project.json
var description []byte

var product = func() app.Config {
	var cfg app.Config
	var spec struct {
		Schema         int
		Policy, Module string
	}
	if json.Unmarshal(description, &cfg) != nil || json.Unmarshal(description, &spec) != nil ||
		spec.Schema != 1 || !update.ValidID(cfg.ID) || !update.ValidVersion(cfg.Version) || cfg.Kind != "portable" {
		log.Fatal("invalid deziro.project.json")
	}
	// The included preview uses an example.org module before generation.
	if cfg.ID == "deziro-starter" && cfg.Repo == "qiyuanhuakai/deziro-starter" && spec.Module == "example.org/deziro-starter" {
		spec.Module = "github.com/" + cfg.Repo
	}
	ident, err := scaffold.Read(cfg.ID, cfg.Repo, spec.Module, cfg.InstallID)
	if err != nil || ident.Deziro && spec.Policy != "portable-v1" ||
		!ident.Deziro && (spec.Policy != "disabled" || cfg.PublicKey != "" || cfg.UpdateProtocol != "" || cfg.TrustRoot != nil) {
		log.Fatal("invalid project identity or update policy")
	}
	return cfg
}()

func projectWebsite(cfg app.Config) string {
	if externalProject(cfg) {
		return "https://github.com/" + cfg.Repo
	}
	return "https://deziro.qiyuaner.moe/"
}

func externalProject(cfg app.Config) bool {
	return cfg.Repo != "" && cfg.Repo != "qiyuanhuakai/"+cfg.ID
}

func dataFolder(cfg app.Config) string {
	if cfg.InstallID != "" && externalProject(cfg) {
		return cfg.InstallID
	}
	return cfg.ID
}
