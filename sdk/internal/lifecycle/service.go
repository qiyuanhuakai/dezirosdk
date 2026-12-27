// Package lifecycle exercises restart decisions on disposable data. The child
// is this CLI in a fixed test mode. Neither an application nor an installer
// path can be supplied, and the fixture has no update authority.
package lifecycle

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const limit = 2048

var unexpected = errors.New("unexpected service response")
var timedOut = errors.New("service health timeout")
var staleReceipt = errors.New("stale receipt")
var wrongProcess = errors.New("wrong process")
var wrongVersion = errors.New("wrong version")
var wrongImage = errors.New("wrong image")
var unhealthy = errors.New("health check failed")

type challenge struct {
	Nonce string `json:"nonce"`
	Fault string `json:"fault"`
}

type health struct {
	Schema      int    `json:"schema"`
	Nonce       string `json:"nonce"`
	PID         int    `json:"pid"`
	Product     string `json:"product"`
	Version     string `json:"version"`
	Image       string `json:"imageSHA256"`
	DataVersion int    `json:"dataVersion"`
	Serving     bool   `json:"serving"`
	Journal     string `json:"journalSHA256"`
}

func freshID() string {
	var raw [32]byte
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

func packet(r *bufio.Reader, dst any) error {
	b, err := r.ReadSlice('\n')
	if err != nil || len(b) > limit || safejson.Decode(b, dst) != nil {
		return unexpected
	}
	return nil
}

// Service only reads the two fixed fixture files in the isolated child
// working directory. Holding the instance lock is required before announcing
// startup. The first byte signals ownership only, not application health.
func Service() int {
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		if st, err := f.Stat(); err != nil || st.Mode()&os.ModeNamedPipe == 0 {
			return 3
		}
	}
	r := bufio.NewReaderSize(os.Stdin, limit)
	var q challenge
	if packet(r, &q) != nil || !v.ValidDigest(q.Nonce) {
		return 3
	}
	if st, err := os.Lstat(product + ".instance.lock"); err != nil || !st.Mode().IsRegular() || st.Size() != 0 {
		return 3
	}
	lease, err := update.AcquireInstance(".", product)
	if err != nil {
		return 4
	}
	defer lease.Close()
	image, err := fsx.Read("active.json", limit)
	if err != nil {
		return 5
	}
	var current version
	if safejson.Decode(image, &current) != nil || current.ID != product || (current != oldVersion && current != newVersion) {
		return 5
	}
	if _, err := os.Stdout.Write([]byte{'L'}); err != nil {
		return 6
	}
	var db data
	b, err := fsx.Read("data.json", limit)
	if err != nil || safejson.Decode(b, &db) != nil {
		return 5
	}
	receipt := health{Schema: 1, Nonce: q.Nonce, PID: os.Getpid(), Product: current.ID, Version: current.Version, Image: v.Digest(image), DataVersion: db.Schema, Serving: db.Value == sample && db.Schema == 1}
	if journal, err := fsx.Read("journal.json", limit); err == nil {
		receipt.Journal = v.Digest(journal)
	} else if !os.IsNotExist(err) {
		return 5
	}
	switch q.Fault {
	case "":
	case "crash":
		return 7
	case "timeout":
		_, _ = r.ReadByte()
		return 0
	case "stale":
		receipt.Nonce = v.Digest([]byte("old challenge"))
	case "wrong_version":
		receipt.Version = oldVersion.Version
	case "wrong_process":
		receipt.PID++
	case "wrong_image":
		receipt.Image = digest(oldVersion)
	case "unhealthy":
		receipt.Serving = false
	default:
		return 3
	}
	if lease.Current() != nil || json.NewEncoder(os.Stdout).Encode(receipt) != nil {
		return 6
	}
	// A parent crash closes its pipe. Never remain as a background service.
	_, _ = r.ReadByte()
	return 0
}

type service struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output io.ReadCloser
	reader *bufio.Reader
	cancel context.CancelFunc
	nonce  string
}

func start(ctx context.Context, dir, fault string) (*service, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	cmd := exec.CommandContext(ctx, self, "__lifecycle-service")
	cmd.Dir = dir
	cmd.Env = []string{}
	cmd.WaitDelay = time.Second
	input, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		cancel()
		return nil, err
	}
	p := &service{cmd: cmd, input: input, output: output, reader: bufio.NewReaderSize(output, limit), cancel: cancel, nonce: freshID()}
	if err := json.NewEncoder(input).Encode(challenge{p.nonce, fault}); err != nil {
		_ = p.stop()
		return nil, err
	}
	if first, err := p.reader.ReadByte(); err != nil || first != 'L' {
		_ = p.stop()
		return nil, unexpected
	}
	return p, nil
}

func (p *service) stop() error {
	if p == nil || p.cmd == nil {
		return nil
	}
	defer p.cancel()
	_ = p.input.Close()
	err := p.cmd.Wait()
	p.cmd = nil
	return err
}

// Require the challenge, live child identity, expected bytes and version,
// compatible data and service health. A process ID alone proves none of this.
func (p *service) confirm(want version, record string, window time.Duration) error {
	expired := make(chan struct{})
	timer := time.AfterFunc(window, func() { close(expired); _ = p.output.Close() })
	var got health
	err := packet(p.reader, &got)
	if !timer.Stop() {
		<-expired
		return timedOut
	}
	if err != nil {
		return err
	}
	return got.check(p.nonce, p.cmd.Process.Pid, want, record)
}

func (h health) check(nonce string, pid int, want version, record string) error {
	switch {
	case h.Schema != 1 || h.Product != product:
		return unexpected
	case h.Nonce != nonce || h.Journal != record:
		return staleReceipt
	case h.PID != pid:
		return wrongProcess
	case h.Version != want.Version:
		return wrongVersion
	case h.Image != digest(want):
		return wrongImage
	case h.DataVersion != 1 || !h.Serving:
		return unhealthy
	}
	return nil
}
