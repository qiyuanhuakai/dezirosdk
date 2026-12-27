package trial

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

// An exact URL-to-file table. Local requests never hit DNS or a proxy.
// Unknown metadata (notably the next rotated root) must stay absent.
type localFiles map[string]string

func (m localFiles) RoundTrip(q *http.Request) (*http.Response, error) {
	if err := q.Context().Err(); err != nil {
		return nil, err
	}
	if q.Method != http.MethodGet || q.Body != nil {
		return nil, invalid
	}
	path, ok := m[q.URL.String()]
	if !ok {
		return &http.Response{StatusCode: 404, Body: http.NoBody, Header: http.Header{}, Request: q}, nil
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > v.MaxFile {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) || st.Size() != actual.Size() {
		f.Close()
		return nil, invalid
	}
	return &http.Response{StatusCode: 200, Body: f, ContentLength: st.Size(), Header: http.Header{}, Request: q}, nil
}

func (r *Report) consume(ctx context.Context, q rehearsal.Request, site string, audit release.AuditResult) (err error) {
	scratch, err := os.MkdirTemp(filepath.Dir(q.Store), ".trial-client-*")
	if err != nil {
		return err
	}
	defer func() {
		if e := os.RemoveAll(scratch); e != nil {
			err = errors.Join(err, e)
			r.Cleaned = false
		}
	}()
	cache := filepath.Join(scratch, "staging")
	if err := os.Mkdir(cache, 0700); err != nil {
		return err
	}
	cfg, err := trust.Load(q.Root, q.Policy, filepath.Join(scratch, "history"))
	if err != nil {
		return err
	}
	if cfg.Policy.Digest() != r.Policy || v.Digest(cfg.InitialRoot) != r.Root {
		return mismatch
	}
	metadata := localFiles{}
	prefix := "updates/v2/" + r.ID + "/"
	for _, name := range []string{"timestamp.json", "1.snapshot.json", "1.targets.json", r.Catalog + ".catalog.json"} {
		metadata["https://deziro.qiyuaner.moe/"+prefix+name] = filepath.Join(site, filepath.FromSlash(prefix), name)
	}
	snapshot, err := cfg.RefreshSite(ctx, metadata)
	if err != nil {
		return err
	}
	if !snapshot.ValidUntil().Equal(*r.Until) {
		return mismatch
	}
	for _, e := range audit.Assets {
		m, err := r.stage(ctx, snapshot, cache, filepath.Join(q.Artifacts, r.Tag, e.Asset.Name), e)
		if err != nil {
			return err
		}
		r.Staged = append(r.Staged, m)
	}
	if err := snapshot.Current(time.Now()); err != nil {
		return err
	}
	report, err := update.DefaultCachePolicy().Prune(ctx, cache)
	if err != nil {
		return err
	}
	if report != (update.CacheReport{}) {
		return v.Failure{Code: v.StorageError}
	}
	r.Cleaned = true
	return ctx.Err()
}

func (r *Report) stage(ctx context.Context, snapshot *trust.Verified, cache, path string, e artifact.Evidence) (out Measurement, err error) {
	session, d, err := portable.Discover(ctx, snapshot, r.Current, e.Target, r.Preview)
	if err != nil {
		return out, err
	}
	if d.Status != v.Allow {
		return out, v.Failure{Code: d.Code}
	}
	if session == nil {
		return out, missing
	}
	defer func() {
		if e := session.Close(); e != nil {
			err = errors.Join(err, e)
		}
	}()
	if d.Subject.ID != r.ID || d.Subject.Version != r.Tag || d.Subject.Target != e.Target || d.Subject.Asset == nil || *d.Subject.Asset != e.Asset || d.CatalogDigest != r.Catalog || d.PolicyDigest != r.Policy {
		return out, mismatch
	}
	url := "https://github.com/" + v.Owner + r.ID + "/releases/download/" + r.Tag + "/" + e.Asset.Name
	client := update.Client{Transport: localFiles{url: path}}
	var interrupted *partialTransfer
	if r.ResumeCheck {
		interrupted = &partialTransfer{url: url, path: path, asset: e.Asset}
		client.Transport = interrupted
	}
	policy := update.DefaultCachePolicy()
	last := int64(-1)
	options := update.StageOptions{Cache: &policy, Resume: r.ResumeCheck, Progress: func(p update.TransferProgress) { last = p.Written }}
	if err := session.StageWithOptions(ctx, client, cache, options); err != nil {
		return out, err
	}
	if last != e.Asset.Size {
		return out, io.ErrUnexpectedEOF
	}
	var resumed *ResumeReceipt
	if interrupted != nil {
		if interrupted.calls != 2 || interrupted.offset <= 0 {
			return out, missing
		}
		resumed = &ResumeReceipt{Scope: "simulated_http_range", Offset: interrupted.offset, Remaining: e.Asset.Size - interrupted.offset, Requests: interrupted.calls}
	}
	var receipt *PipeReceipt
	var checked artifact.Evidence
	if r.PipeCheck {
		checked, err = session.ObserveArchive(ctx, func(active context.Context, reader io.Reader) error {
			p, err := pipeCheck(active, snapshot, d, r.Current, r.Preview, reader)
			if err != nil {
				return err
			}
			receipt = p
			return nil
		})
	} else {
		checked, err = session.InspectArchive(ctx)
	}
	if err != nil {
		return out, err
	}
	if checked.Asset != e.Asset || checked.Binary.SHA256 != e.Binary.SHA256 || checked.Binary.Program != e.Binary.Program {
		return out, mismatch
	}
	if r.PipeCheck && (receipt == nil || receipt.Size != e.Asset.Size || receipt.SHA256 != e.Asset.SHA256) {
		return out, missing
	}
	return Measurement{Target: e.Target, Asset: checked.Asset, Entry: checked.Binary.Entry, Revision: checked.Binary.Revision, ProgramDigest: checked.Binary.SHA256, Pipe: receipt, Resume: resumed}, nil
}
