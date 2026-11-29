package api

import (
	"errors"
	"os"
	"path/filepath"

	"practice-music/api/library"
	"practice-music/api/refusal"
	"practice-music/api/trash"
)

type BulkResult struct {
	Removed int      `json:"removed"`
	Failed  []string `json:"failed"`
}

func RemoveSongsFromPlaylist(playlistID int64, songIDs []int64) error {
	boot()
	if lib == nil {
		return errLibrary()
	}
	if err := lib.RemoveManyFromPlaylist(playlistID, songIDs); err != nil {
		return err
	}
	bumpLibrary()
	return nil
}

func MoveSongsToPlaylist(fromID, toID int64, songIDs []int64) error {
	boot()
	if lib == nil {
		return errLibrary()
	}
	err := lib.MoveToPlaylist(fromID, toID, songIDs)
	if errors.Is(err, library.ErrNotFound) {
		return refusal.New("that playlist no longer exists")
	}
	if err != nil {
		return err
	}
	bumpLibrary()
	return nil
}

func EditSongs(songIDs []int64, change library.BulkChange) error {
	boot()
	if lib == nil {
		return errLibrary()
	}
	if err := lib.EditSongs(songIDs, change); err != nil {
		return err
	}
	bumpLibrary()
	return nil
}

func DeleteSongs(songIDs []int64, deleteFiles bool) (BulkResult, error) {
	boot()
	result := BulkResult{Failed: []string{}}
	if lib == nil {
		return result, errLibrary()
	}
	defer bumpLibrary()
	for _, id := range songIDs {
		song, err := lib.Get(id)
		if errors.Is(err, library.ErrNotFound) {
			continue
		}
		if err != nil {
			return result, err
		}
		if deleteFiles {
			if err := trash.Move(song.Path); err != nil {
				result.Failed = append(result.Failed, filepath.Base(song.Path)+": "+err.Error())
				continue
			}
		}
		if err := lib.Delete(id); err != nil {
			return result, err
		}
		if song.Thumb != "" {
			_ = os.Remove(filepath.Join(thumbDir, song.Thumb))
		}
		cancelSeparationOf(id)
		forgetInstruments(song.Path)
		result.Removed++
	}
	return result, nil
}
