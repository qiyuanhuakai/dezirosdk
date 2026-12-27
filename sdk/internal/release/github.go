package release

import (
	"bytes"
	"context"
	"os/exec"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// The only online entry in this adapter. gh owns credential resolution.
// Only paths under the fixed release API are constructed by capture.go.
// No response text, signed URLs, environment or stderr are returned to users.
const clipAPI = "repos/qiyuanhuakai/dezirclip/releases/"

type publicRead func(context.Context, string, string) ([]byte, error)

type boundedReply struct {
	buf      bytes.Buffer
	exceeded bool
}

func (r *boundedReply) Write(b []byte) (int, error) {
	if len(b) > v.Limit-r.buf.Len() {
		r.exceeded = true
		return 0, v.Failure{Code: v.SizeMismatch}
	}
	return r.buf.Write(b)
}

func ghPublic(ctx context.Context, path, fields string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	args := []string{"api", "--hostname", "github.com", "--method", "GET", clipAPI + path}
	if fields != "" {
		args = append(args, "--jq", fields)
	} else {
		args = append(args, "-H", "Accept: application/octet-stream")
	}
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = append(cmd.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GH_DEBUG=", "GH_FORCE_TTY=", "NO_COLOR=1")
	var result boundedReply
	cmd.Stdout = &result
	err := cmd.Run()
	if result.exceeded {
		return nil, v.Failure{Code: v.SizeMismatch}
	}
	if err != nil {
		return nil, v.Failure{Code: v.SourceUnavailable}
	}
	return result.buf.Bytes(), nil
}
