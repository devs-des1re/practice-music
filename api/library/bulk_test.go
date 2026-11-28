package library

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func bulkRig(t *testing.T) (*DB, []int64, int64, int64) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ids := []int64{}
	for _, title := range []string{"a", "b", "c", "d"} {
		id, err := db.Upsert(Song{Path: "/music/" + title + ".mp3", Title: title, Artist: "Old " + title})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	warm, err := db.CreatePlaylist("Warm up")
	if err != nil {
		t.Fatal(err)
	}
	gig, err := db.CreatePlaylist("Gig")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AddToPlaylist(warm.ID, ids); err != nil {
		t.Fatal(err)
	}
	return db, ids, warm.ID, gig.ID
}

func inList(t *testing.T, db *DB, playlist int64) []string {
	t.Helper()
	songs, err := db.List(Query{PlaylistID: playlist, Sort: "title"})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, s := range songs {
		out = append(out, s.Title)
	}
	return out
}

func TestMovingSongsTakesThemFromOnePlaylistToAnotherInOrder(t *testing.T) {
	db, ids, warm, gig := bulkRig(t)
	if err := db.AddToPlaylist(gig, ids[3:]); err != nil {
		t.Fatal(err)
	}
	if err := db.MoveToPlaylist(warm, gig, []int64{ids[0], ids[2], ids[3]}); err != nil {
		t.Fatal(err)
	}
	if got := inList(t, db, warm); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("source %v", got)
	}
	if got := inList(t, db, gig); !slices.Equal(got, []string{"d", "a", "c"}) {
		t.Fatalf("target %v", got)
	}
	if got := inList(t, db, 0); len(got) != 4 {
		t.Fatalf("library %v", got)
	}
}

func TestMovingToAMissingPlaylistChangesNothing(t *testing.T) {
	db, ids, warm, _ := bulkRig(t)
	if err := db.MoveToPlaylist(warm, 999, ids); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	if err := db.MoveToPlaylist(warm, warm, ids); err != nil {
		t.Fatal(err)
	}
	if got := inList(t, db, warm); len(got) != 4 {
		t.Fatalf("%v", got)
	}
}

func TestRemovingSeveralSongsClosesTheGaps(t *testing.T) {
	db, ids, warm, _ := bulkRig(t)
	if err := db.RemoveManyFromPlaylist(warm, []int64{ids[0], ids[2]}); err != nil {
		t.Fatal(err)
	}
	if got := inList(t, db, warm); !slices.Equal(got, []string{"b", "d"}) {
		t.Fatalf("%v", got)
	}
	if err := db.MoveInPlaylist(warm, ids[3], 0); err != nil {
		t.Fatal(err)
	}
	if got := inList(t, db, warm); !slices.Equal(got, []string{"d", "b"}) {
		t.Fatalf("%v", got)
	}
}

func TestEditingSeveralSongsOnlyChangesWhatWasFilledIn(t *testing.T) {
	db, ids, _, _ := bulkRig(t)
	if err := db.AddTag(ids[0], "slow"); err != nil {
		t.Fatal(err)
	}
	err := db.EditSongs(ids[:2], BulkChange{Album: " Grade 1 ", AddTags: []string{"exam"}, RemoveTags: []string{"slow"}})
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range ids[:3] {
		song, err := db.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if song.Artist != "Old "+song.Title {
			t.Fatalf("an empty artist box must keep the artist: %q", song.Artist)
		}
		edited := i < 2
		if (song.Album == "Grade 1") != edited || slices.Contains(song.Tags, "exam") != edited || slices.Contains(song.Tags, "slow") {
			t.Fatalf("%d: %+v", i, song)
		}
	}
	tags, err := db.Tags()
	if err != nil || len(tags) != 1 || tags[0].Name != "exam" {
		t.Fatalf("unused tags should go: %v %v", tags, err)
	}
}

func TestABadTagOrMissingSongEditsNothing(t *testing.T) {
	db, ids, _, _ := bulkRig(t)
	if err := db.EditSongs(ids, BulkChange{Artist: "New", AddTags: []string{"  "}}); err == nil {
		t.Fatal("an empty tag must be refused")
	}
	if err := db.EditSongs([]int64{ids[0], 999}, BulkChange{Artist: "New"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	song, err := db.Get(ids[0])
	if err != nil || song.Artist != "Old a" {
		t.Fatalf("%+v %v", song, err)
	}
}
