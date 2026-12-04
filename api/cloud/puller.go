package cloud

import (
	"context"
	"fmt"
	"path"
	"sync"

	"practice-music/api/separation"
	"practice-music/api/stems"
)

const maxSpanFrames = 60 * rate

type puller struct {
	box      Box
	remote   string
	local    string
	parts    []string
	notify   func(stems.Progress)
	mu       sync.Mutex
	last     stems.Progress
	wanted   separation.Ranges
	fetched  separation.Ranges
	err      error
	wake     chan struct{}
	finished chan struct{}
	closing  bool
	started  bool
}

func newPuller(box Box, remote, local string, notify func(stems.Progress)) *puller {
	return &puller{box: box, remote: remote, local: local, notify: notify, wake: make(chan struct{}, 1), finished: make(chan struct{})}
}

func chunkCommand(file string, start, end int64) []string {
	return []string{"sh", "-c", fmt.Sprintf(
		"dd if=%s bs=1M iflag=skip_bytes,count_bytes skip=%d count=%d status=none | flac --silent --force-raw-format --endian=little --sign=signed --channels=%d --bps=16 --sample-rate=%d --stdout -",
		file, headerBytes+start*frameBytes, (end-start)*frameBytes, channels, rate)}
}

func splitSpan(start, end int64) [][2]int64 {
	var out [][2]int64
	for at := start; at < end; at += maxSpanFrames {
		out = append(out, [2]int64{at, min(end, at+maxSpanFrames)})
	}
	return out
}

func missing(have separation.Ranges, frames int64) [][2]int64 {
	var out [][2]int64
	at := int64(0)
	for _, span := range have {
		if span[0] > at {
			out = append(out, [2]int64{at, min(span[0], frames)})
		}
		at = max(at, span[1])
	}
	if at < frames {
		out = append(out, [2]int64{at, frames})
	}
	return out
}

func (p *puller) begin(ctx context.Context, parts []string, frames int64) error {
	if err := createParts(p.local, parts, frames); err != nil {
		return err
	}
	p.mu.Lock()
	p.parts = append([]string(nil), parts...)
	p.started = true
	p.mu.Unlock()
	go p.loop(ctx)
	return nil
}

func (p *puller) seen(progress stems.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	progress.Ready = nil
	p.last = progress
}

func (p *puller) want(start, end int64) {
	p.mu.Lock()
	p.wanted = p.wanted.Add(start, end)
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *puller) loop(ctx context.Context) {
	defer close(p.finished)
	for {
		p.mu.Lock()
		spans, closing := p.wanted, p.closing
		p.wanted = nil
		p.mu.Unlock()
		for _, span := range spans {
			if err := p.fetch(ctx, span[0], span[1], true); err != nil {
				p.fail(err)
				return
			}
		}
		if closing && len(spans) == 0 {
			return
		}
		if len(spans) > 0 {
			continue
		}
		select {
		case <-p.wake:
		case <-ctx.Done():
			return
		}
	}
}

func (p *puller) fail(err error) {
	p.mu.Lock()
	if p.err == nil {
		p.err = err
	}
	p.mu.Unlock()
}

func (p *puller) fetch(ctx context.Context, start, end int64, tell bool) error {
	for _, span := range splitSpan(start, end) {
		if err := p.fetchSpan(ctx, span[0], span[1]); err != nil {
			return err
		}
		p.mu.Lock()
		p.fetched = p.fetched.Add(span[0], span[1])
		update := p.last
		p.mu.Unlock()
		if tell && update.Stage != "" {
			update.Ready = []int64{span[0], span[1]}
			p.notify(update)
		}
	}
	return nil
}

func (p *puller) fetchSpan(ctx context.Context, start, end int64) error {
	p.mu.Lock()
	parts := append([]string(nil), p.parts...)
	p.mu.Unlock()
	errs := make([]error, len(parts))
	var wg sync.WaitGroup
	for i, name := range parts {
		wg.Go(func() {
			data, err := p.box.Output(ctx, chunkCommand(path.Join(p.remote, name+".wav"), start, end))
			if err == nil {
				data, err = decodeFLAC(data)
			}
			if err == nil && int64(len(data)) != (end-start)*frameBytes {
				err = fmt.Errorf("a downloaded section of %s has the wrong length", name)
			}
			if err == nil {
				err = writeFrames(p.local, name, start, data)
			}
			errs[i] = err
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *puller) finish(ctx context.Context, frames int64) error {
	p.mu.Lock()
	p.closing = true
	started := p.started
	p.mu.Unlock()
	if !started {
		return fmt.Errorf("the separator finished without naming its parts")
	}
	select {
	case p.wake <- struct{}{}:
	default:
	}
	select {
	case <-p.finished:
	case <-ctx.Done():
		return ctx.Err()
	}
	p.mu.Lock()
	err, have := p.err, p.fetched
	p.mu.Unlock()
	if err != nil {
		return err
	}
	for _, gap := range missing(have, frames) {
		if err := p.fetch(ctx, gap[0], gap[1], false); err != nil {
			return err
		}
	}
	return nil
}
