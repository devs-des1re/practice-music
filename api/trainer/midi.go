package trainer

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"practice-music/api/refusal"
)

const (
	drumChannel   = 9
	maxTracks     = 256
	maxMidiEvents = 2_000_000
	quantum       = 960.0
)

type midiNote struct {
	tick    int64
	channel int
	key     int
	speed   int
}

type midiMeta struct {
	tick  int64
	kind  byte
	value []byte
}

var errBrokenMidi = refusal.New("this MIDI file is damaged or cut short")

type midiReader struct {
	data []byte
	at   int
}

func (r *midiReader) byte() (byte, error) {
	if r.at >= len(r.data) {
		return 0, errBrokenMidi
	}
	b := r.data[r.at]
	r.at++
	return b, nil
}

func (r *midiReader) take(n int) ([]byte, error) {
	if n < 0 || n > len(r.data)-r.at {
		return nil, errBrokenMidi
	}
	out := r.data[r.at : r.at+n]
	r.at += n
	return out, nil
}

func (r *midiReader) variable() (int64, error) {
	var out int64
	for range 4 {
		b, err := r.byte()
		if err != nil {
			return 0, err
		}
		out = out<<7 | int64(b&0x7f)
		if b&0x80 == 0 {
			return out, nil
		}
	}
	return 0, errBrokenMidi
}

func readTrack(data []byte, notes *[]midiNote, metas *[]midiMeta) (int64, error) {
	r := &midiReader{data: data}
	var tick int64
	var running byte
	for r.at < len(r.data) {
		delta, err := r.variable()
		if err != nil {
			return tick, err
		}
		tick += delta
		status, err := r.byte()
		if err != nil {
			return tick, err
		}
		if status < 0x80 {
			if running == 0 {
				return tick, errBrokenMidi
			}
			status = running
			r.at--
		}
		switch {
		case status == 0xff:
			kind, err := r.byte()
			if err != nil {
				return tick, err
			}
			length, err := r.variable()
			if err != nil {
				return tick, err
			}
			value, err := r.take(int(length))
			if err != nil {
				return tick, err
			}
			if kind == 0x2f {
				return tick, nil
			}
			if len(*metas) < maxMidiEvents {
				*metas = append(*metas, midiMeta{tick: tick, kind: kind, value: value})
			}
		case status == 0xf0 || status == 0xf7:
			length, err := r.variable()
			if err != nil {
				return tick, err
			}
			if _, err := r.take(int(length)); err != nil {
				return tick, err
			}
			running = 0
		case status >= 0xf0:
			return tick, errBrokenMidi
		default:
			running = status
			size := 2
			if status&0xf0 == 0xc0 || status&0xf0 == 0xd0 {
				size = 1
			}
			args, err := r.take(size)
			if err != nil {
				return tick, err
			}
			if status&0xf0 == 0x90 && args[1] > 0 {
				if len(*notes) >= maxMidiEvents {
					return tick, refusal.New("this MIDI file has too many notes")
				}
				*notes = append(*notes, midiNote{tick: tick, channel: int(status & 0x0f), key: int(args[0] & 0x7f), speed: int(args[1] & 0x7f)})
			}
		}
	}
	return tick, nil
}

func snap(beat float64) float64 { return math.Round(beat*quantum) / quantum }

func ParseMIDI(data []byte, name string) (Chart, error) {
	chart := Chart{Name: name, Source: SourceMIDI, Warnings: []string{}}
	if len(data) < 14 || !bytes.Equal(data[:4], []byte("MThd")) {
		return chart, refusal.New("this is not a MIDI file")
	}
	headerLength := int(binary.BigEndian.Uint32(data[4:8]))
	if headerLength < 6 || headerLength > len(data)-8 {
		return chart, errBrokenMidi
	}
	format := binary.BigEndian.Uint16(data[8:10])
	division := binary.BigEndian.Uint16(data[12:14])
	if format > 1 {
		return chart, refusal.New("this kind of MIDI file holds separate songs and cannot be read")
	}
	if division&0x8000 != 0 || division == 0 {
		return chart, refusal.New("this MIDI file keeps time in video frames, which is not supported")
	}
	notes, metas := []midiNote{}, []midiMeta{}
	var last int64
	at, tracks := 8+headerLength, 0
	for at+8 <= len(data) && tracks < maxTracks {
		kind := string(data[at : at+4])
		length := int(binary.BigEndian.Uint32(data[at+4 : at+8]))
		if length < 0 || length > len(data)-at-8 {
			return chart, errBrokenMidi
		}
		if kind == "MTrk" {
			end, err := readTrack(data[at+8:at+8+length], &notes, &metas)
			if err != nil {
				return chart, err
			}
			last = max(last, end)
			tracks++
		}
		at += 8 + length
	}
	drums := slices.DeleteFunc(slices.Clone(notes), func(n midiNote) bool { return n.channel != drumChannel })
	if len(drums) == 0 && len(notes) > 0 {
		drums = notes
		chart.Warn("The file has no drum channel, so every note was read as a General MIDI drum note.")
	}
	if len(drums) == 0 {
		return chart, refusal.New("this MIDI file has no notes")
	}
	slices.SortStableFunc(metas, func(a, b midiMeta) int { return cmp.Compare(a.tick, b.tick) })
	perBeat := float64(division)
	chart.Bpm = 120
	tempos := []float64{}
	type change struct {
		beat         float64
		count, limit int
	}
	signatures := []change{{0, 4, 4}}
	for _, meta := range metas {
		switch {
		case meta.kind == 0x51 && len(meta.value) == 3:
			micros := int(meta.value[0])<<16 | int(meta.value[1])<<8 | int(meta.value[2])
			if micros > 0 {
				bpm := math.Round(60_000_000/float64(micros)*100) / 100
				if len(tempos) == 0 || tempos[len(tempos)-1] != bpm {
					tempos = append(tempos, bpm)
				}
			}
		case meta.kind == 0x58 && len(meta.value) >= 2 && meta.value[0] > 0 && meta.value[1] <= 5:
			next := change{float64(meta.tick) / perBeat, int(meta.value[0]), 1 << meta.value[1]}
			if signatures[len(signatures)-1].beat >= next.beat {
				signatures[len(signatures)-1] = next
			} else {
				signatures = append(signatures, next)
			}
		}
	}
	if len(tempos) > 0 {
		chart.Bpm = tempos[0]
	}
	if len(tempos) > 1 {
		chart.Warn("The tempo changes in this file. Practice uses the first tempo all the way through.")
	}
	unknown := map[int]bool{}
	end := 0.0
	for _, note := range drums {
		lane, open := LaneForNote(note.key)
		if lane == "" {
			unknown[note.key] = true
			continue
		}
		beat := snap(float64(note.tick) / perBeat)
		end = max(end, beat)
		chart.Notes = append(chart.Notes, Note{Beat: beat, Lane: lane, Open: open, Velocity: note.speed})
	}
	if len(unknown) > 0 {
		keys := []int{}
		for key := range unknown {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		chart.Warn(fmt.Sprintf("Some notes are not drums the trainer knows and were left out: MIDI %v.", keys))
	}
	if len(chart.Notes) == 0 {
		return chart, refusal.New("this MIDI file has no drum notes the trainer knows")
	}
	next := 0
	for at := 0.0; at <= end+sameBeat; {
		for next+1 < len(signatures) && signatures[next+1].beat <= at+sameBeat {
			next++
		}
		current := signatures[next]
		beats := SignatureBeats(current.count, current.limit)
		chart.Bars = append(chart.Bars, Bar{Start: at, Beats: beats, Signature: fmt.Sprintf("%d/%d", current.count, current.limit)})
		at += beats
		if len(chart.Bars) > MaxBars {
			break
		}
	}
	return chart, chart.Normalize()
}
