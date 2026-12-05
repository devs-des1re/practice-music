package cloud

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"practice-music/api/separation"
	"practice-music/api/stems"
)

func TestPricesAddUpAndRollOverEachMonth(t *testing.T) {
	if got := PerSecond("T4"); math.Abs(got-0.00025552) > 1e-9 {
		t.Fatalf("%v", got)
	}
	if CleanGPU("H100") != "T4" || CleanGPU("L40S") != "L40S" || len(GPUs()) != len(gpuPerSecond) {
		t.Fatal("only the offered GPUs can be chosen, and each has a price")
	}
	for _, gpu := range GPUs() {
		if PerSecond(gpu) <= PerSecond("T4")-1e-12 {
			t.Fatalf("%s is priced below the T4", gpu)
		}
	}
	december := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	u := Usage{}.Billed(december, "T4", 100).Separated(december)
	if u.Month != "2026-12" || u.Songs != 1 || math.Abs(u.Dollars-0.025552) > 1e-9 {
		t.Fatalf("%+v", u)
	}
	if next := u.In(december.AddDate(0, 1, 0)); next.Dollars != 0 || next.Month != "2027-01" {
		t.Fatalf("%+v", next)
	}
	if OverLimit(0, 99) || !OverLimit(1, 1) || OverLimit(2, 1.5) {
		t.Fatal("a limit of zero means none")
	}
}

func TestGapsAreFoundAndLongStretchesAreSplit(t *testing.T) {
	have := separation.Ranges{}.Add(10, 20).Add(30, 40)
	got := fmt.Sprint(missing(have, 50))
	if got != "[[0 10] [20 30] [40 50]]" {
		t.Fatal(got)
	}
	if len(missing(separation.Ranges{}.Add(0, 50), 50)) != 0 {
		t.Fatal("nothing is missing")
	}
	spans := splitSpan(0, maxSpanFrames*2+5)
	if len(spans) != 3 || spans[2] != [2]int64{maxSpanFrames * 2, maxSpanFrames*2 + 5} {
		t.Fatal(spans)
	}
}

func pcmFor(part string, frames int64) []byte {
	out := make([]byte, 0, frames*frameBytes)
	seed := int64(len(part)) * 37
	for i := range frames {
		out = binary.LittleEndian.AppendUint16(out, uint16(int16((i*7+seed)%20000-10000)))
		out = binary.LittleEndian.AppendUint16(out, uint16(int16((i*3-seed)%15000)))
	}
	return out
}

func encodeFLAC(pcm []byte) ([]byte, error) {
	frames := len(pcm) / frameBytes
	var buf bytes.Buffer
	info := &meta.StreamInfo{BlockSizeMin: 4096, BlockSizeMax: 4096, SampleRate: rate, NChannels: channels, BitsPerSample: 16, NSamples: uint64(frames)}
	enc, err := flac.NewEncoder(&buf, info)
	if err != nil {
		return nil, err
	}
	for at := 0; at < frames; at += 4096 {
		n := min(4096, frames-at)
		left, right := make([]int32, n), make([]int32, n)
		for i := range n {
			left[i] = int32(int16(binary.LittleEndian.Uint16(pcm[(at+i)*4:])))
			right[i] = int32(int16(binary.LittleEndian.Uint16(pcm[(at+i)*4+2:])))
		}
		f := &frame.Frame{
			Header: frame.Header{HasFixedBlockSize: true, BlockSize: uint16(n), SampleRate: rate, Channels: frame.ChannelsLR, BitsPerSample: 16},
			Subframes: []*frame.Subframe{
				{SubHeader: frame.SubHeader{Pred: frame.PredVerbatim}, Samples: left, NSamples: n},
				{SubHeader: frame.SubHeader{Pred: frame.PredVerbatim}, Samples: right, NSamples: n},
			},
		}
		if err := enc.WriteFrame(f); err != nil {
			return nil, err
		}
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var chunkPattern = regexp.MustCompile(`dd if=(\S+) .* skip=(\d+) count=(\d+) `)

type fakeBox struct {
	mu       sync.Mutex
	files    map[string][]byte
	uploads  int
	closed   int
	commands [][]string
	script   func(out string) []string
	frames   int64
	parts    []string
	hold     bool
}

type fakeProcess struct {
	out     *io.PipeReader
	stopped chan struct{}
	stop    sync.Once
	code    int
	ended   chan struct{}
}

func (p *fakeProcess) Output() io.Reader { return p.out }

func (p *fakeProcess) Stop() { p.stop.Do(func() { close(p.stopped) }) }

func (p *fakeProcess) Wait(ctx context.Context) (int, string, error) {
	<-p.ended
	return p.code, "", nil
}

func (b *fakeBox) Upload(ctx context.Context, local, remote string) error {
	data, err := os.ReadFile(local)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.uploads++
	b.files[remote] = data
	return nil
}

func argValue(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func (b *fakeBox) Start(ctx context.Context, args []string) (Process, error) {
	b.mu.Lock()
	b.commands = append(b.commands, args)
	out := argValue(args, "--out")
	for _, part := range b.parts {
		b.files[out+"/"+part+".wav"] = append(header(b.frames), pcmFor(part, b.frames)...)
	}
	lines := b.script(out)
	hold := b.hold
	b.mu.Unlock()
	reader, writer := io.Pipe()
	p := &fakeProcess{out: reader, stopped: make(chan struct{}), ended: make(chan struct{})}
	go func() {
		defer close(p.ended)
		for _, line := range lines {
			if _, err := writer.Write([]byte(line + "\n")); err != nil {
				return
			}
		}
		if hold {
			<-p.stopped
			p.code = 1
		}
		writer.Close()
	}()
	return p, nil
}

func (b *fakeBox) Output(ctx context.Context, args []string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.commands = append(b.commands, args)
	if args[0] != "sh" {
		return nil, nil
	}
	m := chunkPattern.FindStringSubmatch(args[2])
	if m == nil {
		return nil, errors.New("unknown command")
	}
	skip, _ := strconv.Atoi(m[2])
	count, _ := strconv.Atoi(m[3])
	data := b.files[m[1]]
	if skip+count > len(data) {
		return nil, errors.New("past the end")
	}
	return encodeFLAC(data[skip : skip+count])
}

func (b *fakeBox) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed++
	return nil
}

func line(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func newFake(frames int64) *fakeBox {
	b := &fakeBox{files: map[string][]byte{}, frames: frames, parts: []string{"drums", "bass"}}
	b.script = func(out string) []string {
		half := frames / 2
		return []string{
			line(map[string]any{"stage": "reading"}),
			line(map[string]any{"stage": "parts", "parts": b.parts, "frames": frames, "backend": "CUDA0"}),
			line(map[string]any{"stage": "separating", "done": 1, "total": 2, "ready": []int64{half, frames}}),
			line(map[string]any{"stage": "separating", "done": 2, "total": 2, "ready": []int64{0, half}}),
			line(map[string]any{"stage": "done", "frames": frames, "rate": rate}),
		}
	}
	return b
}

type rig struct {
	box    *fakeBox
	opens  int
	billed []float64
	mu     sync.Mutex
	runner *Runner
}

func newRig(box *fakeBox) *rig {
	r := &rig{box: box}
	r.runner = NewRunner(func(ctx context.Context, cfg Config) (Box, error) {
		r.mu.Lock()
		r.opens++
		r.mu.Unlock()
		return box, nil
	}, time.Hour, func(gpu string, seconds float64) {
		r.mu.Lock()
		r.billed = append(r.billed, seconds)
		r.mu.Unlock()
	})
	return r
}

func songFile(t *testing.T, name string) string {
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("song bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestASongIsSplitInTheCloudAndArrivesInPieces(t *testing.T) {
	frames := int64(90_000)
	r := newRig(newFake(frames))
	working := filepath.Join(t.TempDir(), "working")
	var mu sync.Mutex
	var ready [][]int64
	var stages []string
	job := Job{
		Input: songFile(t, "song.MP3"), Working: working,
		Plan: separation.Plan{Engine: separation.EngineCloud, Options: separation.Options{Device: separation.DeviceProcessor}},
		Notify: func(p stems.Progress) {
			mu.Lock()
			defer mu.Unlock()
			stages = append(stages, p.Stage)
			if len(p.Ready) == 2 {
				data, err := os.ReadFile(partFile(working, "bass"))
				want := pcmFor("bass", frames)[p.Ready[0]*frameBytes : p.Ready[1]*frameBytes]
				if err != nil || !bytes.Equal(data[headerBytes+p.Ready[0]*frameBytes:headerBytes+p.Ready[1]*frameBytes], want) {
					t.Errorf("a section was announced before it was written: %v", err)
				}
				ready = append(ready, p.Ready)
			}
		},
	}
	result, err := r.runner.Separate(context.Background(), Config{GPU: "T4"}, job)
	if err != nil {
		t.Fatal(err)
	}
	if result.Frames != frames || strings.Join(result.Parts, ",") != "drums,bass" || result.Backend != "Modal T4, CUDA0" {
		t.Fatalf("%+v", result)
	}
	for _, part := range []string{"drums", "bass"} {
		data, err := os.ReadFile(partFile(working, part))
		if err != nil || !bytes.Equal(data, append(header(frames), pcmFor(part, frames)...)) {
			t.Fatalf("%s did not arrive whole: %v", part, err)
		}
	}
	mu.Lock()
	announced := separation.Ranges{}
	for _, span := range ready {
		announced = announced.Add(span[0], span[1])
	}
	if stages[0] != StageStarting || fmt.Sprint(announced) != fmt.Sprint(separation.Ranges{{0, frames}}) {
		t.Fatalf("%v %v", stages, ready)
	}
	mu.Unlock()
	engine := strings.Join(r.box.commands[0], " ")
	if !strings.HasPrefix(engine, "/opt/pm/pm-engine split --runtime /opt/stems --input /work/in/1.mp3 --out /work/out/2 --six /opt/models/six.gguf --device auto") {
		t.Fatalf("the processor choice is for this computer, the cloud always uses its GPU: %s", engine)
	}
	if !strings.HasSuffix(engine, "--stop-with-parent yes --workers 3 --threads 2") {
		t.Fatalf("the cloud splits several sections at once: %s", engine)
	}
}

func TestACloudThatCannotUseItsGraphicsCardStopsAtOnce(t *testing.T) {
	box := newFake(20_000)
	box.hold = true
	box.script = func(out string) []string {
		return []string{
			line(map[string]any{"stage": "reading"}),
			line(map[string]any{"stage": "parts", "parts": box.parts, "frames": int64(20_000), "backend": "CPU"}),
		}
	}
	r := newRig(box)
	job := Job{Input: songFile(t, "song.wav"), Working: filepath.Join(t.TempDir(), "w"), Notify: func(stems.Progress) {}}
	done := make(chan error, 1)
	go func() {
		_, err := r.runner.Separate(context.Background(), Config{GPU: "T4"}, job)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNoGPU) {
			t.Fatalf("expected the missing graphics card to stop the job, got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the job kept running on the cloud's processor")
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	if box.closed != 1 {
		t.Fatalf("the container without a working graphics card was kept, closed %d times", box.closed)
	}
}

func TestSeveralSongsShareOneContainerAndTheNextIsSentEarly(t *testing.T) {
	r := newRig(newFake(20_000))
	first, second := songFile(t, "a.wav"), songFile(t, "b.wav")
	job := Job{Input: first, Working: filepath.Join(t.TempDir(), "a"), Notify: func(stems.Progress) {}}
	if _, err := r.runner.Separate(context.Background(), Config{GPU: "T4"}, job); err != nil {
		t.Fatal(err)
	}
	r.runner.Prefetch(second)
	job.Input, job.Working = second, filepath.Join(t.TempDir(), "b")
	if _, err := r.runner.Separate(context.Background(), Config{GPU: "T4"}, job); err != nil {
		t.Fatal(err)
	}
	if r.opens != 1 || r.box.uploads != 2 || r.box.closed != 0 {
		t.Fatalf("opens %d uploads %d closed %d", r.opens, r.box.uploads, r.box.closed)
	}
	r.runner.Close()
	if r.box.closed != 1 || len(r.billed) != 1 || r.runner.Open() {
		t.Fatalf("closing bills the time once: %d %v", r.box.closed, r.billed)
	}
}

func TestCancellingStopsTheSongButKeepsTheContainer(t *testing.T) {
	box := newFake(20_000)
	box.hold = true
	box.script = func(string) []string { return []string{line(map[string]any{"stage": "reading"})} }
	r := newRig(box)
	ctx, cancel := context.WithCancel(context.Background())
	job := Job{Input: songFile(t, "a.wav"), Working: t.TempDir(), Notify: func(p stems.Progress) {
		if p.Stage == "reading" {
			cancel()
		}
	}}
	if _, err := r.runner.Separate(ctx, Config{}, job); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if box.closed != 0 || !r.runner.Open() {
		t.Fatal("a cancelled song should not throw away the container")
	}
}

func TestAFailedSplitClosesTheContainerAndBillsIt(t *testing.T) {
	box := newFake(20_000)
	box.script = func(string) []string {
		return []string{line(map[string]any{"stage": "error", "message": "out of memory"})}
	}
	r := newRig(box)
	job := Job{Input: songFile(t, "a.wav"), Working: t.TempDir(), Notify: func(stems.Progress) {}}
	_, err := r.runner.Separate(context.Background(), Config{}, job)
	if err == nil || err.Error() != "out of memory" {
		t.Fatal(err)
	}
	if box.closed != 1 || len(r.billed) != 1 || r.runner.Open() {
		t.Fatalf("closed %d billed %v", box.closed, r.billed)
	}
}

func TestTheLocalPartsMatchTheEngineLayout(t *testing.T) {
	dir := t.TempDir()
	if err := createParts(dir, []string{"vocals"}, 10); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(partFile(dir, "vocals"))
	if err != nil || len(data) != headerBytes+40 || string(data[0:4]) != "RIFF" || binary.LittleEndian.Uint32(data[40:44]) != 40 {
		t.Fatal(err, len(data))
	}
	if err := writeFrames(dir, "vocals", 5, []byte{1, 2, 3, 4}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(partFile(dir, "vocals"))
	if !bytes.Equal(data[headerBytes+20:headerBytes+24], []byte{1, 2, 3, 4}) {
		t.Fatal("frames were written in the wrong place")
	}
}

func TestModalErrorsAreShortButKeepTheirCause(t *testing.T) {
	cause := fmt.Errorf("failed to get auth token: %w", status.Error(codes.Unauthenticated, "Token not found."))
	err := Explain(cause)
	if err.Error() != "Modal refused the token. Check the token ID and secret in Settings" {
		t.Fatalf("got %q", err)
	}
	if !errors.Is(err, cause) || Explain(err) != err {
		t.Fatal("the cause was lost or explained twice")
	}
	if Explain(context.Canceled) != context.Canceled {
		t.Fatal("a cancel was rewritten")
	}
}
