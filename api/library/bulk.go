package library

import (
	"database/sql"
	"strings"
)

type BulkChange struct {
	Artist     string   `json:"artist"`
	Album      string   `json:"album"`
	AddTags    []string `json:"addTags"`
	RemoveTags []string `json:"removeTags"`
}

func (d *DB) inTransaction(work func(*sql.Tx) error) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	if err := work(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func cleanTags(names []string) ([]string, error) {
	out := []string{}
	for _, name := range names {
		clean, err := normaliseTag(name)
		if err != nil {
			return nil, err
		}
		out = append(out, clean)
	}
	return out, nil
}

func (d *DB) EditSongs(ids []int64, change BulkChange) error {
	add, err := cleanTags(change.AddTags)
	if err != nil {
		return err
	}
	remove, err := cleanTags(change.RemoveTags)
	if err != nil {
		return err
	}
	artist, album := strings.TrimSpace(change.Artist), strings.TrimSpace(change.Album)
	return d.inTransaction(func(tx *sql.Tx) error {
		for _, id := range ids {
			if err := affected(tx.Exec(`UPDATE songs SET artist = CASE WHEN ? = '' THEN artist ELSE ? END, album = CASE WHEN ? = '' THEN album ELSE ? END WHERE id = ?`, artist, artist, album, album, id)); err != nil {
				return err
			}
			for _, name := range add {
				if _, err := tx.Exec(`INSERT OR IGNORE INTO tags (name) VALUES (?)`, name); err != nil {
					return err
				}
				if _, err := tx.Exec(`INSERT OR IGNORE INTO song_tags (song_id, tag_id) SELECT ?, id FROM tags WHERE name = ?`, id, name); err != nil {
					return err
				}
			}
			for _, name := range remove {
				if _, err := tx.Exec(`DELETE FROM song_tags WHERE song_id = ? AND tag_id = (SELECT id FROM tags WHERE name = ?)`, id, name); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec(`DELETE FROM tags WHERE id NOT IN (SELECT DISTINCT tag_id FROM song_tags)`)
		return err
	})
}

func (d *DB) RemoveManyFromPlaylist(playlistID int64, ids []int64) error {
	err := d.inTransaction(func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec(`DELETE FROM playlist_items WHERE playlist_id = ? AND song_id = ?`, playlistID, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return d.compact(playlistID)
}

func (d *DB) MoveToPlaylist(from, to int64, ids []int64) error {
	if from == to {
		return nil
	}
	err := d.inTransaction(func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM playlists WHERE id = ?`, to).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		for _, id := range ids {
			var next int
			if err := tx.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1 FROM playlist_items WHERE playlist_id = ?`, to).Scan(&next); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO playlist_items (playlist_id, song_id, position) SELECT ?, song_id, ? FROM playlist_items WHERE playlist_id = ? AND song_id = ?`, to, next, from, id); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM playlist_items WHERE playlist_id = ? AND song_id = ?`, from, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return d.compact(from)
}
