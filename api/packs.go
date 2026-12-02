package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/library"
	"practice-music/api/logger"
	"practice-music/api/refusal"
	"practice-music/api/songpack"
	"practice-music/api/stems"
)

const (
	packExporting = "export"
	packImporting = "import"
	packFolder    = "Song packs"
)

type PackStatus struct {
	Running bool     `json:"running"`
	Mode    string   `json:"mode"`
	Done    int64    `json:"done"`
	Total   int64    `json:"total"`
	Title   string   `json:"title"`
	Message string   `json:"message"`
	Error   string   `json:"error"`
	Notes   []string `json:"notes"`
}

var PackStream = krate.NewSignal(PackStatus{Notes: []string{}})

var (
	packMu     sync.Mutex
	packStatus = PackStatus{Notes: []string{}}
	packStop   context.CancelFunc
)

func publishPackLocked() {
	next := packStatus
	next.Notes = append([]string{}, next.Notes...)
	PackStream.Set(next)
}

func packUpdate(change func(*PackStatus)) {
	packMu.Lock()
	defer packMu.Unlock()
	change(&packStatus)
	publishPackLocked()
}

func startPack(mode string, work func(context.Context, songpack.Progress) (string, []string, error)) error {
	packMu.Lock()
	if packStatus.Running {
		packMu.Unlock()
		return refusal.New("a song pack is already being made or opened")
	}
	ctx, cancel := context.WithCancel(context.Background())
	packStop = cancel
	packStatus = PackStatus{Running: true, Mode: mode, Notes: []string{}}
	publishPackLocked()
	packMu.Unlock()
	go func() {
		defer cancel()
		message, notes, err := work(ctx, func(done, total int64, title string) {
			packUpdate(func(s *PackStatus) { s.Done, s.Total, s.Title = done, total, title })
		})
		packUpdate(func(s *PackStatus) {
			s.Running = false
			s.Notes = append([]string{}, notes...)
			switch {
			case ctx.Err() != nil:
				s.Message = "Cancelled."
			case err != nil:
				s.Error = err.Error()
			default:
				s.Message = message
			}
		})
		if err != nil && ctx.Err() == nil {
			logger.Warnf("song pack %s failed: %v", mode, err)
		}
	}()
	return nil
}

func CancelSongPack() {
	boot()
	packMu.Lock()
	defer packMu.Unlock()
	if packStop != nil {
		packStop()
	}
}

func DismissSongPack() {
	boot()
	packUpdate(func(s *PackStatus) {
		if !s.Running {
			*s = PackStatus{Notes: []string{}}
		}
	})
}

func packSource(songID int64) (songpack.Source, error) {
	song, err := lib.Get(songID)
	if err != nil {
		return songpack.Source{}, err
	}
	out := songpack.Source{
		Path: song.Path,
		Song: songpack.Song{
			Title: song.Title, Artist: song.Artist, Album: song.Album, Tags: song.Tags,
			DurationMs: song.DurationMs, Kind: song.Kind, Sections: []songpack.Section{},
		},
	}
	grid, err := lib.GetGrid(songID)
	switch {
	case err == nil:
		out.Song.Grid = &grid
	case !errors.Is(err, library.ErrNotFound):
		return songpack.Source{}, err
	}
	sections, err := lib.Sections(songID)
	if err != nil {
		return songpack.Source{}, err
	}
	for _, section := range sections {
		out.Song.Sections = append(out.Song.Sections, songpack.Section{Name: section.Name, StartMs: section.StartMs, EndMs: section.EndMs})
	}
	_, cache := instrumentParts()
	if entry, ok := cache.Entry(song.Path); ok {
		out.PartFolder = entry.Folder
		out.Song.Instruments = &songpack.Instruments{
			Model: entry.Model, Frames: entry.Frames, Parts: entry.Parts, Mix: cache.SavedMix(song.Path),
		}
	}
	return out, nil
}

func plural(count int, word string) string {
	if count == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", count, word)
}

func ExportSongPack(songIDs []int64, path string) error {
	boot()
	if lib == nil {
		return errLibrary()
	}
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return refusal.New("choose where to save the song pack")
	}
	if !strings.EqualFold(filepath.Ext(path), songpack.Extension) {
		path += songpack.Extension
	}
	sources := []songpack.Source{}
	for _, id := range songIDs {
		source, err := packSource(id)
		if err != nil {
			return err
		}
		sources = append(sources, source)
	}
	if len(sources) == 0 {
		return refusal.New("choose at least one song")
	}
	without := 0
	for _, source := range sources {
		if source.Song.Instruments == nil {
			without++
		}
	}
	return startPack(packExporting, func(ctx context.Context, notify songpack.Progress) (string, []string, error) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", nil, err
		}
		handle, err := os.CreateTemp(filepath.Dir(path), ".practicemusic-pack-*")
		if err != nil {
			return "", nil, fmt.Errorf("the song pack could not be written: %w", err)
		}
		temporary := handle.Name()
		err = songpack.Write(ctx, handle, "PracticeMusic "+Version, sources, notify)
		if cerr := handle.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(temporary, path)
		}
		if err != nil {
			_ = os.Remove(temporary)
			return "", nil, err
		}
		notes := []string{}
		if without > 0 {
			notes = append(notes, plural(without, "song")+" had no separated instruments, so only the song itself was added.")
		}
		logger.Infof("song pack written to %s with %d songs", path, len(sources))
		return "Saved " + plural(len(sources), "song") + " to " + path + ".", notes, nil
	})
}

func songByPath(path string) (int64, bool) {
	files, err := lib.Files()
	if err != nil {
		return 0, false
	}
	state, ok := files[path]
	return state.ID, ok
}

func addPackedSong(song songpack.Song, path string) (int64, error) {
	if id, ok := songByPath(path); ok {
		return id, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	kind, ok := library.KindOf(path)
	if !ok {
		return 0, errors.New("it is not a song file")
	}
	title := strings.TrimSpace(song.Title)
	if title == "" {
		title = library.TitleFromPath(path)
	}
	id, err := lib.Upsert(library.Song{
		Path: path, Title: title, Artist: song.Artist, Album: song.Album, DurationMs: song.DurationMs,
		Kind: kind, Size: info.Size(), Mtime: info.ModTime().UnixMilli(),
	})
	if err != nil {
		return 0, err
	}
	for _, tag := range song.Tags {
		if err := lib.AddTag(id, tag); err != nil {
			logger.Warnf("a tag from the pack was skipped: %v", err)
		}
	}
	return id, nil
}

func addPracticeNotes(id int64, song songpack.Song) []string {
	notes := []string{}
	if song.Grid != nil {
		if _, err := lib.GetGrid(id); errors.Is(err, library.ErrNotFound) {
			if err := lib.SaveGrid(id, *song.Grid); err != nil {
				notes = append(notes, "The beat grid of "+song.Title+" was not usable.")
			}
		}
	}
	existing, err := lib.Sections(id)
	if err != nil || len(existing) > 0 {
		return notes
	}
	for _, section := range song.Sections {
		if _, err := lib.SaveSection(id, section.Name, section.StartMs, section.EndMs); err != nil {
			notes = append(notes, fmt.Sprintf("A section of %s was skipped: %v.", song.Title, err))
		}
	}
	return notes
}

func addPackedInstruments(ctx context.Context, pack *songpack.Pack, index int, path string, done *int64, notify songpack.Progress) error {
	song := pack.Manifest.Songs[index]
	if song.Instruments == nil {
		return nil
	}
	_, cache := instrumentParts()
	if entry, ok := cache.Entry(path); ok && len(entry.Parts) >= len(song.Instruments.Parts) {
		return nil
	}
	source, err := stems.Describe(path)
	if err != nil {
		return err
	}
	if err := pack.PlaceParts(ctx, index, cache.Working(path), done, notify); err != nil {
		cache.Discard(path)
		return err
	}
	parts := song.Instruments.Parts
	if err := cache.Commit(source, song.Instruments.Frames, parts, song.Instruments.Model); err != nil {
		cache.Discard(path)
		return err
	}
	names := []string{}
	mix := []stems.Channel{}
	for name, channel := range song.Instruments.Mix {
		if stems.ValidPart(name) && !slices.Contains(names, name) {
			names = append(names, name)
			mix = append(mix, channel)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return cache.SaveMix(path, names, mix)
}

func ImportSongPack(path string) error {
	boot()
	if lib == nil {
		return errLibrary()
	}
	dir, err := libraryHome()
	if err != nil {
		return err
	}
	pack, err := songpack.Open(strings.TrimSpace(path))
	if err != nil {
		return err
	}
	err = startPack(packImporting, func(ctx context.Context, notify songpack.Progress) (string, []string, error) {
		defer pack.Close()
		target := filepath.Join(dir, packFolder)
		done := int64(0)
		added := 0
		notes := []string{}
		for index, song := range pack.Manifest.Songs {
			file, _, err := pack.PlaceSong(ctx, index, target, &done, notify)
			if err != nil {
				if ctx.Err() != nil {
					return "", notes, err
				}
				notes = append(notes, fmt.Sprintf("%s was skipped: %v.", song.Title, err))
				continue
			}
			id, err := addPackedSong(song, file)
			if err != nil {
				notes = append(notes, fmt.Sprintf("%s was not added to the library: %v.", song.Title, err))
				continue
			}
			added++
			notes = append(notes, addPracticeNotes(id, song)...)
			if err := addPackedInstruments(ctx, pack, index, file, &done, notify); err != nil {
				if ctx.Err() != nil {
					return "", notes, err
				}
				notes = append(notes, fmt.Sprintf("The instruments of %s were not added: %v.", song.Title, err))
			}
			bumpLibrary()
			if loaded := playerSnapshot(); loaded.Loaded && loaded.SongID == id {
				attachInstruments(id, loaded.Path)
			}
		}
		bumpLibrary()
		if added == 0 {
			return "", notes, errors.New("no song from that pack could be added")
		}
		logger.Infof("song pack opened, %d songs", added)
		return "Added " + plural(added, "song") + " to the library.", notes, nil
	})
	if err != nil {
		pack.Close()
	}
	return err
}
