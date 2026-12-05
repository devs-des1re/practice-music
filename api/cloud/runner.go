package cloud

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"practice-music/api/separation"
	"practice-music/api/stems"
)

const (
	StageStarting = "cloud"
	stageDone     = "done"
	stageError    = "error"
	uploadLimit   = 15 * time.Minute
)

type Job struct {
	Input   string
	Plan    separation.Plan
	FirstMs int64
	Working string
	Notify  func(stems.Progress)
}

type Result struct {
	Frames  int64
	Parts   []string
	Backend string
}

type upload struct {
	done   chan struct{}
	remote string
	err    error
}

type Runner struct {
	open   Opener
	linger time.Duration
	billed func(gpu string, seconds float64)
	now    func() time.Time

	mu      sync.Mutex
	box     Box
	cfg     Config
	born    time.Time
	idle    *time.Timer
	uploads map[string]*upload
	serial  int
	jobs    int
}

func NewRunner(open Opener, linger time.Duration, billed func(gpu string, seconds float64)) *Runner {
	return &Runner{open: open, linger: linger, billed: billed, now: time.Now}
}

func Tools() separation.Tools {
	return separation.Tools{Runtime: remoteRuntime, SixModel: remoteSix, DrumModel: remoteDrums, VocalModel: remoteVocals, Cloud: true}
}

func arguments(plan separation.Plan, in, out string, firstMs int64) []string {
	plan.Engine = separation.EngineFast
	plan.Options.Device = separation.DeviceAuto
	run := separation.Run{Input: in, Out: out, FirstMs: firstMs}
	args := append([]string{remoteEngine}, separation.Arguments(Tools(), plan, run)...)
	return append(args, "--workers", strconv.Itoa(remoteWorkers), "--threads", strconv.Itoa(remoteThreads))
}

func (r *Runner) Alive() (string, float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.box == nil {
		return "", 0
	}
	return r.cfg.GPU, r.now().Sub(r.born).Seconds()
}

func (r *Runner) Open() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.box != nil
}

func (r *Runner) takeLocked() func() {
	if r.idle != nil {
		r.idle.Stop()
		r.idle = nil
	}
	if r.box == nil {
		return func() {}
	}
	box, gpu, alive := r.box, r.cfg.GPU, r.now().Sub(r.born).Seconds()
	r.box, r.uploads = nil, nil
	return func() {
		_ = box.Close()
		if r.billed != nil {
			r.billed(gpu, alive)
		}
	}
}

func (r *Runner) Close() {
	r.mu.Lock()
	closeBox := r.takeLocked()
	r.mu.Unlock()
	closeBox()
}

func (r *Runner) acquire(ctx context.Context, cfg Config) (Box, error) {
	r.mu.Lock()
	if r.idle != nil {
		r.idle.Stop()
		r.idle = nil
	}
	if r.box != nil && r.cfg.same(cfg) {
		r.jobs++
		box := r.box
		r.mu.Unlock()
		return box, nil
	}
	closeOld := r.takeLocked()
	r.mu.Unlock()
	closeOld()
	box, err := r.open(ctx, cfg)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.box, r.cfg, r.born, r.uploads = box, cfg, r.now(), map[string]*upload{}
	r.jobs++
	r.mu.Unlock()
	return box, nil
}

func (r *Runner) release(broken bool) {
	r.mu.Lock()
	r.jobs--
	if broken {
		closeBox := r.takeLocked()
		r.mu.Unlock()
		closeBox()
		return
	}
	if r.jobs == 0 && r.box != nil && r.idle == nil {
		r.idle = time.AfterFunc(r.linger, r.Close)
	}
	r.mu.Unlock()
}

func (r *Runner) nextRemote(local string) string {
	r.serial++
	ext := strings.ToLower(filepath.Ext(local))
	return path.Join(remoteWork, "in", strconv.Itoa(r.serial)+ext)
}

func (r *Runner) Prefetch(local string) {
	r.mu.Lock()
	box := r.box
	if box == nil || r.uploads == nil || r.uploads[local] != nil {
		r.mu.Unlock()
		return
	}
	u := &upload{done: make(chan struct{}), remote: r.nextRemote(local)}
	r.uploads[local] = u
	r.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), uploadLimit)
		defer cancel()
		u.err = box.Upload(ctx, local, u.remote)
		close(u.done)
	}()
}

func (r *Runner) uploadFor(ctx context.Context, box Box, local string) (string, error) {
	r.mu.Lock()
	u := r.uploads[local]
	mine := u == nil
	if mine {
		u = &upload{done: make(chan struct{}), remote: r.nextRemote(local)}
		if r.uploads != nil {
			r.uploads[local] = u
		}
	}
	r.mu.Unlock()
	if mine {
		u.err = box.Upload(ctx, local, u.remote)
		close(u.done)
	}
	select {
	case <-u.done:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if u.err != nil {
		r.forget(local)
		return "", u.err
	}
	return u.remote, nil
}

func (r *Runner) forget(local string) {
	r.mu.Lock()
	if r.uploads != nil {
		delete(r.uploads, local)
	}
	r.mu.Unlock()
}

func (r *Runner) nextOut() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.serial++
	return path.Join(remoteWork, "out", strconv.Itoa(r.serial))
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func (r *Runner) Separate(ctx context.Context, cfg Config, job Job) (result Result, err error) {
	cfg.GPU = CleanGPU(cfg.GPU)
	job.Notify(stems.Progress{Stage: StageStarting})
	box, err := r.acquire(ctx, cfg)
	if err != nil {
		return Result{}, err
	}
	defer func() {
		r.release(err != nil && ctx.Err() == nil)
	}()
	remote, err := r.uploadFor(ctx, box, job.Input)
	if err != nil {
		return Result{}, err
	}
	defer r.forget(job.Input)
	out := r.nextOut()
	proc, err := box.Start(ctx, arguments(job.Plan, remote, out, job.FirstMs))
	if err != nil {
		return Result{}, err
	}
	stopWatch := context.AfterFunc(ctx, proc.Stop)
	defer stopWatch()
	pullCtx, stopPull := context.WithCancel(ctx)
	defer stopPull()
	pull := newPuller(box, out, job.Working, job.Notify)
	var beginErr error
	final, readErr := stems.Follow(proc.Output(), func(p stems.Progress) {
		if strings.EqualFold(p.Backend, "CPU") && beginErr == nil {
			beginErr = ErrNoGPU
			proc.Stop()
		}
		if p.Backend != "" {
			p.Backend = "Modal " + cfg.GPU + ", " + p.Backend
			result.Backend = p.Backend
		}
		if p.Stage == stems.StageParts && beginErr == nil {
			result.Parts = slices.Clone(p.Parts)
			if beginErr = pull.begin(pullCtx, p.Parts, p.Frames); beginErr != nil {
				proc.Stop()
			}
		}
		pull.seen(p)
		ready := p.Ready
		p.Ready = nil
		job.Notify(p)
		if len(ready) == 2 && beginErr == nil {
			pull.want(ready[0], ready[1])
		}
	})
	code, problem, waitErr := proc.Wait(ctx)
	switch {
	case ctx.Err() != nil:
		return Result{}, ctx.Err()
	case beginErr != nil:
		return Result{}, beginErr
	case final.Stage == stageError:
		return Result{}, errors.New(final.Message)
	case waitErr != nil:
		return Result{}, waitErr
	case readErr != nil:
		return Result{}, Explain(readErr)
	case final.Stage != stageDone || final.Frames <= 0 || code != 0:
		detail := lastLine(problem)
		if detail == "" {
			detail = "it ended without a result"
		}
		return Result{}, fmt.Errorf("the separator on Modal stopped (%s)", detail)
	}
	if err := pull.finish(ctx, final.Frames); err != nil {
		return Result{}, err
	}
	result.Frames = final.Frames
	_, _ = box.Output(ctx, []string{"rm", "-rf", out, remote})
	return result, nil
}
