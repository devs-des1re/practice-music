package api

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"practice-music/api/downloads"
	"practice-music/api/logger"
	"practice-music/api/packages"
	"practice-music/api/refusal"
	"practice-music/api/trainer"
)

const (
	sheetTimeout  = 5 * time.Minute
	maxSheetBytes = 50 << 20
	maxSheetLog   = 4000
	sheetSwitch   = "org.audiveris.omr.sheet.ProcessingSwitches."
	sheetNotice   = "Read from a picture, which is still an experiment. Check every bar in the editor before you rely on it."
)

var sheetEndings = []string{".png", ".jpg", ".jpeg", ".tif", ".tiff", ".bmp", ".pdf"}

var sheetRun struct {
	sync.Mutex
	cancel context.CancelFunc
}

func sheetReaderPath() string {
	manager := packageStore()
	if manager == nil {
		return ""
	}
	return manager.Program(packages.SheetReader, packages.SheetProgram)
}

func sheetArguments(output, input string) []string {
	return []string{
		"-batch", "-transcribe", "-export", "-output", output,
		"-constant", sheetSwitch + "drumNotation=true",
		"-constant", sheetSwitch + "crossHeads=true",
		"--", input,
	}
}

func sheetEnding(path string) (string, error) {
	ending := strings.ToLower(filepath.Ext(path))
	if !slices.Contains(sheetEndings, ending) {
		return "", refusal.New("choose a picture (PNG, JPG, TIFF or BMP) or a PDF")
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", refusal.New("that file cannot be opened")
	}
	if info.Size() > maxSheetBytes {
		return "", refusal.New("that file is too large to read")
	}
	return ending, nil
}

func findScores(folder string) []string {
	found := []string{}
	_ = filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.EqualFold(filepath.Ext(path), ".mxl") {
			found = append(found, path)
		}
		return nil
	})
	slices.Sort(found)
	return found
}

func copyPicture(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(target, io.LimitReader(source, maxSheetBytes))
	if cerr := target.Close(); err == nil {
		err = cerr
	}
	return err
}

func scoreFromReader(folder, name string) (trainer.Chart, error) {
	scores := findScores(folder)
	if len(scores) == 0 {
		return trainer.Chart{}, refusal.New(
			"the reader could not make a score from this picture. A flat, sharp, printed page works best")
	}
	data, err := os.ReadFile(scores[0])
	if err != nil {
		return trainer.Chart{}, err
	}
	chart, err := trainer.ParseMusicXML(data, name)
	if errors.Is(err, trainer.ErrNoDrumPart) {
		return chart, refusal.New(
			"no drum music was found. The reader needs a drum clef, two thick upright bars, at the start of each line")
	}
	if err != nil {
		return chart, err
	}
	chart.Source, chart.Name = trainer.SourceSheet, name
	notes := []string{sheetNotice}
	if len(scores) > 1 {
		notes = append(notes, "The picture held more than one piece, and only the first was kept.")
	}
	chart.Warnings = append(notes, chart.Warnings...)
	return chart, chart.Normalize()
}

func runSheetReader(ctx context.Context, program, picture string, environment []string, work string) (trainer.Chart, error) {
	ending, err := sheetEnding(picture)
	if err != nil {
		return trainer.Chart{}, err
	}
	input := filepath.Join(work, "page"+ending)
	if err := copyPicture(picture, input); err != nil {
		return trainer.Chart{}, refusal.New("that file could not be read")
	}
	output := filepath.Join(work, "out")
	if err := os.MkdirAll(output, 0o700); err != nil {
		return trainer.Chart{}, err
	}
	command := exec.CommandContext(ctx, program, sheetArguments(output, input)...)
	command.Env, command.Dir = environment, work
	downloads.Contain(command)
	command.WaitDelay = 5 * time.Second
	said, runErr := command.CombinedOutput()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return trainer.Chart{}, refusal.New("reading took more than five minutes, so it was stopped")
	case ctx.Err() != nil:
		return trainer.Chart{}, refusal.New("reading was cancelled")
	}
	if runErr != nil {
		logger.Warnf("the sheet music reader ended with %v: %s", runErr, said[max(0, len(said)-maxSheetLog):])
	}
	name := strings.TrimSuffix(filepath.Base(picture), filepath.Ext(picture))
	return scoreFromReader(output, name)
}

func sheetEnvironment() []string {
	manager := packageStore()
	if manager == nil || manager.Locate(packages.SheetReader).Where != packages.FromApp {
		return os.Environ()
	}
	own := filepath.Join(configDir(), "sheet-reader-data")
	return append(os.Environ(), "APPDATA="+own, "XDG_CONFIG_HOME="+own, "XDG_DATA_HOME="+own)
}

func TrainerReadSheet(picture string) (trainer.Chart, error) {
	boot()
	program := sheetReaderPath()
	if program == "" {
		return trainer.Chart{}, refusal.New("install the sheet music reader in Settings, under Packages, first")
	}
	ctx, cancel := context.WithTimeout(context.Background(), sheetTimeout)
	defer cancel()
	sheetRun.Lock()
	if sheetRun.cancel != nil {
		sheetRun.Unlock()
		return trainer.Chart{}, refusal.New("a picture is already being read")
	}
	sheetRun.cancel = cancel
	sheetRun.Unlock()
	defer func() {
		sheetRun.Lock()
		sheetRun.cancel = nil
		sheetRun.Unlock()
	}()
	work, err := os.MkdirTemp("", "pm-sheet-*")
	if err != nil {
		return trainer.Chart{}, err
	}
	defer func() {
		if err := os.RemoveAll(work); err != nil {
			logger.Warnf("temporary sheet files were not removed: %v", err)
		}
	}()
	started := time.Now()
	chart, err := runSheetReader(ctx, program, strings.TrimSpace(picture), sheetEnvironment(), work)
	if err != nil {
		return chart, err
	}
	saved, err := storeChart(chart)
	if err == nil {
		logger.Infof("read a drum chart from a picture in %s, %d notes", time.Since(started).Round(time.Second), len(saved.Notes))
	}
	return saved, err
}

func TrainerCancelSheet() {
	boot()
	sheetRun.Lock()
	defer sheetRun.Unlock()
	if sheetRun.cancel != nil {
		sheetRun.cancel()
	}
}
