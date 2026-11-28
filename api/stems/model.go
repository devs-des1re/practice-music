package stems

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	ModelName    = "htdemucs_6s"
	ModelCommit  = "49df9b6989cf2150840ea65b0bef77a2e471b678"
	ModelFile    = "htdemucs_6s_fp16weights.onnx"
	ModelURL     = "https://huggingface.co/StemSplitio/htdemucs-6s-onnx/resolve/" + ModelCommit + "/" + ModelFile
	ModelBytes   = 136428532
	ModelDigest  = "7ce55792e2231c93fbf92de95f5fd5b3a5e6c89f7db690dfd693e8f1dce56869"
	ModelSource  = "https://huggingface.co/StemSplitio/htdemucs-6s-onnx"
	ModelCredit  = "HT Demucs by Meta, converted to ONNX by StemSplitio"
	ModelLicense = "MIT, as listed on the model page"
)

type Model struct {
	Dir         string
	URL         string
	File        string
	Size        int64
	Digest      string
	Client      *http.Client
	ValidateURL func(*url.URL) error
	OnProgress  func(done int64)
}

func NewModel(dir string) *Model {
	return &Model{
		Dir:         dir,
		URL:         ModelURL,
		File:        ModelFile,
		Size:        ModelBytes,
		Digest:      ModelDigest,
		Client:      &http.Client{Timeout: 60 * time.Minute},
		ValidateURL: requireHuggingFace,
	}
}

func requireHuggingFace(u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	trusted := host == "huggingface.co" || strings.HasSuffix(host, ".huggingface.co") || strings.HasSuffix(host, ".hf.co")
	if u.Scheme != "https" || !trusted {
		return fmt.Errorf("refusing to download from %s", u.Host)
	}
	return nil
}

func (m *Model) Path() string {
	return filepath.Join(m.Dir, m.File)
}

func (m *Model) Installed() bool {
	info, err := os.Stat(m.Path())
	return err == nil && info.Mode().IsRegular() && info.Size() == m.Size
}

func (m *Model) Remove() error {
	_ = os.Remove(m.Path() + ".part")
	if err := os.Remove(m.Path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

type meter struct {
	ctx    context.Context
	reader io.Reader
	done   int64
	last   time.Time
	notify func(int64)
}

func (r *meter) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	r.done += int64(n)
	if r.notify != nil && (time.Since(r.last) >= 200*time.Millisecond || err != nil) {
		r.last = time.Now()
		r.notify(r.done)
	}
	return n, err
}

func (m *Model) Install(ctx context.Context) error {
	address, err := url.Parse(m.URL)
	if err != nil {
		return err
	}
	if err := m.ValidateURL(address); err != nil {
		return err
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "PracticeMusic")
	client := *m.Client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return m.ValidateURL(next.URL)
	}
	response, err := client.Do(request)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			return fmt.Errorf("the download did not start: %w", wrapped.Err)
		}
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %s", response.Status)
	}
	part := m.Path() + ".part"
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	sum := sha256.New()
	body := &meter{ctx: ctx, reader: io.LimitReader(response.Body, m.Size+1), notify: m.OnProgress}
	written, err := io.Copy(io.MultiWriter(out, sum), body)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if written != m.Size || hex.EncodeToString(sum.Sum(nil)) != m.Digest {
		return errors.New("the download does not match the expected model, so nothing was installed")
	}
	return os.Rename(part, m.Path())
}
