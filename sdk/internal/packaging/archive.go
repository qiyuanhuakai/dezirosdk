package packaging

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

type interruptible struct {
	ctx    context.Context
	reader io.Reader
}

func (r interruptible) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(b)
}

// Use fixed archive metadata. The executable is typed and checked again
// through the public archive reader after the archive is closed.
func archive(ctx context.Context, src, dest, entry string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 256<<20 {
		return errors.New("executable size outside the portable profile")
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer out.Close()
	epoch := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	copyBody := func(w io.Writer) error {
		n, err := io.Copy(w, interruptible{ctx, io.LimitReader(in, info.Size()+1)})
		if err != nil {
			return err
		}
		if n != info.Size() {
			return errors.New("executable changed during packaging")
		}
		return nil
	}
	if strings.HasSuffix(dest, ".zip") {
		z := zip.NewWriter(out)
		h := zip.FileHeader{Name: entry, Method: zip.Deflate, Modified: epoch}
		h.SetMode(0755)
		file, err := z.CreateHeader(&h)
		if err != nil {
			return err
		}
		if err := copyBody(file); err != nil {
			return err
		}
		if err := z.Close(); err != nil {
			return err
		}
	} else {
		gz := gzip.NewWriter(out)
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: entry, Typeflag: tar.TypeReg, Mode: 0755, Size: info.Size(), ModTime: epoch, Format: tar.FormatUSTAR}); err != nil {
			return err
		}
		if err := copyBody(tw); err != nil {
			return err
		}
		if err := tw.Close(); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	return out.Close()
}
