package api

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"practice-music/api/logfile"
	"practice-music/api/logger"
	"practice-music/api/refusal"
	"practice-music/api/report"
	"practice-music/api/update"
)

const (
	logViewLines     = 200
	reportLogLines   = 60
	reportLogRunes   = 12000
	crashKeepBytes   = 16 * 1024
	screenLinesEach  = 60
	screenLineWindow = time.Minute
	screenLineRunes  = 600
)

var (
	logWriter    *logfile.Writer
	screenMu     sync.Mutex
	screenSince  time.Time
	screenCount  int
	screenMissed int
)

type LogInfo struct {
	Path   string   `json:"path"`
	Folder string   `json:"folder"`
	Bytes  int64    `json:"bytes"`
	Lines  []string `json:"lines"`
	Error  string   `json:"error"`
}

func startLogging(dir string) {
	folder := filepath.Join(dir, "logs")
	writer, err := logfile.Open(folder, logfile.DefaultBytes, logfile.DefaultKeep)
	if err != nil {
		logger.Warnf("nothing is being saved to a log file: %v", err)
		return
	}
	logWriter = writer
	logger.SetOutput(logfile.Tee(writer, io.Writer(os.Stderr)))
	logger.Infof("PracticeMusic %s started on %s %s", Version, runtime.GOOS, runtime.GOARCH)
	crashPath := filepath.Join(folder, "crash.log")
	if last := logfile.TakeCrash(crashPath, crashKeepBytes); last != "" {
		logger.Errorf("the last run ended with a crash:\n%s", last)
	}
	crashFile, err := os.OpenFile(crashPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		logger.Warnf("crashes will not be saved: %v", err)
		return
	}
	defer crashFile.Close()
	if err := debug.SetCrashOutput(crashFile, debug.CrashOptions{}); err != nil {
		logger.Warnf("crashes will not be saved: %v", err)
	}
}

func LogSummary() LogInfo {
	boot()
	if logWriter == nil {
		return LogInfo{Lines: []string{}, Error: "The log file could not be opened, so nothing is being saved."}
	}
	return LogInfo{
		Path:   logWriter.Path(),
		Folder: logWriter.Dir(),
		Bytes:  logWriter.TotalBytes(),
		Lines:  logWriter.Recent(logViewLines),
	}
}

func OpenLogFolder() error {
	boot()
	if logWriter == nil {
		return refusal.New("there is no log folder to open")
	}
	if err := update.Open(logWriter.Dir()); err != nil {
		return refusal.Errorf("the log folder could not be opened: %w", err)
	}
	return nil
}

func recentLogForReport() string {
	if logWriter == nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	lines := logWriter.Recent(reportLogLines)
	text := []rune(report.Scrub(strings.Join(lines, "\n"), home))
	if len(text) > reportLogRunes {
		text = text[len(text)-reportLogRunes:]
	}
	return string(text)
}

func allowScreenLine(now time.Time) (bool, int) {
	screenMu.Lock()
	defer screenMu.Unlock()
	missed := 0
	if now.Sub(screenSince) >= screenLineWindow {
		missed = screenMissed
		screenSince, screenCount, screenMissed = now, 0, 0
	}
	if screenCount >= screenLinesEach {
		screenMissed++
		return false, missed
	}
	screenCount++
	return true, missed
}

func ScreenLog(level, text string) {
	boot()
	allowed, missed := allowScreenLine(time.Now())
	if missed > 0 {
		logger.Warnf("screen: %d more messages were not saved", missed)
	}
	if !allowed {
		return
	}
	home, _ := os.UserHomeDir()
	clean := []rune(strings.Join(strings.Fields(report.Scrub(text, home)), " "))
	if len(clean) > screenLineRunes {
		clean = clean[:screenLineRunes]
	}
	if level == "error" {
		logger.Errorf("screen: %s", string(clean))
		return
	}
	logger.Warnf("screen: %s", string(clean))
}
