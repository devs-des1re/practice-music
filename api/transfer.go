package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"practice-music/api/bundle"
	"practice-music/api/drums"
	"practice-music/api/logger"
	"practice-music/api/metronome"
	"practice-music/api/mixer"
	"practice-music/api/refusal"
)

type TransferResult struct {
	Path   string   `json:"path"`
	Scenes int      `json:"scenes"`
	Sounds int      `json:"sounds"`
	Drums  bool     `json:"drums"`
	Notes  []string `json:"notes"`
}

func writeBackup(path string, b bundle.Bundle) (int, []string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, nil, fmt.Errorf("create the folder: %w", err)
	}
	handle, err := os.CreateTemp(filepath.Dir(path), ".practicemusic-*")
	if err != nil {
		return 0, nil, fmt.Errorf("write the backup: %w", err)
	}
	temporary := handle.Name()
	sounds, notes, err := bundle.Pack(handle, b)
	if cerr := handle.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(temporary, path)
	}
	if err != nil {
		_ = os.Remove(temporary)
		return 0, nil, fmt.Errorf("write the backup: %w", err)
	}
	return sounds, notes, nil
}

func ExportSettings(path string) (TransferResult, error) {
	boot()
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return TransferResult{}, refusal.New("choose where to save the export")
	}
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		path += ".zip"
	}
	doc, _, err := store.Load()
	if err != nil {
		return TransferResult{}, err
	}
	var entries []bundle.SceneEntry
	if lib != nil {
		scenes, err := lib.Scenes()
		if err != nil {
			return TransferResult{}, err
		}
		for _, sc := range scenes {
			if !json.Valid([]byte(sc.Data)) {
				continue
			}
			entries = append(entries, bundle.SceneEntry{Name: sc.Name, Data: json.RawMessage(sc.Data)})
		}
	}
	sessMu.Lock()
	m := copyMixer(mixState)
	met := copyMetronome(metroState)
	sessMu.Unlock()
	b := bundle.Build("PracticeMusic "+Version, doc, m, met, entries, time.Now())
	kitSettings := drumSnapshot()
	b.Drums = &kitSettings
	b.Rules = rulesForBackup()
	b.Charts = chartsForBackup()
	sounds, notes, err := writeBackup(path, b)
	if err != nil {
		return TransferResult{}, err
	}
	logger.Infof("backup written to %s with %d drum sounds", path, sounds)
	return TransferResult{Path: path, Scenes: len(entries), Sounds: sounds, Drums: true, Notes: notes}, nil
}

func knownDevices() map[string]bool {
	list, err := Devices()
	if err != nil {
		return nil
	}
	known := make(map[string]bool, len(list.Devices))
	for _, d := range list.Devices {
		known[d.ID] = true
	}
	return known
}

func ImportSettings(path string) (TransferResult, error) {
	boot()
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return TransferResult{}, refusal.New("choose the file to import")
	}
	home, _ := os.UserHomeDir()
	b, notes, err := bundle.Open(path, filepath.Join(configDir(), "sounds", "restored"), home)
	if err != nil {
		return TransferResult{}, err
	}
	incoming := b.Settings
	if known := knownDevices(); known != nil {
		var dropped []string
		incoming, dropped = bundle.DropMissingDevices(incoming, known)
		for _, label := range dropped {
			notes = append(notes, fmt.Sprintf("The %s from that file is not connected here, so the system default is used.", label))
		}
	}
	saved, err := store.Save(incoming)
	if err != nil {
		return TransferResult{}, err
	}
	imported := 0
	if lib != nil {
		for _, sc := range b.Scenes {
			if _, err := lib.SaveScene(sc.Name, string(sc.Data)); err != nil {
				notes = append(notes, fmt.Sprintf("The scene %q was skipped: %v", sc.Name, err))
				continue
			}
			imported++
		}
	} else if len(b.Scenes) > 0 {
		notes = append(notes, "The library is not available, so scenes were not imported.")
	}
	if b.Drums != nil {
		incoming := *b.Drums
		if _, err := storeDrums(func(drums.Settings) (drums.Settings, error) { return incoming, nil }); err != nil {
			notes = append(notes, fmt.Sprintf("The drum settings were not fully applied: %v", err))
		}
		if incoming.Kit == drums.KitMuldjord && kitRoot() == "" {
			notes = append(notes, "The drum settings use the MuldjordKit recordings, which are not installed on this computer.")
		}
	}
	if len(b.Rules) > 0 {
		if err := restoreRules(b.Rules); err != nil {
			notes = append(notes, fmt.Sprintf("The hands-free rules were not restored: %v", err))
		}
	}
	if restored := restoreCharts(b.Charts); restored < len(b.Charts) {
		notes = append(notes, fmt.Sprintf("%d trainer charts could not be restored.", len(b.Charts)-restored))
	}
	sessMu.Lock()
	mixState = mixer.Normalize(b.Mixer)
	metroState = metronome.Normalize(b.Metronome)
	sessMu.Unlock()
	scheduleSave()
	applyAudioSettings(saved)
	if audioRunning() {
		ctx, cancel := mixCtx()
		if _, err := pushSession(ctx, true); err != nil {
			notes = append(notes, "The audio engine did not accept all of the imported mixer settings.")
		}
		cancel()
	}
	ActiveScene.Set(SceneStatus{})
	SessionEpoch.Update(func(n int) int { return n + 1 })
	bumpScenes()
	logger.Infof("backup imported from %s (%d scenes, drums %t)", path, imported, b.Drums != nil)
	return TransferResult{Path: path, Scenes: imported, Sounds: len(b.Sounds), Drums: b.Drums != nil, Notes: notes}, nil
}
