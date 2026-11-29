package trainer

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"practice-music/api/refusal"
)

const (
	maxXMLBytes     = 24 << 20
	maxRepeatTimes  = 16
	maxZipEntries   = 200
	percussionClef  = "percussion"
	repeatedMeasure = "start"
)

var errBrokenXML = refusal.New("this MusicXML file could not be read")

var ErrNoDrumPart = refusal.New("no drum part was found in this score")

type xmlInstrument struct {
	ID        string `xml:"id,attr"`
	Unpitched int    `xml:"midi-unpitched"`
	Channel   int    `xml:"midi-channel"`
}

type xmlScorePart struct {
	ID          string          `xml:"id,attr"`
	Name        string          `xml:"part-name"`
	Instruments []xmlInstrument `xml:"midi-instrument"`
}

type xmlPart struct {
	ID       string       `xml:"id,attr"`
	Measures []xmlMeasure `xml:"measure"`
}

type xmlMeasure struct {
	Implicit string `xml:"implicit,attr"`
	Inner    []byte `xml:",innerxml"`
}

type xmlScore struct {
	XMLName  xml.Name       `xml:"score-partwise"`
	Title    string         `xml:"work>work-title"`
	Movement string         `xml:"movement-title"`
	Software []string       `xml:"identification>encoding>software"`
	List     []xmlScorePart `xml:"part-list>score-part"`
	Parts    []xmlPart      `xml:"part"`
}

type xmlPresent struct{}

type xmlNote struct {
	Chord     *xmlPresent `xml:"chord"`
	Grace     *xmlPresent `xml:"grace"`
	Cue       *xmlPresent `xml:"cue"`
	Rest      *xmlPresent `xml:"rest"`
	Duration  float64     `xml:"duration"`
	Notehead  string      `xml:"notehead"`
	Unpitched *struct {
		Step   string `xml:"display-step"`
		Octave int    `xml:"display-octave"`
	} `xml:"unpitched"`
	Instrument *struct {
		ID string `xml:"id,attr"`
	} `xml:"instrument"`
	Ties []struct {
		Type string `xml:"type,attr"`
	} `xml:"tie"`
}

type xmlAttributes struct {
	Divisions float64 `xml:"divisions"`
	Time      []struct {
		Beats string `xml:"beats"`
		Type  int    `xml:"beat-type"`
	} `xml:"time"`
	Clefs []struct {
		Sign string `xml:"sign"`
	} `xml:"clef"`
	Repeats []struct {
		Type  string `xml:"type,attr"`
		Count int    `xml:",chardata"`
	} `xml:"measure-style>measure-repeat"`
}

type xmlSound struct {
	Tempo  float64 `xml:"tempo,attr"`
	Segno  string  `xml:"dalsegno,attr"`
	Capo   string  `xml:"dacapo,attr"`
	ToCoda string  `xml:"tocoda,attr"`
}

type xmlDirection struct {
	Metronome *struct {
		Unit      string     `xml:"beat-unit"`
		Dot       []struct{} `xml:"beat-unit-dot"`
		PerMinute string     `xml:"per-minute"`
	} `xml:"direction-type>metronome"`
	Sound *xmlSound `xml:"sound"`
}

type xmlBarline struct {
	Repeat *struct {
		Direction string `xml:"direction,attr"`
		Times     int    `xml:"times,attr"`
	} `xml:"repeat"`
	Ending *struct {
		Number string `xml:"number,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"ending"`
}

type measure struct {
	beats        float64
	signature    string
	notes        []Note
	forward      bool
	backward     bool
	times        int
	endingStarts []int
	endingStops  bool
}

type reading struct {
	chart       *Chart
	instruments map[string]int
	divisions   float64
	count, unit int
	repeatEvery int
	history     []measure
	unknown     map[string]bool
	soundTempo  []float64
	markTempo   float64
	jumps       bool
	percussion  bool
}

func positionLane(step string, octave int, notehead string) (string, bool) {
	at := strings.ToUpper(step) + strconv.Itoa(octave)
	cross := strings.Contains(notehead, "x") || notehead == "cross" || notehead == "diamond"
	if cross {
		switch at {
		case "D4", "F4":
			return LanePedal, false
		case "G5":
			return LaneHiHat, notehead == "circle-x"
		case "F5", "D5":
			return LaneRide, false
		case "A5", "B5", "C6":
			return LaneCrash, false
		case "C5":
			return LaneSnare, false
		}
		return "", false
	}
	switch at {
	case "E4", "F4":
		return LaneKick, false
	case "C5":
		return LaneSnare, false
	case "E5":
		return LaneTom1, false
	case "D5", "B4":
		return LaneTom2, false
	case "A4", "G4":
		return LaneFloor, false
	case "G5":
		return LaneHiHat, false
	case "F5":
		return LaneRide, false
	case "A5":
		return LaneCrash, false
	}
	return "", false
}

func (r *reading) laneOf(note xmlNote) (string, bool) {
	if note.Instrument != nil {
		if key, ok := r.instruments[note.Instrument.ID]; ok {
			if lane, open := LaneForNote(key); lane != "" {
				return lane, open
			}
		}
	}
	if note.Unpitched == nil {
		return "", false
	}
	return positionLane(note.Unpitched.Step, note.Unpitched.Octave, strings.TrimSpace(note.Notehead))
}

func unitBeats(name string, dots int) float64 {
	base := map[string]float64{"whole": 4, "half": 2, "quarter": 1, "eighth": 0.5, "16th": 0.25}[name]
	if base == 0 {
		return 0
	}
	extra := base
	for range min(dots, 3) {
		extra /= 2
		base += extra
	}
	return base
}

func endingNumbers(text string) []int {
	out := []int{}
	for _, piece := range strings.FieldsFunc(text, func(r rune) bool { return r < '0' || r > '9' }) {
		if number, err := strconv.Atoi(piece); err == nil {
			out = append(out, number)
		}
	}
	return out
}

func (r *reading) sound(s *xmlSound) {
	if s == nil {
		return
	}
	if s.Tempo > 0 {
		r.soundTempo = append(r.soundTempo, s.Tempo)
	}
	if s.Segno != "" || s.Capo != "" || s.ToCoda != "" {
		r.jumps = true
	}
}

func (r *reading) measure(source xmlMeasure) (measure, error) {
	out := measure{times: 2}
	decoder := xml.NewDecoder(bytes.NewReader(append(append([]byte("<m>"), source.Inner...), "</m>"...)))
	decoder.Strict = false
	position, furthest, onset := 0.0, 0.0, 0.0
	skipped := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, errBrokenXML
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local == "m" {
			continue
		}
		switch start.Name.Local {
		case "attributes":
			var found xmlAttributes
			if err := decoder.DecodeElement(&found, &start); err != nil {
				return out, errBrokenXML
			}
			if found.Divisions > 0 {
				r.divisions = found.Divisions
			}
			for _, signature := range found.Time {
				count := 0
				for _, piece := range strings.Split(signature.Beats, "+") {
					number, err := strconv.Atoi(strings.TrimSpace(piece))
					if err != nil {
						count = 0
						break
					}
					count += number
				}
				if count > 0 && count <= 64 && signature.Type > 0 && signature.Type <= 64 {
					r.count, r.unit = count, signature.Type
				}
			}
			for _, clef := range found.Clefs {
				r.percussion = r.percussion || clef.Sign == percussionClef
			}
			for _, repeat := range found.Repeats {
				if repeat.Type == repeatedMeasure {
					r.repeatEvery = min(8, max(1, repeat.Count))
				} else {
					r.repeatEvery = 0
				}
			}
		case "direction":
			var found xmlDirection
			if err := decoder.DecodeElement(&found, &start); err != nil {
				return out, errBrokenXML
			}
			r.sound(found.Sound)
			if m := found.Metronome; m != nil && r.markTempo == 0 {
				perMinute, err := strconv.ParseFloat(strings.TrimSpace(m.PerMinute), 64)
				if beats := unitBeats(m.Unit, len(m.Dot)); err == nil && beats > 0 {
					r.markTempo = perMinute * beats
				}
			}
		case "sound":
			var found xmlSound
			if err := decoder.DecodeElement(&found, &start); err != nil {
				return out, errBrokenXML
			}
			r.sound(&found)
		case "backup", "forward":
			var found struct {
				Duration float64 `xml:"duration"`
			}
			if err := decoder.DecodeElement(&found, &start); err != nil {
				return out, errBrokenXML
			}
			if start.Name.Local == "backup" {
				position = max(0, position-found.Duration/r.divisions)
			} else {
				position += found.Duration / r.divisions
				furthest = max(furthest, position)
			}
		case "note":
			var found xmlNote
			if err := decoder.DecodeElement(&found, &start); err != nil {
				return out, errBrokenXML
			}
			if found.Grace != nil || found.Cue != nil {
				skipped = skipped || found.Grace != nil
				continue
			}
			length := found.Duration / r.divisions
			if found.Chord == nil {
				onset = position
				position += length
				furthest = max(furthest, position)
			}
			tiedOn := slices.ContainsFunc(found.Ties, func(t struct {
				Type string `xml:"type,attr"`
			}) bool {
				return t.Type == "stop"
			})
			if found.Rest != nil || tiedOn {
				continue
			}
			lane, open := r.laneOf(found)
			if lane == "" {
				if found.Unpitched != nil {
					r.unknown[fmt.Sprintf("%s%d", found.Unpitched.Step, found.Unpitched.Octave)] = true
				}
				continue
			}
			out.notes = append(out.notes, Note{Beat: snap(onset), Lane: lane, Open: open, Velocity: 90})
		case "barline":
			var found xmlBarline
			if err := decoder.DecodeElement(&found, &start); err != nil {
				return out, errBrokenXML
			}
			if found.Repeat != nil {
				if found.Repeat.Direction == "forward" {
					out.forward = true
				} else {
					out.backward = true
					if found.Repeat.Times > 1 {
						out.times = min(maxRepeatTimes, found.Repeat.Times)
					}
				}
			}
			if found.Ending != nil {
				if found.Ending.Type == "start" {
					out.endingStarts = endingNumbers(found.Ending.Number)
				} else {
					out.endingStops = true
				}
			}
		default:
			if err := decoder.Skip(); err != nil {
				return out, errBrokenXML
			}
		}
	}
	if skipped {
		r.chart.Warn("Grace notes, such as flams and drags, are not judged.")
	}
	full := SignatureBeats(r.count, r.unit)
	out.beats = max(full, snap(furthest))
	if source.Implicit == "yes" && furthest > 0 && furthest < full {
		out.beats = snap(furthest)
	}
	out.signature = fmt.Sprintf("%d/%d", r.count, r.unit)
	if r.repeatEvery > 0 && len(out.notes) == 0 && len(r.history) >= r.repeatEvery {
		out.notes = slices.Clone(r.history[len(r.history)-r.repeatEvery].notes)
	}
	r.history = append(r.history, out)
	return out, nil
}

func playOrder(measures []measure) []int {
	order := []int{}
	from, round := 0, 1
	taken := map[int]int{}
	skipping := false
	for i := 0; i < len(measures) && len(order) <= MaxBars; i++ {
		m := measures[i]
		if m.forward && from != i {
			from, round = i, 1
		}
		if len(m.endingStarts) > 0 {
			skipping = !slices.Contains(m.endingStarts, round)
		}
		if skipping {
			if m.endingStops {
				skipping = false
			}
			continue
		}
		order = append(order, i)
		if m.backward {
			if taken[i] < m.times-1 {
				taken[i]++
				round++
				i = from - 1
				continue
			}
			delete(taken, i)
			if !m.endingStops {
				from, round = i+1, 1
			}
		}
	}
	return order
}

func writesPlainNotes(software string) bool {
	return strings.HasPrefix(strings.TrimSpace(software), "Audiveris")
}

func utf8Text(data []byte) []byte {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		order = binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		order = binary.BigEndian
	default:
		return data
	}
	units := make([]uint16, 0, len(data)/2)
	for i := 2; i+1 < len(data); i += 2 {
		units = append(units, order.Uint16(data[i:]))
	}
	return []byte(string(utf16.Decode(units)))
}

func charset(_ string, input io.Reader) (io.Reader, error) { return input, nil }

func unpack(data []byte) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) > maxZipEntries {
		return nil, errBrokenXML
	}
	read := func(name string) ([]byte, error) {
		file, err := archive.Open(name)
		if err != nil {
			return nil, errBrokenXML
		}
		defer file.Close()
		out, err := io.ReadAll(io.LimitReader(file, maxXMLBytes+1))
		if err != nil || len(out) > maxXMLBytes {
			return nil, errBrokenXML
		}
		return out, nil
	}
	container, err := read("META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	var found struct {
		Roots []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(container, &found); err != nil || len(found.Roots) == 0 {
		return nil, errBrokenXML
	}
	return read(found.Roots[0].Path)
}

func drumPart(score xmlScore) (xmlPart, xmlScorePart, bool) {
	info := map[string]xmlScorePart{}
	for _, part := range score.List {
		info[part.ID] = part
	}
	for _, part := range score.Parts {
		if slices.ContainsFunc(info[part.ID].Instruments, func(i xmlInstrument) bool { return i.Channel == drumChannel+1 }) {
			return part, info[part.ID], true
		}
	}
	for _, part := range score.Parts {
		for _, m := range part.Measures {
			if bytes.Contains(m.Inner, []byte("<unpitched")) || bytes.Contains(m.Inner, []byte(percussionClef)) {
				return part, info[part.ID], true
			}
		}
	}
	return xmlPart{}, xmlScorePart{}, false
}

func ParseMusicXML(data []byte, name string) (Chart, error) {
	chart := Chart{Name: name, Source: SourceMusicXML, Warnings: []string{}}
	if bytes.HasPrefix(data, []byte("PK")) {
		inner, err := unpack(data)
		if err != nil {
			return chart, err
		}
		data = inner
	}
	if len(data) > maxXMLBytes {
		return chart, refusal.New("this MusicXML file is too large")
	}
	decoder := xml.NewDecoder(bytes.NewReader(utf8Text(data)))
	decoder.CharsetReader = charset
	var score xmlScore
	if err := decoder.Decode(&score); err != nil {
		if strings.Contains(err.Error(), "score-timewise") {
			return chart, refusal.New("this MusicXML file is arranged by time, export it again as a normal score")
		}
		return chart, errBrokenXML
	}
	for _, title := range []string{score.Title, score.Movement} {
		if title = strings.TrimSpace(title); title != "" && !strings.EqualFold(title, "Untitled score") {
			chart.Name = title
			break
		}
	}
	part, info, ok := drumPart(score)
	if !ok {
		return chart, ErrNoDrumPart
	}
	r := &reading{chart: &chart, instruments: map[string]int{}, divisions: 1, count: 4, unit: 4, unknown: map[string]bool{}}
	shift := 1
	if slices.ContainsFunc(score.Software, writesPlainNotes) {
		shift = 0
	}
	for _, instrument := range info.Instruments {
		if instrument.Unpitched > 0 {
			r.instruments[instrument.ID] = instrument.Unpitched - shift
		}
	}
	measures := []measure{}
	for _, source := range part.Measures {
		if len(measures) >= MaxBars {
			break
		}
		found, err := r.measure(source)
		if err != nil {
			return chart, err
		}
		measures = append(measures, found)
	}
	at := 0.0
	for _, index := range playOrder(measures) {
		m := measures[index]
		chart.Bars = append(chart.Bars, Bar{Start: at, Beats: m.beats, Signature: m.signature})
		for _, note := range m.notes {
			if note.Beat < m.beats-sameBeat {
				note.Beat += at
				chart.Notes = append(chart.Notes, note)
			}
		}
		at += m.beats
		if len(chart.Notes) > MaxNotes {
			break
		}
	}
	tempos := slices.Compact(slices.Clone(r.soundTempo))
	switch {
	case len(tempos) > 0:
		chart.Bpm = tempos[0]
	case r.markTempo > 0:
		chart.Bpm = math.Round(r.markTempo*100) / 100
	default:
		chart.Bpm = 100
		chart.Warn("The score gives no tempo, so 100 BPM was chosen.")
	}
	if len(tempos) > 1 {
		chart.Warn("The tempo changes in this score. Practice uses the first tempo all the way through.")
	}
	if r.jumps {
		chart.Warn("Jumps such as D.C., D.S. and coda are not followed. Check the bar order.")
	}
	if len(r.unknown) > 0 {
		places := []string{}
		for place := range r.unknown {
			places = append(places, place)
		}
		slices.Sort(places)
		chart.Warn("Some notes could not be matched to a drum and were left out, at " + strings.Join(places, ", ") + ".")
	}
	if len(chart.Notes) == 0 {
		return chart, refusal.New("the drum part has no notes the trainer knows")
	}
	return chart, chart.Normalize()
}
