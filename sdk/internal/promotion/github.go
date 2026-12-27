package promotion

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type github struct{}

const api = "repos/" + Repository + "/"

type limited struct {
	buf bytes.Buffer
	max int
}

func (l *limited) Write(b []byte) (int, error) {
	if len(b) > l.max-l.buf.Len() {
		return 0, v.Failure{Code: v.SizeMismatch}
	}
	return l.buf.Write(b)
}

// Always use the installed GitHub CLI against github.com. Never pass shell
// commands, arbitrary API URLs, proof reports or tokens from the candidate.
func gh(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = append(cmd.Environ(), "GH_HOST=github.com", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GH_DEBUG=", "GH_FORCE_TTY=", "NO_COLOR=1")
	var out, diagnostic limited
	out.max = 4 << 20
	diagnostic.max = 64 << 10
	cmd.Stdout = &out
	cmd.Stderr = &diagnostic
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, exec.ErrDot) {
			return nil, v.Failure{Code: v.ConfigError}
		}
		s := strings.ToLower(diagnostic.buf.String())
		switch {
		case strings.Contains(s, "rate limit"), strings.Contains(s, "http 429"):
			return nil, v.Failure{Code: v.RateLimited}
		case strings.Contains(s, "expectedheadoid"), strings.Contains(s, "expected branch"), strings.Contains(s, "http 409"):
			return nil, conflict
		case strings.Contains(s, "no attestations"), strings.Contains(s, "http 404"):
			return nil, missing
		case args[0] == "attestation" && !strings.Contains(s, "http 5") && !strings.Contains(s, "timeout") && !strings.Contains(s, "connection"):
			return nil, badSignature
		}
		return nil, offline
	}
	return out.buf.Bytes(), nil
}
func get(ctx context.Context, path, jq string) ([]byte, error) {
	args := []string{"api", "--hostname", "github.com", "--method", "GET", path}
	if jq != "" {
		args = append(args, "--jq", jq)
	} else {
		args = append(args, "-H", "Accept: application/vnd.github.raw+json")
	}
	return gh(ctx, nil, args...)
}

type signature struct {
	SHA       string   `json:"sha"`
	Protected bool     `json:"protected"`
	Author    string   `json:"author"`
	Committer string   `json:"committer"`
	Verified  bool     `json:"verified"`
	Parents   []string `json:"parents"`
}

const signedFields = `{sha,author:.author.login,committer:.committer.login,verified:.commit.verification.verified,parents:[.parents[].sha]}`

func signed(raw []byte) (signature, error) {
	var s signature
	if safejson.Decode(raw, &s) != nil || !evidence.Revision(s.SHA) || !s.Verified || s.Author != "qiyuanhuakai" || s.Committer != "web-flow" || len(s.Parents) != 1 || !evidence.Revision(s.Parents[0]) {
		return s, badSignature
	}
	return s, nil
}
func (github) Head(ctx context.Context) (head, error) {
	// Read active branch rules, not just the presence of any ruleset.
	b, err := get(ctx, api+"rules/branches/main", `[.[]|.type]`)
	if err != nil {
		return head{}, err
	}
	var rules []string
	if safejson.Decode(b, &rules) != nil {
		return head{}, invalid
	}
	for _, rule := range []string{"deletion", "non_fast_forward", "required_signatures", "required_linear_history"} {
		if !slices.Contains(rules, rule) {
			return head{}, v.Failure{Code: v.PolicyChanged}
		}
	}
	b, err = get(ctx, api+"branches/main", `{protected}+(.commit|`+signedFields+`)`)
	if err != nil {
		return head{}, err
	}
	s, err := signed(b)
	if err != nil {
		return head{}, err
	}
	if !s.Protected {
		return head{}, v.Failure{Code: v.PolicyChanged}
	}
	return head{s.SHA, s.Parents[0]}, nil
}

func (github) Read(ctx context.Context, sha string) ([]byte, error) {
	if !evidence.Revision(sha) {
		return nil, invalid
	}
	b, err := get(ctx, api+"contents/ledger.json?ref="+sha, "")
	if err != nil {
		return nil, err
	}
	if len(b) > ledgerLimit {
		return nil, invalid
	}
	if sha != Genesis {
		c, err := get(ctx, api+"commits/"+sha, signedFields)
		if err != nil {
			return nil, err
		}
		sig, err := signed(c)
		if err != nil {
			return nil, err
		}
		if sig.SHA != sha {
			return nil, conflict
		}
		if _, err = parse(b, head{sha, sig.Parents[0]}); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (github) Append(ctx context.Context, sha string, data []byte) error {
	if !evidence.Revision(sha) || len(data) > ledgerLimit {
		return invalid
	}
	input := map[string]any{
		"branch":          map[string]string{"repositoryNameWithOwner": Repository, "branchName": "main"},
		"expectedHeadOid": sha,
		"message":         map[string]string{"headline": "Promote verified Deziro updates · " + v.Digest(data)[:16]},
		"fileChanges":     map[string]any{"additions": []map[string]string{{"path": "ledger.json", "contents": base64.StdEncoding.EncodeToString(data)}}},
	}
	b, err := json.Marshal(map[string]any{"query": `mutation($input:CreateCommitOnBranchInput!){createCommitOnBranch(input:$input){commit{oid}}}`, "variables": map[string]any{"input": input}})
	if err != nil {
		return invalid
	}
	_, err = gh(ctx, b, "api", "--hostname", "github.com", "graphql", "--input", "-")
	return err
}
