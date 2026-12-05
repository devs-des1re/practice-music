package cloud

import (
	"context"
	"io"
)

const (
	AppName       = "practicemusic"
	remoteEngine  = "/opt/pm/pm-engine"
	remoteRuntime = "/opt/stems"
	remoteSix     = "/opt/models/six.gguf"
	remoteDrums   = "/opt/models/drums.gguf"
	remoteVocals  = "/opt/models/vocals.gguf"
	remoteWork    = "/work"
	remoteWorkers = 3
	remoteThreads = 2
)

type Config struct {
	TokenID     string
	TokenSecret string
	GPU         string
	Image       string
}

func (c Config) same(other Config) bool {
	return c == other
}

type Box interface {
	Upload(ctx context.Context, local, remote string) error
	Start(ctx context.Context, args []string) (Process, error)
	Output(ctx context.Context, args []string) ([]byte, error)
	Close() error
}

type Process interface {
	Output() io.Reader
	Stop()
	Wait(ctx context.Context) (int, string, error)
}

type Opener func(ctx context.Context, cfg Config) (Box, error)
