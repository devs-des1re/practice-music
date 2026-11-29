package trainer

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func chart(notes ...Note) Chart {
	c := Chart{Name: "t", Source: SourceGrid, Bpm: 100, Bars: EvenBars(2, 4, 4), Notes: notes}
	if err := c.Normalize(); err != nil {
		panic(err)
	}
	return c
}

func results(list []Judgement) string {
	out := []string{}
	for _, j := range list {
		out = append(out, fmt.Sprintf("%s %s %g %.0f", j.Lane, j.Result, j.ChartBeat, j.OffsetMs))
	}
	return strings.Join(out, ", ")
}

func TestHitsAreJudgedAgainstTheNearestNoteOfTheSameDrum(t *testing.T) {
	c := chart(Note{Beat: 0, Lane: LaneKick}, Note{Beat: 1, Lane: LaneSnare}, Note{Beat: 1.25, Lane: LaneSnare})
	s := NewChartScorer(c, 0, 8, false, nil, WindowsFor(LevelNormal))
	got := []Judgement{}
	hit := func(lane string, beat float64) {
		if j, ok := s.Hit(lane, beat, 600); ok {
			got = append(got, j)
		}
	}
	hit(LaneKick, -0.02)
	hit(LaneSnare, 1.26)
	hit(LaneSnare, 1.1)
	hit(LaneSnare, 1.0)
	hit(LaneTom1, 2)
	hit(LaneKick, -3)
	want := "kick ontime 0 -12, snare ontime 1.25 6, snare late 1 60, snare extra 1 0, tom1 extra 2 0"
	if results(got) != want {
		t.Fatalf("got %s\nwant %s", results(got), want)
	}
}

func TestNotesThatPassWithoutAHitAreMissedOnceAndCannotBeHitLater(t *testing.T) {
	c := chart(Note{Beat: 0, Lane: LaneKick}, Note{Beat: 4, Lane: LaneKick})
	s := NewChartScorer(c, 0, 8, false, nil, WindowsFor(LevelNormal))
	if missed := s.Advance(0.1, 600); len(missed) != 0 {
		t.Fatalf("too soon: %s", results(missed))
	}
	if missed := results(s.Advance(1, 600)); missed != "kick missed 0 0" {
		t.Fatal(missed)
	}
	if j, _ := s.Hit(LaneKick, 0.1, 600); j.Result != Extra {
		t.Fatalf("a late hit on a missed note was %s", j.Result)
	}
	if s.Done(8, 600) || !s.Done(8.3, 600) {
		t.Fatal("done at the wrong time")
	}
	if missed := results(s.Advance(20, 600)); missed != "kick missed 4 0" {
		t.Fatal(missed)
	}
}

func TestALoopedRegionKeepsScoringPassAfterPassIncludingEarlyHitsAcrossTheJoin(t *testing.T) {
	c := chart(Note{Beat: 4, Lane: LaneKick}, Note{Beat: 6, Lane: LaneSnare})
	s := NewChartScorer(c, 4, 8, true, nil, WindowsFor(LevelNormal))
	first, _ := s.Hit(LaneKick, 0.01, 500)
	second, _ := s.Hit(LaneSnare, 2.0, 500)
	early, _ := s.Hit(LaneKick, 3.96, 500)
	if first.Result != OnTime || second.Result != OnTime || early.Result != OnTime || early.Pass != 1 || early.ChartBeat != 4 {
		t.Fatalf("%+v %+v %+v", first, second, early)
	}
	if missed := s.Advance(5, 500); len(missed) != 0 {
		t.Fatalf("hit notes were counted as missed: %s", results(missed))
	}
	if s.CompletedPasses() != 1 {
		t.Fatalf("passes %d", s.CompletedPasses())
	}
	if missed := results(s.Advance(8.5, 500)); missed != "snare missed 6 0, kick missed 4 0" {
		t.Fatal(missed)
	}
	if s.Done(100, 500) {
		t.Fatal("a loop never ends")
	}
}

func TestSkippedDrumsAreNotJudgedAndAJumpDoesNotCountMisses(t *testing.T) {
	c := chart(Note{Beat: 0, Lane: LanePedal}, Note{Beat: 1, Lane: LaneKick}, Note{Beat: 6, Lane: LaneKick})
	s := NewChartScorer(c, 0, 8, false, []string{LanePedal}, WindowsFor(LevelNormal))
	if s.Count() != 2 {
		t.Fatal(s.Count())
	}
	s.Jump(5)
	if missed := s.Advance(5.5, 600); len(missed) != 0 {
		t.Fatal(results(missed))
	}
	s.Jump(0.5)
	if missed := results(s.Advance(2, 600)); missed != "kick missed 1 0" {
		t.Fatal(missed)
	}
}

func TestTimingPracticeMeasuresAgainstTheNearestSubdivision(t *testing.T) {
	s := NewTimingScorer(2, WindowsFor(LevelNormal))
	tally := NewTally(WindowsFor(LevelNormal))
	for _, beat := range []float64{10.01, 10.46, 11.07, 11.75} {
		j, ok := s.Hit(LaneSnare, beat, 500)
		if !ok {
			t.Fatal("ignored")
		}
		tally.Add(j)
	}
	stats := tally.Stats()
	total := stats.Total
	if total.OnTime != 2 || total.Early != 0 || total.Late != 1 || total.Extra != 1 || total.Accuracy != 50 {
		t.Fatalf("%+v", total)
	}
	if math.Abs(total.MeanMs-6.7) > 0.05 || len(stats.Lanes) != 1 || stats.Lanes[0].Lane != LaneSnare {
		t.Fatalf("%+v", stats)
	}
	if sum := stats.Histogram[HistogramBins/2]; sum != 1 {
		t.Fatalf("histogram %v", stats.Histogram)
	}
	if len(s.Advance(100, 500)) != 0 {
		t.Fatal("timing practice has no misses")
	}
}

func TestCalibrationTakesTheMiddleOfSteadyHitsAndRejectsUnevenOnes(t *testing.T) {
	steady := []float64{41, 44, 39, 42, 45, 40, 43, 41, 42, 44, 38, 190}
	got, err := Calibrate(steady)
	if err != nil || got.OffsetMs != 42 || got.Used != 11 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := Calibrate(steady[:8]); err == nil {
		t.Fatal("too few hits were accepted")
	}
	uneven := []float64{-150, 90, -60, 120, 0, 60, -120, 150, -90, 30, -30, 100}
	if _, err := Calibrate(uneven); err == nil {
		t.Fatal("uneven hits were accepted")
	}
	if _, _, ok := CalibrationOffset(3.0, 500); ok {
		t.Fatal("the count-in was used")
	}
	if beat, ms, ok := CalibrationOffset(5.1, 500); !ok || beat != 5 || math.Abs(ms-50) > 1e-6 {
		t.Fatal(beat, ms, ok)
	}
}

func TestNormalizeSortsRemovesDoublesAndDropsNotesOutsideTheBars(t *testing.T) {
	c := chart(
		Note{Beat: 2, Lane: LaneSnare}, Note{Beat: 0, Lane: LaneKick, Open: true}, Note{Beat: 2, Lane: LaneSnare},
		Note{Beat: 8, Lane: LaneKick}, Note{Beat: 1, Lane: "cowbell"},
	)
	if len(c.Notes) != 2 || c.Notes[0].Lane != LaneKick || c.Notes[0].Open || c.Length() != 8 {
		t.Fatalf("%+v", c)
	}
	start, end, from, to := c.Region(2, 99)
	if start != 4 || end != 8 || from != 2 || to != 2 {
		t.Fatal(start, end, from, to)
	}
}

func variable(v int) []byte {
	out := []byte{byte(v & 0x7f)}
	for v >>= 7; v > 0; v >>= 7 {
		out = append([]byte{byte(v&0x7f) | 0x80}, out...)
	}
	return out
}

func midiFile(tracks ...[]byte) []byte {
	out := []byte("MThd\x00\x00\x00\x06\x00\x01")
	out = binary.BigEndian.AppendUint16(out, uint16(len(tracks)))
	out = binary.BigEndian.AppendUint16(out, 480)
	for _, track := range tracks {
		track = append(track, 0, 0xff, 0x2f, 0)
		out = append(out, "MTrk"...)
		out = binary.BigEndian.AppendUint32(out, uint32(len(track)))
		out = append(out, track...)
	}
	return out
}

func event(delta int, data ...byte) []byte { return append(variable(delta), data...) }

func TestMidiDrumsBecomeAChartWithBarsAndTempo(t *testing.T) {
	meta := slices.Concat(event(0, 0xff, 0x51, 3, 0x09, 0x27, 0xc0), event(0, 0xff, 0x58, 4, 3, 2, 24, 8))
	drums := slices.Concat(
		event(0, 0x99, 36, 100), event(10, 0x89, 36, 0),
		event(470, 0x99, 38, 90), event(0, 42, 70),
		event(960, 46, 80), event(0, 46, 0),
		event(0, 0x90, 60, 80),
		event(0, 0x99, 31, 80),
	)
	got, err := ParseMIDI(midiFile(meta, drums), "beat")
	if err != nil {
		t.Fatal(err)
	}
	if got.Bpm != 100 || len(got.Bars) != 2 || got.Bars[0].Signature != "3/4" || got.Bars[1].Start != 3 {
		t.Fatalf("%+v", got.Bars)
	}
	list := []string{}
	for _, n := range got.Notes {
		list = append(list, fmt.Sprintf("%g:%s:%v", n.Beat, n.Lane, n.Open))
	}
	if strings.Join(list, " ") != "0:kick:false 1:hihat:false 1:snare:false 3:hihat:true" {
		t.Fatal(list)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "31") {
		t.Fatal(got.Warnings)
	}
}

func TestDamagedMidiFilesAreRefused(t *testing.T) {
	good := midiFile(event(0, 0x99, 36, 100))
	for cut := range len(good) {
		if _, err := ParseMIDI(good[:cut], "cut"); err == nil {
			t.Fatalf("a file cut at %d bytes was accepted", cut)
		}
	}
	if _, err := ParseMIDI([]byte("RIFF-not-midi-at-all"), "x"); err == nil {
		t.Fatal("accepted")
	}
}

const head = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE score-partwise PUBLIC "-//Recordare//DTD MusicXML 4.0 Partwise//EN" "http://www.musicxml.org/dtds/partwise.dtd">
<score-partwise version="4.0"><work><work-title>Groove</work-title></work>
<part-list><score-part id="P1"><part-name>Piano</part-name></score-part><score-part id="P2"><part-name>Drumset</part-name>
<midi-instrument id="P2-I36"><midi-channel>10</midi-channel><midi-unpitched>37</midi-unpitched></midi-instrument>
<midi-instrument id="P2-I47"><midi-channel>10</midi-channel><midi-unpitched>47</midi-unpitched></midi-instrument>
</score-part></part-list><part id="P1"><measure number="1"/></part><part id="P2">`

func kick() string {
	return `<note><unpitched><display-step>F</display-step><display-octave>4</display-octave></unpitched><duration>2</duration><instrument id="P2-I36"/></note>`
}

func shown(step string, octave int, head string) string {
	return fmt.Sprintf(`<note><unpitched><display-step>%s</display-step><display-octave>%d</display-octave></unpitched><duration>2</duration><notehead>%s</notehead></note>`, step, octave, head)
}

func TestMusicXMLDrumPartsKeepVoicesChordsTiesAndTempo(t *testing.T) {
	score := head + `<measure number="1"><attributes><divisions>2</divisions><time><beats>4</beats><beat-type>4</beat-type></time><clef><sign>percussion</sign></clef></attributes>
<direction><direction-type><words>Rock</words></direction-type><sound tempo="96"/></direction>` +
		kick() + `<note><rest/><duration>2</duration></note>` + shown("C", 5, "normal") +
		`<note><chord/><unpitched><display-step>E</display-step><display-octave>5</display-octave></unpitched><duration>2</duration><instrument id="P2-I47"/></note>
<backup><duration>6</duration></backup>` + shown("G", 5, "x") + shown("G", 5, "x") +
		`<note><grace/><unpitched><display-step>C</display-step><display-octave>5</display-octave></unpitched></note>
<note><unpitched><display-step>C</display-step><display-octave>5</display-octave></unpitched><duration>2</duration><tie type="stop"/></note>
</measure></part></score-partwise>`
	got, err := ParseMusicXML([]byte(score), "file")
	if err != nil {
		t.Fatal(err)
	}
	list := []string{}
	for _, n := range got.Notes {
		list = append(list, fmt.Sprintf("%g:%s:%v", n.Beat, n.Lane, n.Open))
	}
	want := "0:hihat:false 0:kick:false 1:hihat:false 2:hihat:true 2:snare:false"
	if got.Name != "Groove" || got.Bpm != 96 || len(got.Bars) != 1 || strings.Join(list, " ") != want {
		t.Fatalf("%s %g %v %v", got.Name, got.Bpm, list, got.Warnings)
	}
	var packed bytes.Buffer
	archive := zip.NewWriter(&packed)
	for name, content := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="score.xml"/></rootfiles></container>`,
		"score.xml":              score,
	} {
		file, _ := archive.Create(name)
		_, _ = file.Write([]byte(content))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := ParseMusicXML(packed.Bytes(), "file")
	if err != nil || len(again.Notes) != len(got.Notes) {
		t.Fatal(err, len(again.Notes))
	}
}

func TestRepeatsAndEndingsPlayInTheOrderADrummerReadsThem(t *testing.T) {
	m := func(extra ...string) measure {
		out := measure{times: 2}
		for _, e := range extra {
			switch e {
			case "forward":
				out.forward = true
			case "backward":
				out.backward = true
			case "stop":
				out.endingStops = true
			case "first":
				out.endingStarts = []int{1}
			case "second":
				out.endingStarts = []int{2}
			case "three":
				out.times = 3
			}
		}
		return out
	}
	plain := playOrder([]measure{m(), m("forward"), m("backward"), m()})
	if fmt.Sprint(plain) != "[0 1 2 1 2 3]" {
		t.Fatal(plain)
	}
	endings := playOrder([]measure{m("forward"), m(), m("first", "backward", "stop"), m("second", "stop"), m()})
	if fmt.Sprint(endings) != "[0 1 2 0 1 3 4]" {
		t.Fatal(endings)
	}
	thrice := playOrder([]measure{m(), m("backward", "three"), m("forward", "backward")})
	if fmt.Sprint(thrice) != "[0 1 0 1 0 1 2 2]" {
		t.Fatal(thrice)
	}
}

func TestMeasureRepeatSignsCopyTheBarBefore(t *testing.T) {
	score := head + `<measure number="1"><attributes><divisions>2</divisions></attributes>` + kick() + `</measure>
<measure number="2"><attributes><measure-style><measure-repeat type="start">1</measure-repeat></measure-style></attributes><note><rest/><duration>8</duration></note></measure>
<measure number="3"><note><rest/><duration>8</duration></note></measure>
<measure number="4"><attributes><measure-style><measure-repeat type="stop"/></measure-style></attributes><note><rest/><duration>8</duration></note></measure>
</part></score-partwise>`
	got, err := ParseMusicXML([]byte(score), "r")
	if err != nil {
		t.Fatal(err)
	}
	beats := []float64{}
	for _, n := range got.Notes {
		beats = append(beats, n.Beat)
	}
	if fmt.Sprint(beats) != "[0 4 8]" || len(got.Bars) != 4 || !slices.Contains(got.Warnings, "The score gives no tempo, so 100 BPM was chosen.") {
		t.Fatal(beats, got.Warnings)
	}
}

func TestScoresWithoutADrumPartAreRefused(t *testing.T) {
	score := `<score-partwise><part-list><score-part id="P1"><part-name>Flute</part-name></score-part></part-list><part id="P1"><measure><note><pitch><step>C</step><octave>5</octave></pitch><duration>1</duration></note></measure></part></score-partwise>`
	if _, err := ParseMusicXML([]byte(score), "x"); err == nil || !strings.Contains(err.Error(), "no drum part") {
		t.Fatal(err)
	}
	if _, err := ParseMusicXML([]byte("<score-timewise/>"), "x"); err == nil || !strings.Contains(err.Error(), "arranged by time") {
		t.Fatal(err)
	}
}

func TestScoresFromAudiverisNumberDrumsWithoutTheUsualStep(t *testing.T) {
	score := func(maker string) string {
		return `<score-partwise><identification><encoding><software>` + maker + `</software></encoding></identification>
<part-list><score-part id="P1"><midi-instrument id="P1-I42"><midi-channel>10</midi-channel><midi-unpitched>42</midi-unpitched></midi-instrument></score-part></part-list>
<part id="P1"><measure><attributes><divisions>1</divisions></attributes><note><unpitched><display-step>G</display-step><display-octave>5</display-octave></unpitched><duration>4</duration><instrument id="P1-I42"/><notehead>x</notehead></note></measure></part></score-partwise>`
	}
	for maker, lane := range map[string]string{"Audiveris 5.11.0": LaneHiHat, "MuseScore 4.4": LaneFloor} {
		got, err := ParseMusicXML([]byte(score(maker)), "x")
		if err != nil || len(got.Notes) != 1 || got.Notes[0].Lane != lane {
			t.Fatalf("%s: %+v %v", maker, got.Notes, err)
		}
	}
}
