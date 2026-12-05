package cloud

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	modal "github.com/modal-labs/modal-client/go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"practice-music/api/logger"
)

const (
	maxLife      = 3 * time.Hour
	idleLife     = 2 * time.Minute
	keptErrBytes = 2000
	tagKey       = "made-by"
	tagValue     = "practicemusic"
)

type modalBox struct {
	client *modal.Client
	sb     *modal.Sandbox
}

var useProfile = false

func client(cfg Config) (*modal.Client, error) {
	if useProfile && cfg.TokenID == "" && cfg.TokenSecret == "" {
		return modal.NewClient()
	}
	if cfg.TokenID == "" || cfg.TokenSecret == "" {
		return nil, errors.New("add a Modal token first")
	}
	mc, err := modal.NewClientWithOptions(&modal.ClientParams{TokenID: cfg.TokenID, TokenSecret: cfg.TokenSecret})
	if err != nil {
		return nil, Explain(err)
	}
	return mc, nil
}

var ErrNoImage = errors.New("the cloud image could not be loaded")

var ErrNoGPU = errors.New("the graphics card on Modal could not be used, so it stopped instead of separating slowly while the card is paid for")

func image(ctx context.Context, mc *modal.Client, app *modal.App, ref string) (*modal.Image, error) {
	var img *modal.Image
	var err error
	if strings.HasPrefix(ref, "im-") {
		img, err = mc.Images.FromID(ctx, ref, nil)
	} else {
		img, err = mc.Images.FromRegistry(Pin(ctx, ref), nil).Build(ctx, app, nil)
	}
	if err == nil {
		return img, nil
	}
	code := status.Code(err)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || code == codes.Unauthenticated ||
		code == codes.PermissionDenied || code == codes.Unavailable {
		return nil, Explain(err)
	}
	return nil, plain("the cloud image "+ref+" could not be loaded on Modal. One is published with each release, so this version may not have one yet", errors.Join(ErrNoImage, err))
}

func OpenModal(ctx context.Context, cfg Config) (Box, error) {
	mc, err := client(cfg)
	if err != nil {
		return nil, err
	}
	app, err := mc.Apps.FromName(ctx, AppName, &modal.AppFromNameParams{CreateIfMissing: true})
	if err != nil {
		mc.Close()
		return nil, Explain(err)
	}
	img, err := image(ctx, mc, app, cfg.Image)
	if err != nil {
		mc.Close()
		return nil, err
	}
	sb, err := mc.Sandboxes.Create(ctx, app, img, &modal.SandboxCreateParams{
		GPU:         CleanGPU(cfg.GPU),
		CPU:         Cores,
		MemoryMiB:   MemoryMiB,
		Timeout:     maxLife,
		IdleTimeout: idleLife,
		Workdir:     remoteWork,
		Tags:        map[string]string{tagKey: tagValue},
	})
	if err != nil {
		mc.Close()
		return nil, Explain(err)
	}
	return &modalBox{client: mc, sb: sb}, nil
}

func Check(ctx context.Context, cfg Config) error {
	mc, err := client(cfg)
	if err != nil {
		return err
	}
	defer mc.Close()
	if _, err := mc.Apps.FromName(ctx, AppName, &modal.AppFromNameParams{CreateIfMissing: true}); err != nil {
		return Explain(err)
	}
	return nil
}

func Sweep(ctx context.Context, cfg Config) (int, error) {
	mc, err := client(cfg)
	if err != nil {
		return 0, err
	}
	defer mc.Close()
	app, err := mc.Apps.FromName(ctx, AppName, nil)
	if err != nil {
		var missing modal.NotFoundError
		if errors.As(err, &missing) {
			return 0, nil
		}
		return 0, Explain(err)
	}
	found, err := mc.Sandboxes.List(ctx, &modal.SandboxListParams{AppID: app.AppID, Tags: map[string]string{tagKey: tagValue}})
	if err != nil {
		return 0, Explain(err)
	}
	stopped := 0
	for sb, err := range found {
		if err != nil {
			return stopped, Explain(err)
		}
		if _, err := sb.Terminate(ctx, nil); err == nil {
			stopped++
		}
	}
	return stopped, nil
}

type plainError struct {
	text  string
	cause error
}

func (e plainError) Error() string { return e.text }

func (e plainError) Unwrap() error { return e.cause }

func plain(text string, cause error) error {
	logger.Warnf("%s (%v)", text, cause)
	return plainError{text: text, cause: cause}
}

func Explain(err error) error {
	if err == nil {
		return nil
	}
	var busy modal.ResourceExhaustedError
	var missing modal.NotFoundError
	var done plainError
	switch code := status.Code(err); {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.As(err, &done):
		return err
	case code == codes.Unauthenticated || code == codes.PermissionDenied:
		return plain("Modal refused the token. Check the token ID and secret in Settings", err)
	case code == codes.Unavailable:
		return plain("Modal could not be reached. Check your internet connection", err)
	case errors.As(err, &busy):
		return plain("Modal has no free graphics card right now, or your Modal account limit was reached", err)
	case errors.As(err, &missing):
		return plain("the cloud image was not found on Modal", err)
	}
	return fmt.Errorf("Modal: %w", err)
}

func (b *modalBox) Upload(ctx context.Context, local, remote string) error {
	return Explain(b.sb.Filesystem.CopyFromLocal(ctx, local, remote, nil))
}

func (b *modalBox) Start(ctx context.Context, args []string) (Process, error) {
	p, err := b.sb.Exec(ctx, args, &modal.SandboxExecParams{Stdout: modal.Pipe, Stderr: modal.Pipe})
	if err != nil {
		return nil, Explain(err)
	}
	out := &modalProcess{p: p, errDone: make(chan struct{})}
	go out.drainErr()
	return out, nil
}

func (b *modalBox) Output(ctx context.Context, args []string) ([]byte, error) {
	proc, err := b.Start(ctx, args)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(proc.Output())
	code, problem, err := proc.Wait(ctx)
	switch {
	case err != nil:
		return nil, err
	case readErr != nil:
		return nil, Explain(readErr)
	case code != 0:
		return nil, fmt.Errorf("%s ended with code %d: %s", args[0], code, problem)
	}
	return data, nil
}

func (b *modalBox) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := b.sb.Terminate(ctx, nil)
	b.client.Close()
	return Explain(err)
}

type modalProcess struct {
	p       *modal.ContainerProcess
	mu      sync.Mutex
	errText []byte
	errDone chan struct{}
	stop    sync.Once
}

func (m *modalProcess) drainErr() {
	defer close(m.errDone)
	buf := make([]byte, 4096)
	for {
		n, err := m.p.Stderr.Read(buf)
		if n > 0 {
			m.mu.Lock()
			m.errText = append(m.errText, buf[:n]...)
			if len(m.errText) > keptErrBytes {
				m.errText = m.errText[len(m.errText)-keptErrBytes:]
			}
			m.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (m *modalProcess) Output() io.Reader { return m.p.Stdout }

func (m *modalProcess) Stop() {
	m.stop.Do(func() { _ = m.p.Stdin.Close() })
}

func (m *modalProcess) Wait(ctx context.Context) (int, string, error) {
	code, err := m.p.Wait(ctx, nil)
	select {
	case <-m.errDone:
	case <-time.After(2 * time.Second):
	}
	m.mu.Lock()
	text := strings.TrimSpace(string(m.errText))
	m.mu.Unlock()
	return code, text, Explain(err)
}
