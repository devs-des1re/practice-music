package api

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"practice-music/api/trainer"
)

func writeScore(t *testing.T, path, part string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for name, content := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="s.xml"/></rootfiles></container>`,
		"s.xml":                  `<score-partwise><part-list><score-part id="P1"/></part-list><part id="P1">` + part + `</part></score-partwise>`,
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTheReaderIsAskedForDrumNotationAndTheFileComesLast(t *testing.T) {
	args := sheetArguments("out", "page.png")
	if !slices.Contains(args, sheetSwitch+"drumNotation=true") || args[len(args)-2] != "--" || args[len(args)-1] != "page.png" {
		t.Fatal(args)
	}
}

func TestOnlyPicturesAndPDFsAreRead(t *testing.T) {
	folder := t.TempDir()
	picture := filepath.Join(folder, "Page One.JPG")
	if err := os.WriteFile(picture, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ending, err := sheetEnding(picture); err != nil || ending != ".jpg" {
		t.Fatal(ending, err)
	}
	for _, bad := range []string{filepath.Join(folder, "a.exe"), filepath.Join(folder, "gone.png"), folder} {
		if _, err := sheetEnding(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestWhatTheReaderMadeBecomesAChartMarkedForChecking(t *testing.T) {
	folder := t.TempDir()
	if _, err := scoreFromReader(folder, "page"); err == nil || !strings.Contains(err.Error(), "could not make a score") {
		t.Fatal(err)
	}
	writeScore(t, filepath.Join(folder, "page.mxl"), `<measure><note><pitch><step>C</step><octave>5</octave></pitch><duration>1</duration></note></measure>`)
	if _, err := scoreFromReader(folder, "page"); err == nil || !strings.Contains(err.Error(), "drum clef") {
		t.Fatal(err)
	}
	writeScore(t, filepath.Join(folder, "page.mxl"), `<measure><attributes><divisions>1</divisions><clef><sign>percussion</sign></clef></attributes><note><unpitched><display-step>C</display-step><display-octave>5</display-octave></unpitched><duration>4</duration></note></measure>`)
	chart, err := scoreFromReader(folder, "My sheet")
	if err != nil || chart.Source != trainer.SourceSheet || chart.Name != "My sheet" || len(chart.Notes) != 1 || chart.Warnings[0] != sheetNotice {
		t.Fatalf("%+v %v", chart, err)
	}
}
