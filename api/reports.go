package api

import (
	"context"
	"net/http"
	"os"
	"runtime"
	"time"

	"practice-music/api/logger"
	"practice-music/api/refusal"
	"practice-music/api/report"
)

const releaseDSN = ""

const reportTimeout = 20 * time.Second

type ReportDraft struct {
	CanSend bool   `json:"canSend"`
	Details string `json:"details"`
	Log     string `json:"log"`
}

func reportAddress() (string, report.Info) {
	info := report.Info{Version: Version, Environment: "production", OS: runtime.GOOS, Arch: runtime.GOARCH}
	if releaseDSN != "" {
		return releaseDSN, info
	}
	info.Environment = "development"
	return os.Getenv("RUSTRAK_DSN"), info
}

func tidyCrash(crash report.Crash) report.Crash {
	home, _ := os.UserHomeDir()
	return report.Clean(crash, home)
}

func PrepareReport(crash report.Crash) ReportDraft {
	address, info := reportAddress()
	_, err := report.ParseDSN(address)
	return ReportDraft{CanSend: err == nil, Details: report.Describe(tidyCrash(crash), info), Log: recentLogForReport()}
}

func SendReport(crash report.Crash, note string, includeLog bool) error {
	address, info := reportAddress()
	if includeLog {
		info.Log = recentLogForReport()
	}
	target, err := report.ParseDSN(address)
	if err != nil {
		return refusal.New("this copy of PracticeMusic is not set up to send reports")
	}
	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()
	if err := report.Submit(ctx, http.DefaultClient, target, tidyCrash(crash), note, info, time.Now()); err != nil {
		logger.Warnf("bug report not sent: %v", err)
		return refusal.Errorf("%w", err)
	}
	logger.Infof("bug report sent")
	return nil
}
