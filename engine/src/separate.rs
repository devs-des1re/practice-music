use std::fs::File;
use std::io::{self, BufWriter, Write};
use std::path::{Path, PathBuf};

use serde_json::{Value, json};
use tract_linalg::multithread::{Executor, set_default_executor};
use tract_onnx::prelude::*;

use crate::decode;
use crate::tape::{HEADER_BYTES, header, to_pcm};

pub const NAMES: [&str; 6] = ["drums", "bass", "other", "vocals", "guitar", "piano"];
pub const RATE: u32 = 44_100;
pub const SEGMENT: usize = 343_980;
pub const OVERLAP: usize = SEGMENT / 4;
pub const HEADROOM: f32 = 0.5;
const CHANNELS: usize = 2;
const MAX_SECONDS: u32 = 3600;

pub struct Shape {
    pub segment: usize,
    pub overlap: usize,
}

pub fn chunk_count(frames: usize, shape: &Shape) -> usize {
    if frames == 0 {
        return 0;
    }
    let stride = shape.segment - shape.overlap;
    1 + frames.saturating_sub(shape.segment).div_ceil(stride)
}

fn fade(index: usize, chunk: usize, chunks: usize, shape: &Shape) -> f32 {
    let step = 1.0 / (shape.overlap + 1) as f32;
    if chunk > 0 && index < shape.overlap {
        return (index + 1) as f32 * step;
    }
    if chunk + 1 < chunks && index >= shape.segment - shape.overlap {
        return (shape.segment - index) as f32 * step;
    }
    1.0
}

fn level_of(mix: &[f32]) -> (f32, f32) {
    let frames = mix.len() / CHANNELS;
    if frames == 0 {
        return (0.0, 1.0);
    }
    let mono = |f: usize| f64::from(0.5 * (mix[f * 2] + mix[f * 2 + 1]));
    let mean = (0..frames).map(mono).sum::<f64>() / frames as f64;
    let variance = (0..frames).map(|f| (mono(f) - mean).powi(2)).sum::<f64>() / frames as f64;
    let spread = variance.sqrt();
    (mean as f32, if spread > 1e-5 { spread as f32 } else { 1.0 })
}

pub fn split<M, S>(
    mix: &[f32],
    shape: &Shape,
    mut model: M,
    mut sink: S,
) -> Result<(), String>
where
    M: FnMut(Vec<f32>) -> Result<Vec<f32>, String>,
    S: FnMut(usize, usize, &[Vec<f32>]) -> Result<(), String>,
{
    let frames = mix.len() / CHANNELS;
    let chunks = chunk_count(frames, shape);
    let stride = shape.segment - shape.overlap;
    let (mean, spread) = level_of(mix);
    let stems = NAMES.len();
    let mut sums = vec![vec![0.0f32; shape.segment * CHANNELS]; stems];
    let mut weights = vec![0.0f32; shape.segment];
    for chunk in 0..chunks {
        let start = chunk * stride;
        let length = shape.segment.min(frames - start);
        let mut input = vec![0.0f32; shape.segment * CHANNELS];
        for f in 0..length {
            for c in 0..CHANNELS {
                input[c * shape.segment + f] = (mix[(start + f) * CHANNELS + c] - mean) / spread;
            }
        }
        let output = model(input)?;
        if output.len() != stems * CHANNELS * shape.segment {
            return Err("the model returned the wrong amount of sound".into());
        }
        for f in 0..length {
            let weight = fade(f, chunk, chunks, shape);
            weights[f] += weight;
            for (s, sum) in sums.iter_mut().enumerate() {
                for c in 0..CHANNELS {
                    let value = output[(s * CHANNELS + c) * shape.segment + f];
                    sum[f * CHANNELS + c] += (value * spread + mean / stems as f32) * weight;
                }
            }
        }
        let last = chunk + 1 == chunks;
        let ready = if last { length } else { stride };
        let finished: Vec<Vec<f32>> = sums
            .iter()
            .map(|sum| {
                (0..ready * CHANNELS)
                    .map(|i| sum[i] / weights[i / CHANNELS].max(1e-8))
                    .collect()
            })
            .collect();
        sink(chunk + 1, chunks, &finished)?;
        if !last {
            for sum in &mut sums {
                sum.copy_within(ready * CHANNELS.., 0);
                let keep = sum.len() - ready * CHANNELS;
                sum[keep..].fill(0.0);
            }
            weights.copy_within(ready.., 0);
            let keep = weights.len() - ready;
            weights[keep..].fill(0.0);
        }
    }
    Ok(())
}

pub struct StemFiles {
    files: Vec<BufWriter<File>>,
    paths: Vec<PathBuf>,
    frames: u64,
    bytes: Vec<u8>,
}

impl StemFiles {
    pub fn create(folder: &Path, frames: u64) -> io::Result<Self> {
        std::fs::create_dir_all(folder)?;
        let data = u32::try_from(frames * 4).map_err(io::Error::other)?;
        let mut files = Vec::new();
        let mut paths = Vec::new();
        for name in NAMES {
            let path = folder.join(format!("{name}.wav"));
            let mut file = BufWriter::new(File::create(&path)?);
            file.write_all(&header(RATE, data))?;
            files.push(file);
            paths.push(path);
        }
        Ok(Self {
            files,
            paths,
            frames: 0,
            bytes: Vec::new(),
        })
    }

    pub fn append(&mut self, stems: &[Vec<f32>]) -> io::Result<()> {
        for (file, samples) in self.files.iter_mut().zip(stems) {
            self.bytes.clear();
            for sample in samples {
                self.bytes
                    .extend_from_slice(&to_pcm(sample * HEADROOM).to_le_bytes());
            }
            file.write_all(&self.bytes)?;
        }
        self.frames += (stems.first().map_or(0, Vec::len) / CHANNELS) as u64;
        Ok(())
    }

    pub fn finish(mut self) -> io::Result<u64> {
        for (file, path) in self.files.iter_mut().zip(&self.paths) {
            file.flush()?;
            let written = file.get_ref().metadata()?.len();
            if written != HEADER_BYTES + self.frames * 4 {
                return Err(io::Error::other(format!(
                    "{} is incomplete",
                    path.display()
                )));
            }
        }
        Ok(self.frames)
    }
}

#[derive(Debug, PartialEq)]
pub struct Job {
    pub model: PathBuf,
    pub input: PathBuf,
    pub out: PathBuf,
    pub threads: usize,
    pub stop_with_parent: bool,
}

pub fn default_threads(logical: usize) -> usize {
    (logical / 2).clamp(1, 8)
}

pub fn parse(args: &[String]) -> Result<Job, String> {
    let mut model = None;
    let mut input = None;
    let mut out = None;
    let mut threads = default_threads(std::thread::available_parallelism().map_or(2, usize::from));
    let mut stop_with_parent = false;
    let mut rest = args.iter();
    while let Some(flag) = rest.next() {
        let value = rest.next().ok_or_else(|| format!("{flag} needs a value"))?;
        match flag.as_str() {
            "--model" => model = Some(PathBuf::from(value)),
            "--input" => input = Some(PathBuf::from(value)),
            "--out" => out = Some(PathBuf::from(value)),
            "--stop-with-parent" => stop_with_parent = value == "yes",
            "--threads" => {
                threads = value
                    .parse::<usize>()
                    .map_err(|_| "--threads needs a number".to_string())?
                    .clamp(1, 64);
            }
            other => return Err(format!("unknown option {other}")),
        }
    }
    Ok(Job {
        model: model.ok_or("--model is required")?,
        input: input.ok_or("--input is required")?,
        out: out.ok_or("--out is required")?,
        threads,
        stop_with_parent,
    })
}

fn exit_when_input_closes() {
    std::thread::spawn(|| {
        let _ = io::copy(&mut io::stdin().lock(), &mut io::sink());
        std::process::exit(3);
    });
}

#[cfg(windows)]
fn lower_priority() {
    use windows::Win32::System::Threading::{
        BELOW_NORMAL_PRIORITY_CLASS, GetCurrentProcess, SetPriorityClass,
    };
    unsafe {
        let _ = SetPriorityClass(GetCurrentProcess(), BELOW_NORMAL_PRIORITY_CLASS);
    }
}

#[cfg(not(windows))]
fn lower_priority() {
    unsafe extern "C" {
        fn nice(increment: i32) -> i32;
    }
    unsafe {
        nice(10);
    }
}

fn run_job(job: &Job, report: &mut dyn FnMut(Value)) -> Result<u64, String> {
    report(json!({ "stage": "reading" }));
    let path = job.input.to_string_lossy();
    let native = decode::decode_file(&path)?;
    if native.len_frames() / native.rate.max(1) as usize > MAX_SECONDS as usize {
        return Err("songs longer than an hour cannot be separated".into());
    }
    let track = decode::resample(&native, RATE);
    drop(native);
    let frames = track.len_frames();
    if frames == 0 {
        return Err("the song has no sound in it".into());
    }
    let shape = Shape {
        segment: SEGMENT,
        overlap: OVERLAP,
    };
    let total = chunk_count(frames, &shape);
    report(json!({ "stage": "preparing", "done": 0, "total": total }));
    if job.threads > 1 {
        set_default_executor(Executor::multithread(job.threads));
    }
    let unusable = |e: TractError| format!("the model could not be used: {e}");
    let mut loaded = tract_onnx::onnx()
        .model_for_path(&job.model)
        .map_err(unusable)?;
    loaded
        .set_input_fact(0, f32::fact([1, CHANNELS, SEGMENT]).into())
        .map_err(unusable)?;
    let plan = loaded
        .into_optimized()
        .and_then(IntoRunnable::into_runnable)
        .map_err(unusable)?;
    let mut files = StemFiles::create(&job.out, frames as u64)
        .map_err(|e| format!("could not write the instruments: {e}"))?;
    report(json!({ "stage": "separating", "done": 0, "total": total }));
    split(
        &track.frames,
        &shape,
        |input| {
            let tensor = Tensor::from_shape(&[1, CHANNELS, SEGMENT], &input).map_err(unusable)?;
            let result = plan.run(tvec!(tensor.into())).map_err(unusable)?;
            let view = result[0].to_plain_array_view::<f32>().map_err(unusable)?;
            Ok(view.iter().copied().collect())
        },
        |done, total, stems| {
            files
                .append(stems)
                .map_err(|e| format!("could not write the instruments: {e}"))?;
            report(json!({ "stage": "separating", "done": done, "total": total }));
            Ok(())
        },
    )?;
    files
        .finish()
        .map_err(|e| format!("could not write the instruments: {e}"))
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

    const SMALL: Shape = Shape {
        segment: 100,
        overlap: 25,
    };

    fn wave(frames: usize) -> Vec<f32> {
        (0..frames)
            .flat_map(|i| {
                let v = (i as f32 * 0.07).sin() * 0.5 + 0.05;
                [v, -v * 0.5]
            })
            .collect()
    }

    fn shares(input: Vec<f32>) -> Result<Vec<f32>, String> {
        Ok(std::iter::repeat_n(input.iter().map(|v| v / 6.0), 6)
            .flatten()
            .collect())
    }

    #[test]
    fn the_chunks_cover_the_song_without_a_wasted_one() {
        assert_eq!(chunk_count(0, &SMALL), 0);
        assert_eq!(chunk_count(1, &SMALL), 1);
        assert_eq!(chunk_count(100, &SMALL), 1);
        assert_eq!(chunk_count(101, &SMALL), 2);
        assert_eq!(chunk_count(175, &SMALL), 2);
        assert_eq!(chunk_count(176, &SMALL), 3);
    }

    #[test]
    fn the_six_parts_add_back_to_the_song_at_every_length() {
        for frames in [1usize, 60, 100, 101, 175, 176, 640, 1003] {
            let mix = wave(frames);
            let mut parts = vec![Vec::new(); 6];
            let mut seen = Vec::new();
            split(&mix, &SMALL, shares, |done, total, stems| {
                seen.push((done, total));
                for (part, stem) in parts.iter_mut().zip(stems) {
                    part.extend_from_slice(stem);
                }
                Ok(())
            })
            .unwrap();
            assert_eq!(seen.len(), chunk_count(frames, &SMALL), "{frames}");
            assert_eq!(seen.last(), Some(&(seen.len(), seen.len())));
            for part in &parts {
                assert_eq!(part.len(), mix.len(), "{frames}");
            }
            for i in 0..mix.len() {
                let sum: f32 = parts.iter().map(|p| p[i]).sum();
                assert!((sum - mix[i]).abs() < 1e-4, "{frames} at {i}: {sum} {}", mix[i]);
            }
        }
    }

    #[test]
    fn silence_stays_silent_and_a_bad_model_is_reported() {
        let mut loudest = 0.0f32;
        split(&vec![0.0; 600], &SMALL, shares, |_, _, stems| {
            loudest = stems.iter().flatten().fold(loudest, |m, v| m.max(v.abs()));
            Ok(())
        })
        .unwrap();
        assert!(loudest < 1e-6);
        let wrong = split(&wave(50), &SMALL, |_| Ok(vec![0.0; 3]), |_, _, _| Ok(()));
        assert!(wrong.unwrap_err().contains("wrong amount"));
    }

    #[test]
    fn stem_files_are_valid_wav_with_headroom() {
        let folder = std::env::temp_dir().join(format!("pm-stems-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&folder);
        let mut files = StemFiles::create(&folder, 3).unwrap();
        let stems: Vec<Vec<f32>> = (0..6).map(|_| vec![1.6, -1.6, 0.5, 0.5, 0.0, 0.0]).collect();
        files.append(&stems).unwrap();
        assert_eq!(files.finish().unwrap(), 3);
        for name in NAMES {
            let path = folder.join(format!("{name}.wav"));
            let track = decode::decode_file(&path.to_string_lossy()).unwrap();
            assert_eq!((track.rate, track.len_frames()), (RATE, 3), "{name}");
            assert!((track.frames[0] - 0.8).abs() < 1e-3);
            assert!((track.frames[2] - 0.25).abs() < 1e-3);
        }
        std::fs::remove_dir_all(folder).unwrap();
    }

    #[test]
    fn options_are_checked() {
        let words = |text: &str| text.split(' ').map(String::from).collect::<Vec<_>>();
        let job = parse(&words("--model m.onnx --input s.mp3 --out d --threads 3")).unwrap();
        assert_eq!(job.threads, 3);
        assert_eq!(job.input, PathBuf::from("s.mp3"));
        assert!(parse(&words("--model m --input s")).is_err());
        assert!(parse(&words("--model")).is_err());
        assert!(parse(&words("--wat 1")).is_err());
        assert_eq!(default_threads(1), 1);
        assert_eq!(default_threads(12), 6);
        assert_eq!(default_threads(64), 8);
    }
}
