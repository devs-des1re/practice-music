use std::io::{self, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Mutex, mpsc};

use serde_json::{Value, json};

use crate::assemble::{Assembler, Plan, Span};
use crate::decode;
use crate::ggml::{Model, Runtime};
use crate::parts::{HEADROOM, KIT, KIT_REST, PartFiles, RATE, SIX};
use crate::separate::{default_threads, exit_when_input_closes, lower_priority};

const MAX_SECONDS: usize = 3600;
const WINDOW_SECONDS: usize = 27;
const PAD_FRAMES: usize = 2 * RATE as usize;
const FADE_FRAMES: usize = RATE as usize / 10;
const VOCALS: &str = "vocals";
const INSTRUMENTAL: &str = "instrumental";

pub trait Separator {
    fn sources(&self) -> &[String];
    fn run(
        &mut self,
        samples: &[f32],
        notify: &mut dyn FnMut(f32),
    ) -> Result<Vec<Vec<f32>>, String>;
}

impl Separator for Model {
    fn sources(&self) -> &[String] {
        &self.sources
    }

    fn run(
        &mut self,
        samples: &[f32],
        notify: &mut dyn FnMut(f32),
    ) -> Result<Vec<Vec<f32>>, String> {
        self.separate(samples, RATE, notify)
    }
}

fn pick(
    stage: &mut dyn Separator,
    samples: &[f32],
    wanted: &[&str],
    notify: &mut dyn FnMut(f32),
) -> Result<Vec<Vec<f32>>, String> {
    let places = wanted
        .iter()
        .map(|name| {
            stage
                .sources()
                .iter()
                .position(|source| source == name)
                .ok_or_else(|| {
                    format!("the model does not separate {name}, it may be the wrong file")
                })
        })
        .collect::<Result<Vec<_>, _>>()?;
    let mut found = stage.run(samples, notify)?;
    if found.len() != stage.sources().len() || found.iter().any(|p| p.len() != samples.len()) {
        return Err("the model returned the wrong amount of sound".into());
    }
    Ok(places
        .into_iter()
        .map(|at| std::mem::take(&mut found[at]))
        .collect())
}

pub struct Stages {
    pub vocals: Option<Box<dyn Separator>>,
    pub six: Option<Box<dyn Separator>>,
    pub drums: Option<Box<dyn Separator>>,
}

impl Stages {
    pub fn parts(&self) -> Vec<&'static str> {
        let mut parts = Vec::new();
        if self.six.is_some() {
            parts.extend(SIX);
        }
        if self.drums.is_some() {
            parts.extend(KIT);
            parts.push(KIT_REST);
        }
        parts
    }

    fn steps(&self) -> usize {
        [&self.vocals, &self.six, &self.drums]
            .iter()
            .filter(|s| s.is_some())
            .count()
            .max(1)
    }

    pub fn apply(
        &mut self,
        chunk: &[f32],
        notify: &mut dyn FnMut(f32),
    ) -> Result<Vec<Vec<f32>>, String> {
        let steps = self.steps() as f32;
        let mut finished = 0.0f32;
        let mut stage_done = |stage: &mut Box<dyn Separator>,
                              samples: &[f32],
                              wanted: &[&str]|
         -> Result<Vec<Vec<f32>>, String> {
            let before = finished;
            let found = pick(stage.as_mut(), samples, wanted, &mut |f| {
                notify((before + f) / steps)
            })?;
            finished += 1.0;
            Ok(found)
        };
        let mut out = Vec::new();
        if let Some(six) = &mut self.six {
            let clean = match &mut self.vocals {
                Some(model) => Some(stage_done(model, chunk, &[VOCALS, INSTRUMENTAL])?),
                None => None,
            };
            let source = clean.as_ref().map_or(chunk, |c| c[1].as_slice());
            out = stage_done(six, source, &SIX)?;
            if let Some(mut clean) = clean {
                let voice = SIX.iter().position(|n| *n == VOCALS).unwrap_or(3);
                let other = SIX.iter().position(|n| *n == "other").unwrap_or(2);
                let left_over = std::mem::replace(&mut out[voice], clean.swap_remove(0));
                for (sum, extra) in out[other].iter_mut().zip(left_over) {
                    *sum += extra;
                }
            }
        }
        if let Some(model) = &mut self.drums {
            let whole = match out.first() {
                Some(drums) => drums.clone(),
                None => chunk.to_vec(),
            };
            let kit = stage_done(model, &whole, &KIT)?;
            let mut rest = whole;
            for piece in &kit {
                for (left, part) in rest.iter_mut().zip(piece) {
                    *left -= part;
                }
            }
            out.extend(kit);
            out.push(rest);
        }
        Ok(out)
    }
}

pub fn prepare(mix: &mut [f32], from_drums: bool) {
    if from_drums {
        for v in mix.iter_mut() {
            *v /= HEADROOM;
        }
        return;
    }
    if mix.is_empty() {
        return;
    }
    let mean = (mix.iter().map(|v| f64::from(*v)).sum::<f64>() / mix.len() as f64) as f32;
    for v in mix.iter_mut() {
        *v -= mean;
    }
}

pub fn separate_all(
    mix: &[f32],
    stages: &mut Stages,
    assembler: &mut Assembler,
    files: &PartFiles,
    first_frame: usize,
    report: &mut dyn FnMut(Value),
) -> Result<(), String> {
    let order = assembler.plan().order(first_frame);
    let total = order.len();
    for (done, index) in order.into_iter().enumerate() {
        let Span { start, end } = assembler.plan().input(index);
        let percent = |part: f32| ((done as f32 + part) / total as f32 * 100.0).floor();
        let parts = stages.apply(&mix[start * 2..end * 2], &mut |f| {
            report(json!({
                "stage": "separating", "done": done, "total": total, "percent": percent(f),
            }));
        })?;
        let ready = assembler
            .put(files, index, &parts)
            .map_err(|e| format!("could not write the instruments: {e}"))?;
        report(json!({
            "stage": "separating", "done": done + 1, "total": total, "percent": percent(1.0),
            "ready": [ready.start, ready.end],
        }));
    }
    Ok(())
}

enum Note {
    Ready(Vec<&'static str>, String),
    Failed(String),
    Progress(usize, f32),
    Done(usize, usize, Result<Vec<Vec<f32>>, String>),
}

pub type Opener<'a> = dyn Fn() -> Result<(Stages, String), String> + Sync + 'a;

struct Shared<'a> {
    mix: &'a [f32],
    plan: Plan,
    order: Vec<usize>,
    next: AtomicUsize,
    stop: AtomicBool,
    opening: Mutex<()>,
    open: &'a Opener<'a>,
}

fn work(worker: usize, shared: &Shared, tx: &mpsc::Sender<Note>) {
    let Shared {
        mix,
        plan,
        order,
        next,
        stop,
        opening,
        open,
    } = shared;
    let opened = {
        let _held = opening.lock().unwrap_or_else(|e| e.into_inner());
        open()
    };
    let mut stages = match opened {
        Ok((stages, backend)) => {
            if tx.send(Note::Ready(stages.parts(), backend)).is_err() {
                return;
            }
            stages
        }
        Err(message) => {
            let _ = tx.send(Note::Failed(message));
            return;
        }
    };
    while !stop.load(Ordering::Relaxed) {
        let Some(&index) = order.get(next.fetch_add(1, Ordering::Relaxed)) else {
            break;
        };
        let Span { start, end } = plan.input(index);
        let parts = stages.apply(&mix[start * 2..end * 2], &mut |f| {
            let _ = tx.send(Note::Progress(worker, f));
        });
        let failed = parts.is_err();
        if tx.send(Note::Done(worker, index, parts)).is_err() || failed {
            break;
        }
    }
}

fn gather(
    rx: &mpsc::Receiver<Note>,
    workers: usize,
    total: usize,
    assembler: &mut Assembler,
    out: &Path,
    report: &mut dyn FnMut(Value),
) -> Result<PartFiles, String> {
    let mut files: Option<PartFiles> = None;
    let mut failures = Vec::new();
    let mut fractions = vec![0.0f32; workers];
    let mut done = 0;
    let mut shown = -1.0f32;
    while done < total || files.is_none() {
        let Ok(note) = rx.recv() else {
            return Err(failures
                .into_iter()
                .next()
                .unwrap_or_else(|| "the separation stopped before the song was done".into()));
        };
        match note {
            Note::Ready(names, backend) => {
                if files.is_none() {
                    let made = PartFiles::create(out, &names, assembler.plan().frames)
                        .map_err(|e| format!("could not write the instruments: {e}"))?;
                    report(json!({
                        "stage": "parts", "parts": made.names(), "frames": made.frames(),
                        "backend": backend,
                    }));
                    files = Some(made);
                }
                continue;
            }
            Note::Failed(message) => {
                failures.push(message);
                continue;
            }
            Note::Progress(worker, fraction) => fractions[worker] = fraction,
            Note::Done(worker, index, parts) => {
                fractions[worker] = 0.0;
                let parts = parts?;
                let Some(files) = &files else {
                    return Err("a piece of the song arrived before the parts were made".into());
                };
                let ready = assembler
                    .put(files, index, &parts)
                    .map_err(|e| format!("could not write the instruments: {e}"))?;
                done += 1;
                let percent =
                    ((done as f32 + fractions.iter().sum::<f32>()) / total as f32 * 100.0).floor();
                shown = shown.max(percent);
                report(json!({
                    "stage": "separating", "done": done, "total": total, "percent": shown,
                    "ready": [ready.start, ready.end],
                }));
                continue;
            }
        }
        let percent =
            ((done as f32 + fractions.iter().sum::<f32>()) / total as f32 * 100.0).floor();
        if percent > shown {
            shown = percent;
            report(json!({
                "stage": "separating", "done": done, "total": total, "percent": percent,
            }));
        }
    }
    files.ok_or_else(|| "the separation made no parts".into())
}

pub fn separate_parallel(
    mix: &[f32],
    workers: usize,
    open: &Opener,
    plan: Plan,
    first_frame: usize,
    out: &Path,
    report: &mut dyn FnMut(Value),
) -> Result<PartFiles, String> {
    let shared = Shared {
        mix,
        plan,
        order: plan.order(first_frame),
        next: AtomicUsize::new(0),
        stop: AtomicBool::new(false),
        opening: Mutex::new(()),
        open,
    };
    let total = shared.order.len();
    let workers = workers.clamp(1, total.max(1));
    let mut assembler = Assembler::new(plan);
    std::thread::scope(|scope| {
        let (tx, rx) = mpsc::channel();
        for worker in 0..workers {
            let tx = tx.clone();
            let shared = &shared;
            scope.spawn(move || work(worker, shared, &tx));
        }
        drop(tx);
        let result = gather(&rx, workers, total, &mut assembler, out, report);
        if result.is_err() {
            shared.stop.store(true, Ordering::Relaxed);
        }
        result
    })
}

#[derive(Debug, Default, PartialEq)]
pub struct Job {
    pub runtime: PathBuf,
    pub input: PathBuf,
    pub out: PathBuf,
    pub six: Option<PathBuf>,
    pub vocals: Option<PathBuf>,
    pub drums: Option<PathBuf>,
    pub from_drums: bool,
    pub processor_only: bool,
    pub threads: usize,
    pub workers: usize,
    pub first_ms: u64,
    pub window_seconds: usize,
    pub stop_with_parent: bool,
}

pub fn parse(args: &[String]) -> Result<Job, String> {
    let mut job = Job {
        threads: default_threads(std::thread::available_parallelism().map_or(2, usize::from)),
        window_seconds: WINDOW_SECONDS,
        workers: 1,
        ..Job::default()
    };
    let mut rest = args.iter();
    while let Some(flag) = rest.next() {
        let value = rest.next().ok_or_else(|| format!("{flag} needs a value"))?;
        let number = || {
            value
                .parse::<u64>()
                .map_err(|_| format!("{flag} needs a number"))
        };
        match flag.as_str() {
            "--runtime" => job.runtime = PathBuf::from(value),
            "--input" => job.input = PathBuf::from(value),
            "--out" => job.out = PathBuf::from(value),
            "--six" => job.six = Some(PathBuf::from(value)),
            "--vocals" => job.vocals = Some(PathBuf::from(value)),
            "--drums" => job.drums = Some(PathBuf::from(value)),
            "--from-drums" => job.from_drums = value == "yes",
            "--device" => job.processor_only = value == "cpu",
            "--stop-with-parent" => job.stop_with_parent = value == "yes",
            "--threads" => job.threads = (number()? as usize).clamp(1, 64),
            "--workers" => job.workers = (number()? as usize).clamp(1, 8),
            "--first-ms" => job.first_ms = number()?,
            "--window-seconds" => job.window_seconds = (number()? as usize).clamp(8, 600),
            other => return Err(format!("unknown option {other}")),
        }
    }
    if job.runtime.as_os_str().is_empty()
        || job.input.as_os_str().is_empty()
        || job.out.as_os_str().is_empty()
    {
        return Err("--runtime, --input and --out are required".into());
    }
    if job.from_drums {
        if job.drums.is_none() || job.six.is_some() || job.vocals.is_some() {
            return Err("splitting a drum part needs only --drums".into());
        }
    } else if job.six.is_none() {
        return Err("--six is required".into());
    }
    Ok(job)
}

fn open(
    runtime: &Runtime,
    model: &Option<PathBuf>,
    job: &Job,
    backends: &mut Vec<String>,
) -> Result<Option<Box<dyn Separator>>, String> {
    let Some(path) = model else {
        return Ok(None);
    };
    let opened = Model::open(runtime, Path::new(path), job.processor_only, job.threads)?;
    backends.push(opened.backend.clone());
    Ok(Some(Box::new(opened)))
}

fn open_stages(job: &Job) -> Result<(Stages, String), String> {
    let runtime = Runtime::load(&job.runtime)?;
    let mut backends = Vec::new();
    let stages = Stages {
        vocals: open(&runtime, &job.vocals, job, &mut backends)?,
        six: open(&runtime, &job.six, job, &mut backends)?,
        drums: open(&runtime, &job.drums, job, &mut backends)?,
    };
    Ok((stages, backends.first().cloned().unwrap_or_default()))
}

fn run_job(job: &Job, report: &mut dyn FnMut(Value)) -> Result<usize, String> {
    report(json!({ "stage": "reading" }));
    let native = decode::decode_file(&job.input.to_string_lossy())?;
    if native.len_frames() / native.rate.max(1) as usize > MAX_SECONDS {
        return Err("songs longer than an hour cannot be separated".into());
    }
    let mut track = decode::resample(&native, RATE);
    drop(native);
    let frames = track.len_frames();
    if frames == 0 {
        return Err("the song has no sound in it".into());
    }
    prepare(&mut track.frames, job.from_drums);
    report(json!({ "stage": "preparing" }));
    let plan = Plan::new(
        frames,
        job.window_seconds * RATE as usize,
        PAD_FRAMES,
        FADE_FRAMES,
    );
    let first = (job.first_ms.saturating_mul(u64::from(RATE)) / 1000) as usize;
    if job.workers > 1 {
        let files = separate_parallel(
            &track.frames,
            job.workers,
            &|| open_stages(job),
            plan,
            first,
            &job.out,
            report,
        )?;
        files
            .finish()
            .map_err(|e| format!("could not write the instruments: {e}"))?;
        return Ok(frames);
    }
    let (mut stages, backend) = open_stages(job)?;
    let names = stages.parts();
    let files = PartFiles::create(&job.out, &names, frames)
        .map_err(|e| format!("could not write the instruments: {e}"))?;
    report(json!({
        "stage": "parts", "parts": files.names(), "frames": files.frames(),
        "backend": backend,
    }));
    let mut assembler = Assembler::new(plan);
    separate_all(
        &track.frames,
        &mut stages,
        &mut assembler,
        &files,
        first,
        report,
    )?;
    files
        .finish()
        .map_err(|e| format!("could not write the instruments: {e}"))?;
    Ok(frames)
}

pub fn command(args: &[String]) -> bool {
    let mut say = |value: Value| {
        let stdout = io::stdout();
        let mut out = stdout.lock();
        let _ = writeln!(out, "{value}");
        let _ = out.flush();
    };
    lower_priority();
    let job = parse(args).inspect(|job| {
        if job.stop_with_parent {
            exit_when_input_closes();
        }
    });
    match job.and_then(|job| run_job(&job, &mut say)) {
        Ok(frames) => {
            say(json!({ "stage": "done", "frames": frames, "rate": RATE }));
            true
        }
        Err(message) => {
            say(json!({ "stage": "error", "message": message }));
            false
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::parts::tests::scratch;

    struct Shares {
        names: Vec<String>,
        shares: Vec<f32>,
        heard: std::rc::Rc<std::cell::RefCell<Vec<f32>>>,
    }

    impl Separator for Shares {
        fn sources(&self) -> &[String] {
            &self.names
        }

        fn run(
            &mut self,
            samples: &[f32],
            notify: &mut dyn FnMut(f32),
        ) -> Result<Vec<Vec<f32>>, String> {
            self.heard.borrow_mut().push(samples[0]);
            notify(0.5);
            notify(1.0);
            Ok(self
                .shares
                .iter()
                .map(|share| samples.iter().map(|v| v * share).collect())
                .collect())
        }
    }

    type Heard = std::rc::Rc<std::cell::RefCell<Vec<f32>>>;

    fn fake(names: &[&str], shares: &[f32]) -> (Option<Box<dyn Separator>>, Heard) {
        let heard = Heard::default();
        let model = Shares {
            names: names.iter().map(|n| (*n).to_string()).collect(),
            shares: shares.to_vec(),
            heard: heard.clone(),
        };
        (Some(Box::new(model)), heard)
    }

    fn shuffled_six() -> (Option<Box<dyn Separator>>, Heard) {
        fake(
            &["bass", "drums", "vocals", "other", "piano", "guitar"],
            &[0.2, 0.4, 0.1, 0.15, 0.05, 0.1],
        )
    }

    fn close(a: f32, b: f32) -> bool {
        (a - b).abs() < 1e-5
    }

    #[test]
    fn parts_come_out_by_name_whatever_order_the_model_uses() {
        let (six, _) = shuffled_six();
        let mut stages = Stages {
            vocals: None,
            six,
            drums: None,
        };
        assert_eq!(stages.parts(), SIX.to_vec());
        let out = stages.apply(&[1.0, 1.0], &mut |_| {}).unwrap();
        for (part, share) in out.iter().zip([0.4, 0.2, 0.15, 0.1, 0.1, 0.05]) {
            assert!(close(part[0], share), "{} {share}", part[0]);
        }
    }

    #[test]
    fn better_vocals_replace_the_voice_and_nothing_is_lost() {
        let (six, heard_six) = shuffled_six();
        let (vocals, _) = fake(&["vocals", "instrumental"], &[0.25, 0.75]);
        let mut stages = Stages {
            vocals,
            six,
            drums: None,
        };
        let out = stages.apply(&[1.0, 1.0], &mut |_| {}).unwrap();
        assert!(
            close(heard_six.borrow()[0], 0.75),
            "six must hear the music without the voice"
        );
        assert!(close(out[3][0], 0.25));
        assert!(close(out[2][0], 0.75 * (0.15 + 0.1)));
        assert!(close(out.iter().map(|p| p[0]).sum(), 1.0));
    }

    #[test]
    fn the_drum_pieces_and_the_rest_add_back_to_the_drums() {
        let (six, _) = shuffled_six();
        let (drums, heard) = fake(
            &["kick", "snare", "toms", "hh", "ride", "crash"],
            &[0.3, 0.25, 0.1, 0.1, 0.05, 0.05],
        );
        let mut stages = Stages {
            vocals: None,
            six,
            drums,
        };
        assert_eq!(stages.parts().len(), 13);
        let mut progress = Vec::new();
        let out = stages
            .apply(&[1.0, -1.0], &mut |f| progress.push(f))
            .unwrap();
        assert!(close(heard.borrow()[0], 0.4));
        let kit: f32 = out[6..].iter().map(|p| p[0]).sum();
        assert!(close(kit, 0.4), "{kit}");
        assert!(close(out[12][0], 0.4 * 0.15));
        assert_eq!(progress, vec![0.25, 0.5, 0.75, 1.0]);
    }

    #[test]
    fn a_drum_part_can_be_split_on_its_own() {
        let (drums, heard) = fake(
            &["kick", "snare", "toms", "hh", "ride", "crash"],
            &[0.5, 0.2, 0.1, 0.1, 0.05, 0.05],
        );
        let mut stages = Stages {
            vocals: None,
            six: None,
            drums,
        };
        let mut mix = vec![0.25f32, 0.25];
        prepare(&mut mix, true);
        let out = stages.apply(&mix, &mut |_| {}).unwrap();
        assert!(close(heard.borrow()[0], 0.5));
        assert_eq!((out.len(), stages.parts()[6]), (7, KIT_REST));
        assert!(close(out[0][0], 0.25) && close(out[6][0], 0.0));
    }

    #[test]
    fn a_model_without_the_expected_parts_is_refused() {
        let (six, _) = fake(&["drums", "bass"], &[0.5, 0.5]);
        let mut stages = Stages {
            vocals: None,
            six,
            drums: None,
        };
        assert!(
            stages
                .apply(&[0.0, 0.0], &mut |_| {})
                .unwrap_err()
                .contains("wrong file")
        );
    }

    #[test]
    fn the_offset_is_removed_before_separating() {
        let mut mix = vec![0.6f32, 0.4, 0.2, 0.0];
        prepare(&mut mix, false);
        assert!(mix.iter().sum::<f32>().abs() < 1e-6 && close(mix[0], 0.3));
    }

    #[test]
    fn windows_are_reported_as_they_finish_starting_at_the_playhead() {
        let folder = scratch("split-order");
        let (six, _) = shuffled_six();
        let mut stages = Stages {
            vocals: None,
            six,
            drums: None,
        };
        let files = PartFiles::create(&folder, &stages.parts(), 1000).unwrap();
        let mut assembler = Assembler::new(Plan::new(1000, 300, 40, 20));
        let mix: Vec<f32> = (0..2000)
            .map(|i| ((i / 2) as f32 * 0.01).sin() * 0.5)
            .collect();
        let mut ready = Vec::new();
        let mut percents = Vec::new();
        separate_all(&mix, &mut stages, &mut assembler, &files, 650, &mut |v| {
            if let Some(range) = v["ready"].as_array() {
                ready.push((range[0].as_u64().unwrap(), range[1].as_u64().unwrap()));
            }
            percents.push(v["percent"].as_f64().unwrap());
        })
        .unwrap();
        assert_eq!(ready, vec![(580, 920), (880, 1000), (0, 320), (280, 620)]);
        assert!(percents.windows(2).all(|w| w[0] <= w[1]) && percents.last() == Some(&100.0));
        let drums = files.read(0, 0, 1000).unwrap();
        for frame in [0usize, 299, 300, 600, 899, 999] {
            let want = (mix[frame * 2] * 0.4 * HEADROOM * f32::from(i16::MAX)).round() as i32;
            assert!((i32::from(drums[frame * 2]) - want).abs() <= 1, "{frame}");
        }
        std::fs::remove_dir_all(folder).unwrap();
    }

    fn wave() -> Vec<f32> {
        (0..2000)
            .map(|i| ((i / 2) as f32 * 0.01).sin() * 0.5)
            .collect()
    }

    fn six_stages() -> Result<(Stages, String), String> {
        let (six, _) = shuffled_six();
        Ok((
            Stages {
                vocals: None,
                six,
                drums: None,
            },
            "FAKE0".into(),
        ))
    }

    #[test]
    fn several_workers_make_the_same_song_as_one() {
        let mix = wave();
        let alone = scratch("split-alone");
        let (mut stages, _) = six_stages().unwrap();
        let files = PartFiles::create(&alone, &stages.parts(), 1000).unwrap();
        let mut assembler = Assembler::new(Plan::new(1000, 300, 40, 20));
        separate_all(&mix, &mut stages, &mut assembler, &files, 650, &mut |_| {}).unwrap();

        let together = scratch("split-together");
        let mut ready = Vec::new();
        let mut percents = Vec::new();
        let mut parts_seen = Vec::new();
        let made = separate_parallel(
            &mix,
            3,
            &six_stages,
            Plan::new(1000, 300, 40, 20),
            650,
            &together,
            &mut |v| {
                if v["stage"] == "parts" {
                    parts_seen.push(v["backend"].as_str().unwrap().to_string());
                }
                if let Some(range) = v["ready"].as_array() {
                    ready.push((range[0].as_u64().unwrap(), range[1].as_u64().unwrap()));
                }
                if let Some(p) = v["percent"].as_f64() {
                    percents.push(p);
                }
            },
        )
        .unwrap();
        assert_eq!(parts_seen, vec!["FAKE0".to_string()]);
        ready.sort_unstable();
        assert_eq!(ready, vec![(0, 320), (280, 620), (580, 920), (880, 1000)]);
        assert!(percents.windows(2).all(|w| w[0] <= w[1]) && percents.last() == Some(&100.0));
        for part in 0..files.count() {
            let one = files.read(part, 0, 1000).unwrap();
            let many = made.read(part, 0, 1000).unwrap();
            for (a, b) in one.iter().zip(&many) {
                assert!((i32::from(*a) - i32::from(*b)).abs() <= 1, "part {part}");
            }
        }
        std::fs::remove_dir_all(alone).unwrap();
        std::fs::remove_dir_all(together).unwrap();
    }

    #[test]
    fn a_worker_that_cannot_load_is_left_out() {
        let calls = AtomicUsize::new(0);
        let folder = scratch("split-one-fails");
        let open = || {
            if calls.fetch_add(1, Ordering::SeqCst) == 0 {
                return Err("out of graphics memory".to_string());
            }
            six_stages()
        };
        let made = separate_parallel(
            &wave(),
            3,
            &open,
            Plan::new(1000, 300, 40, 20),
            0,
            &folder,
            &mut |_| {},
        );
        assert!(made.is_ok() && calls.load(Ordering::SeqCst) == 3);
        std::fs::remove_dir_all(folder).unwrap();

        let folder = scratch("split-all-fail");
        let failed = separate_parallel(
            &wave(),
            2,
            &|| Err("the model could not be loaded".to_string()),
            Plan::new(1000, 300, 40, 20),
            0,
            &folder,
            &mut |_| {},
        );
        assert_eq!(
            failed.err().as_deref(),
            Some("the model could not be loaded")
        );
        let _ = std::fs::remove_dir_all(folder);
    }

    #[test]
    fn options_are_checked() {
        let words = |text: &str| text.split(' ').map(String::from).collect::<Vec<_>>();
        let job = parse(&words(
            "--runtime r --input s.mp3 --out d --six m.gguf --drums k.gguf --first-ms 61000 --device cpu --threads 3",
        ))
        .unwrap();
        assert!(job.processor_only && job.threads == 3 && job.first_ms == 61000);
        assert_eq!((job.window_seconds, job.workers), (WINDOW_SECONDS, 1));
        let job = parse(&words("--runtime r --input s --out d --six m --workers 3")).unwrap();
        assert_eq!(job.workers, 3);
        assert_eq!(
            parse(&words("--runtime r --input s --out d --six m --workers 99"))
                .unwrap()
                .workers,
            8
        );
        assert!(parse(&words("--runtime r --input s --out d")).is_err());
        assert!(parse(&words("--runtime r --input s --out d --from-drums yes")).is_err());
        assert!(
            parse(&words(
                "--runtime r --input s --out d --from-drums yes --drums k --six m"
            ))
            .is_err()
        );
        assert!(
            parse(&words(
                "--runtime r --input s --out d --from-drums yes --drums k"
            ))
            .is_ok()
        );
        assert!(parse(&words("--six m")).is_err());
        assert!(parse(&words("--wat 1")).is_err());
    }
}
