use std::fs::File;
use std::io::{self, BufWriter, Seek, SeekFrom, Write};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::Sender;
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

use serde_json::json;

use crate::protocol::event_frame;
use crate::ring::FrameRing;

pub const SECONDS_BUFFERED: usize = 5;
const CHANNELS: usize = 2;
const BYTES_PER_FRAME: u64 = 4;
pub const HEADER_BYTES: u64 = 44;
const MAX_DATA_BYTES: u64 = 3_900_000_000;
const POLL: Duration = Duration::from_millis(40);
const REPORT_EVERY: Duration = Duration::from_millis(250);
const PATCH_EVERY: Duration = Duration::from_secs(1);

#[derive(Debug, Clone, PartialEq)]
pub struct Summary {
    pub path: String,
    pub frames: u64,
    pub rate: u32,
    pub dropped: u64,
    pub error: String,
}

impl Summary {
    pub fn seconds(&self) -> f64 {
        self.frames as f64 / f64::from(self.rate.max(1))
    }

    pub fn json(&self, recording: bool) -> serde_json::Value {
        json!({
            "recording": recording,
            "path": self.path,
            "frames": self.frames,
            "seconds": self.seconds(),
            "dropped": self.dropped,
            "error": self.error,
        })
    }
}

pub fn header(rate: u32, data_bytes: u32) -> [u8; HEADER_BYTES as usize] {
    let mut out = [0u8; HEADER_BYTES as usize];
    let byte_rate = rate * BYTES_PER_FRAME as u32;
    out[0..4].copy_from_slice(b"RIFF");
    out[4..8].copy_from_slice(&(data_bytes + HEADER_BYTES as u32 - 8).to_le_bytes());
    out[8..16].copy_from_slice(b"WAVEfmt ");
    out[16..20].copy_from_slice(&16u32.to_le_bytes());
    out[20..22].copy_from_slice(&1u16.to_le_bytes());
    out[22..24].copy_from_slice(&(CHANNELS as u16).to_le_bytes());
    out[24..28].copy_from_slice(&rate.to_le_bytes());
    out[28..32].copy_from_slice(&byte_rate.to_le_bytes());
    out[32..34].copy_from_slice(&(BYTES_PER_FRAME as u16).to_le_bytes());
    out[34..36].copy_from_slice(&16u16.to_le_bytes());
    out[36..40].copy_from_slice(b"data");
    out[40..44].copy_from_slice(&data_bytes.to_le_bytes());
    out
}

pub fn to_pcm(value: f32) -> i16 {
    if value.is_finite() {
        (value.clamp(-1.0, 1.0) * f32::from(i16::MAX)).round() as i16
    } else {
        0
    }
}

struct Writer {
    file: BufWriter<File>,
    rate: u32,
    data_bytes: u64,
    bytes: Vec<u8>,
}

impl Writer {
    fn create(path: &Path, rate: u32) -> io::Result<Self> {
        let mut file = BufWriter::new(File::create_new(path)?);
        file.write_all(&header(rate, 0))?;
        Ok(Self {
            file,
            rate,
            data_bytes: 0,
            bytes: Vec::new(),
        })
    }

    fn frames(&self) -> u64 {
        self.data_bytes / BYTES_PER_FRAME
    }

    fn append(&mut self, samples: &[f32]) -> io::Result<bool> {
        let room = ((MAX_DATA_BYTES - self.data_bytes) / 2) as usize;
        let take = samples.len().min(room);
        self.bytes.clear();
        for sample in &samples[..take] {
            self.bytes.extend_from_slice(&to_pcm(*sample).to_le_bytes());
        }
        self.file.write_all(&self.bytes)?;
        self.data_bytes += self.bytes.len() as u64;
        Ok(take == samples.len())
    }

    fn patch(&mut self) -> io::Result<()> {
        self.file.flush()?;
        let file = self.file.get_mut();
        file.seek(SeekFrom::Start(0))?;
        file.write_all(&header(self.rate, self.data_bytes as u32))?;
        file.seek(SeekFrom::Start(HEADER_BYTES + self.data_bytes))?;
        file.flush()
    }
}

pub struct Recording {
    stop: Arc<AtomicBool>,
    frames: Arc<AtomicU64>,
    worker: Option<JoinHandle<Summary>>,
    path: PathBuf,
    events: Sender<String>,
}

impl Recording {
    pub fn start(
        ring: Arc<FrameRing>,
        rate: u32,
        path: PathBuf,
        events: Sender<String>,
    ) -> io::Result<Self> {
        let mut writer = Writer::create(&path, rate)?;
        let stop = Arc::new(AtomicBool::new(false));
        let frames = Arc::new(AtomicU64::new(0));
        let dropped_before = ring.overruns();
        ring.open();
        let worker = {
            let stop = Arc::clone(&stop);
            let frames = Arc::clone(&frames);
            let events = events.clone();
            let shown = path.to_string_lossy().into_owned();
            thread::spawn(move || {
                let mut samples = Vec::new();
                let mut reported = Instant::now();
                let mut patched = Instant::now();
                let mut summary = Summary {
                    path: shown,
                    frames: 0,
                    rate,
                    dropped: 0,
                    error: String::new(),
                };
                loop {
                    let ending = stop.load(Ordering::Acquire);
                    if ending {
                        ring.close();
                    }
                    samples.clear();
                    ring.drain(&mut samples);
                    match writer.append(&samples) {
                        Ok(true) => {}
                        Ok(false) => {
                            summary.error = "the recording reached its largest size".into();
                        }
                        Err(error) => summary.error = error.to_string(),
                    }
                    summary.frames = writer.frames();
                    summary.dropped = ring.overruns() - dropped_before;
                    frames.store(summary.frames, Ordering::Relaxed);
                    if ending || !summary.error.is_empty() {
                        break;
                    }
                    if patched.elapsed() >= PATCH_EVERY {
                        patched = Instant::now();
                        if let Err(error) = writer.patch() {
                            summary.error = error.to_string();
                            break;
                        }
                    }
                    if reported.elapsed() >= REPORT_EVERY {
                        reported = Instant::now();
                        let _ = events.send(event_frame("recording", summary.json(true)));
                    }
                    thread::sleep(POLL);
                }
                ring.close();
                if let Err(error) = writer.patch()
                    && summary.error.is_empty()
                {
                    summary.error = error.to_string();
                }
                if !summary.error.is_empty() {
                    let _ = events.send(event_frame("recording", summary.json(false)));
                }
                summary
            })
        };
        Ok(Self {
            stop,
            frames,
            worker: Some(worker),
            path,
            events,
        })
    }

    pub fn running(&self) -> bool {
        self.worker.as_ref().is_some_and(|w| !w.is_finished())
    }

    fn join(&mut self) -> Option<Summary> {
        let worker = self.worker.take()?;
        self.stop.store(true, Ordering::Release);
        Some(worker.join().unwrap_or_else(|_| Summary {
            path: self.path.to_string_lossy().into_owned(),
            frames: self.frames.load(Ordering::Relaxed),
            rate: 1,
            dropped: 0,
            error: "the recording stopped unexpectedly".into(),
        }))
    }

    pub fn finish(mut self) -> Option<Summary> {
        self.join()
    }
}

impl Drop for Recording {
    fn drop(&mut self) {
        if let Some(summary) = self.join() {
            let _ = self
                .events
                .send(event_frame("recording", summary.json(false)));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc;

    fn scratch(name: &str) -> PathBuf {
        let path = std::env::temp_dir().join(format!("pm-tape-{}-{name}.wav", std::process::id()));
        let _ = std::fs::remove_file(&path);
        path
    }

    fn read_u32(bytes: &[u8], at: usize) -> u32 {
        u32::from_le_bytes([bytes[at], bytes[at + 1], bytes[at + 2], bytes[at + 3]])
    }

    fn sample(bytes: &[u8], index: usize) -> i16 {
        let at = HEADER_BYTES as usize + index * 2;
        i16::from_le_bytes([bytes[at], bytes[at + 1]])
    }

    #[test]
    fn what_goes_into_the_ring_comes_out_as_a_wav_file() {
        let ring = Arc::new(FrameRing::gated(2, 48000));
        let path = scratch("plain");
        let (tx, _rx) = mpsc::channel();
        ring.push(&[0.9, 0.9]);
        let recording = Recording::start(Arc::clone(&ring), 48000, path.clone(), tx).unwrap();
        for _ in 0..100 {
            ring.push(&[0.5, -0.5].repeat(240));
        }
        let summary = recording.finish().unwrap();
        assert_eq!(summary.frames, 24000);
        assert_eq!(summary.dropped, 0);
        assert!(summary.error.is_empty());
        assert!((summary.seconds() - 0.5).abs() < 1e-9);
        let bytes = std::fs::read(&path).unwrap();
        assert_eq!(&bytes[..4], b"RIFF");
        assert_eq!(read_u32(&bytes, 4) as usize, bytes.len() - 8);
        assert_eq!(read_u32(&bytes, 24), 48000);
        assert_eq!(read_u32(&bytes, 40), 96000);
        assert_eq!(sample(&bytes, 0), 16384);
        assert_eq!(sample(&bytes, 1), -16384);
        ring.push(&[0.5, 0.5]);
        assert_eq!(ring.fill(), 0);
        let _ = std::fs::remove_file(path);
    }

    #[test]
    fn loud_and_broken_samples_are_kept_inside_the_range() {
        assert_eq!(to_pcm(4.0), i16::MAX);
        assert_eq!(to_pcm(-4.0), -i16::MAX);
        assert_eq!(to_pcm(f32::NAN), 0);
    }

    #[test]
    fn dropping_a_recording_finishes_the_file_and_says_so() {
        let ring = Arc::new(FrameRing::gated(2, 48000));
        let path = scratch("dropped");
        let (tx, rx) = mpsc::channel();
        let recording = Recording::start(Arc::clone(&ring), 44100, path.clone(), tx).unwrap();
        ring.push(&[0.25; 882]);
        assert!(recording.running());
        drop(recording);
        let last = rx.try_iter().last().unwrap();
        assert!(last.contains("\"recording\":false"), "{last}");
        assert!(last.contains("\"frames\":441"), "{last}");
        let bytes = std::fs::read(&path).unwrap();
        assert_eq!(read_u32(&bytes, 40), 1764);
        let _ = std::fs::remove_file(path);
    }

    #[test]
    fn an_existing_file_is_never_overwritten() {
        let path = scratch("taken");
        std::fs::write(&path, b"keep me").unwrap();
        let (tx, _rx) = mpsc::channel();
        let ring = Arc::new(FrameRing::gated(2, 1024));
        assert!(Recording::start(ring, 48000, path.clone(), tx).is_err());
        assert_eq!(std::fs::read(&path).unwrap(), b"keep me");
        let _ = std::fs::remove_file(path);
    }

    #[test]
    fn a_header_is_patched_while_recording_so_a_stopped_engine_leaves_a_playable_file() {
        let ring = Arc::new(FrameRing::gated(2, 48000));
        let path = scratch("patched");
        let (tx, _rx) = mpsc::channel();
        let recording = Recording::start(Arc::clone(&ring), 48000, path.clone(), tx).unwrap();
        ring.push(&[0.1; 960]);
        let deadline = Instant::now() + Duration::from_secs(5);
        while Instant::now() < deadline {
            if std::fs::read(&path).is_ok_and(|b| b.len() >= 44 && read_u32(&b, 40) == 1920) {
                break;
            }
            thread::sleep(Duration::from_millis(100));
        }
        assert_eq!(read_u32(&std::fs::read(&path).unwrap(), 40), 1920);
        drop(recording);
        let _ = std::fs::remove_file(path);
    }
}
