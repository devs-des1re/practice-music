package api

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/engine"
	"practice-music/api/library"
	"practice-music/api/logger"
	"practice-music/api/persist"
	"practice-music/api/refusal"
)

const (
	recordingFolder = "Recordings"
	recordingTag    = "recording"
	emptyWavBytes   = 44
)

type RecordingState struct {
	Active  bool    `json:"active"`
	Seconds float64 `json:"seconds"`
	Finish  int     `json:"finish"`
	Saved   string  `json:"saved"`
	Problem string  `json:"problem"`
}

var RecordingStream = krate.NewSignal(RecordingState{})

type pendingTake struct {
	Path string `json:"path"`
}

var (
	takeMu      sync.Mutex
	finishMu    sync.Mutex
	takePath    string
	takeNote    string
	takeFinishN int
)

func currentTake() string {
	takeMu.Lock()
	defer takeMu.Unlock()
	return takePath
}

func setTake(path string) {
	takeMu.Lock()
	defer takeMu.Unlock()
	takePath = path
	if takeNote == "" {
		return
	}
	if path == "" {
		_ = os.Remove(takeNote)
		return
	}
	if err := persist.Save(takeNote, pendingTake{Path: path}); err != nil {
		logger.Warnf("could not note the running recording: %v", err)
	}
}

func takeName(now time.Time) string {
	return "Recording " + now.Format("2006-01-02 15.04.05") + ".wav"
}

func StartRecording() (RecordingState, error) {
	boot()
	if lib == nil {
		return RecordingStream.Get(), errLibrary()
	}
	dir, err := libraryHome()
	if err != nil {
		return RecordingStream.Get(), err
	}
	dir = filepath.Join(dir, recordingFolder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return RecordingStream.Get(), err
	}
	finishMu.Lock()
	defer finishMu.Unlock()
	if currentTake() != "" {
		return RecordingStream.Get(), refusal.New("a recording is already running")
	}
	if !AudioStream.Get().Running {
		return RecordingStream.Get(), refusal.New("audio is not running, so there is nothing to record")
	}
	path := uniquePath(dir, takeName(time.Now()))
	setTake(path)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sup.RecordStart(ctx, path); err != nil {
		setTake("")
		return RecordingStream.Get(), err
	}
	next := RecordingState{Active: true, Finish: takeFinishN}
	RecordingStream.Set(next)
	logger.Infof("recording started: %s", filepath.Base(path))
	ruleTransport("record_start", 0, "")
	return next, nil
}

func StopRecording() (RecordingState, error) {
	boot()
	path := currentTake()
	if path == "" {
		return RecordingStream.Get(), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	frame, err := sup.RecordStop(ctx)
	if err != nil {
		logger.Warnf("the engine did not confirm the end of the recording: %v", err)
		frame = engine.RecordingFrame{}
	}
	return finishTake(path, frame), nil
}

func handleRecordingFrame(frame engine.RecordingFrame) {
	if frame.Path == "" || frame.Path != currentTake() {
		return
	}
	if !frame.Recording {
		go finishTake(frame.Path, frame)
		return
	}
	RecordingStream.Update(func(s RecordingState) RecordingState {
		if s.Active {
			s.Seconds = frame.Seconds
		}
		return s
	})
}

func abandonTake() {
	if path := currentTake(); path != "" {
		go finishTake(path, engine.RecordingFrame{Error: "the audio engine stopped during the recording"})
	}
}

func finishTake(path string, frame engine.RecordingFrame) RecordingState {
	finishMu.Lock()
	defer finishMu.Unlock()
	if path == "" || currentTake() != path {
		return RecordingStream.Get()
	}
	if frame.Dropped > 0 {
		logger.Warnf("the recording missed %d blocks of sound", frame.Dropped)
	}
	title, problem := keepTake(lib, path, func(p string) (int64, error) { return finishNewFile(p, "", false) })
	if frame.Error != "" {
		problem = frame.Error
	}
	setTake("")
	takeFinishN++
	ruleTransport("record_stop", 0, "")
	next := RecordingState{Seconds: frame.Seconds, Finish: takeFinishN, Saved: title, Problem: problem}
	RecordingStream.Set(next)
	if title != "" {
		bumpLibrary()
		logger.Infof("recording saved: %s", filepath.Base(path))
	}
	return next
}

func keepTake(db *library.DB, path string, index func(string) (int64, error)) (string, string) {
	info, err := os.Stat(path)
	if err != nil {
		return "", "the recording file is missing"
	}
	if info.Size() <= emptyWavBytes {
		_ = os.Remove(path)
		return "", "nothing was recorded"
	}
	id, err := index(path)
	if err != nil {
		return "", "the recording is saved as " + filepath.Base(path) + " but could not be added to the library"
	}
	if err := db.AddTag(id, recordingTag); err != nil {
		logger.Warnf("could not tag the recording: %v", err)
	}
	song, err := db.Get(id)
	if err != nil {
		return library.TitleFromPath(path), ""
	}
	return song.Title, ""
}

func recoverTake(note string) {
	takeMu.Lock()
	takeNote = note
	takeMu.Unlock()
	var left pendingTake
	found, err := persist.Load(note, &left)
	if err != nil {
		logger.Warnf("could not read the note about an unfinished recording: %v", err)
	}
	if !found || left.Path == "" || lib == nil {
		return
	}
	title, problem := keepTake(lib, left.Path, func(p string) (int64, error) { return finishNewFile(p, "", false) })
	if title != "" {
		logger.Infof("recovered an unfinished recording: %s", filepath.Base(left.Path))
		bumpLibrary()
	} else {
		logger.Warnf("an unfinished recording was not recovered: %s", problem)
	}
	_ = os.Remove(note)
}
