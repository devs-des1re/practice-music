use std::path::{Path, PathBuf};
use std::sync::{Arc, mpsc};
use std::thread;

use serde_json::{Value, json};

use crate::decode;
use crate::guide::Grid;
use crate::player::{Command, Scheduled};
use crate::parts::{self, MAX_PARTS, RATE, part_path};
use crate::protocol::{ProtoError, Session, event_frame};
use crate::stem_mix::{self, Setting, Stems};
use crate::tempo;

pub struct Loaded {
    pub path: String,
    pub track: Arc<Vec<f32>>,
    pub rate: u32,
}

fn not_started() -> ProtoError {
    ProtoError::new("audio_not_started", "start audio before using the player")
}

fn no_track() -> ProtoError {
    ProtoError::new("no_track", "load a song first")
}

fn ms_to_frames(ms: f64, rate: u32) -> usize {
    (ms.max(0.0) * f64::from(rate) / 1000.0).round() as usize
}

pub fn load(session: &mut Session, params: &Value) -> Result<Value, ProtoError> {
    let handle = session.audio.as_ref().ok_or_else(not_started)?;
    let tx = handle.shared.player_tx.clone();
    let rate = handle.shared.rate;
    let path = params
        .get("path")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string();
    if path.is_empty() {
        return Err(ProtoError::new("bad_params", "path is required"));
    }
    let native = decode::decode_file(&path).map_err(|m| ProtoError::new("decode_error", m))?;
    let track = decode::resample(&native, rate);
    let peaks = decode::peaks(&track.frames, 2400);
    let frames = track.len_frames();
    let arc = Arc::new(track.frames);
    session.stems.renew();
    tx.send(Command::Load(Arc::clone(&arc)))
        .map_err(|_| not_started())?;
    session.loaded = Some(Loaded {
        path: path.clone(),
        track: arc,
        rate,
    });
    Ok(json!({
        "path": path,
        "rate": rate,
        "frames": frames,
        "durationMs": frames as f64 * 1000.0 / f64::from(rate),
        "peaks": peaks,
    }))
}

fn text_param(params: &Value, key: &str) -> String {
    params
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string()
}

fn part_names(params: &Value) -> Result<Vec<String>, ProtoError> {
    let names: Vec<String> = params
        .get("parts")
        .and_then(Value::as_array)
        .map(|list| {
            list.iter()
                .filter_map(|v| v.as_str().map(String::from))
                .collect()
        })
        .unwrap_or_default();
    stem_mix::check_names(&names).map_err(|m| ProtoError::new("bad_params", m))?;
    Ok(names)
}

fn engine_frames(folder: &Path, names: &[String], rate: u32, expected: usize) -> Result<usize, String> {
    let found = parts::frames_in(&part_path(folder, &names[0]))
        .map_err(|e| format!("the instruments could not be read: {e}"))?;
    let frames = (found as f64 * f64::from(rate) / f64::from(RATE)).floor() as usize;
    fits(frames, expected, rate)?;
    Ok(frames)
}

fn fits(frames: usize, expected: usize, rate: u32) -> Result<(), String> {
    if frames.abs_diff(expected) > rate as usize {
        return Err("the instruments are not the same length as the song".into());
    }
    Ok(())
}

pub fn stems(session: &mut Session, params: &Value) -> Result<Value, ProtoError> {
    let handle = session.audio.as_ref().ok_or_else(not_started)?;
    let tx = handle.shared.player_tx.clone();
    let rate = handle.shared.rate;
    let (folder, path) = (text_param(params, "folder"), text_param(params, "path"));
    let loaded = session.loaded.as_ref().ok_or_else(no_track)?;
    if loaded.path != path {
        return Err(ProtoError::new("song_changed", "another song is loaded now"));
    }
    let expected = loaded.track.len() / 2;
    let keeper = session.stems.clone();
    let ticket = keeper.renew();
    if folder.is_empty() {
        keeper.deliver(ticket, None, |next| tx.send(Command::Stems(next)).is_ok());
        return Ok(json!({ "loading": false }));
    }
    let names = part_names(params)?;
    let events = session.events.clone().ok_or_else(not_started)?;
    let report = move |active: bool, error: &str| {
        let data = json!({ "path": path, "active": active, "error": error });
        let _ = events.send(event_frame("stems", data));
    };
    if params.get("partial").and_then(Value::as_bool) == Some(true) {
        let blank = engine_frames(Path::new(&folder), &names, rate, expected)
            .and_then(|frames| Stems::blank(names, frames));
        match blank {
            Ok(found) => {
                if keeper.deliver(ticket, Some(Arc::new(found)), |next| {
                    tx.send(Command::Stems(next)).is_ok()
                }) {
                    report(true, "");
                }
            }
            Err(message) => report(false, &message),
        }
        return Ok(json!({ "loading": false }));
    }
    thread::spawn(move || {
        let outcome = Stems::load(Path::new(&folder), &names, rate)
            .and_then(|found| fits(found.frames(), expected, rate).map(|()| found));
        match outcome {
            Ok(found) => {
                if keeper.deliver(ticket, Some(Arc::new(found)), |next| {
                    tx.send(Command::Stems(next)).is_ok()
                }) {
                    report(true, "");
                }
            }
            Err(message) => report(false, &message),
        }
    });
    Ok(json!({ "loading": true }))
}

pub fn stems_ready(session: &mut Session, params: &Value) -> Result<Value, ProtoError> {
    let handle = session.audio.as_ref().ok_or_else(not_started)?;
    let rate = handle.shared.rate;
    let (folder, path) = (text_param(params, "folder"), text_param(params, "path"));
    let loaded = session.loaded.as_ref().ok_or_else(no_track)?;
    if loaded.path != path {
        return Err(ProtoError::new("song_changed", "another song is loaded now"));
    }
    let ranges: Vec<(usize, usize)> = params
        .get("ranges")
        .and_then(Value::as_array)
        .map(|list| {
            list.iter()
                .filter_map(|pair| {
                    let start = pair.get(0)?.as_u64()?;
                    let end = pair.get(1)?.as_u64()?;
                    Some((start as usize, end as usize))
                })
                .collect()
        })
        .unwrap_or_default();
    let Some(current) = session.stems.current() else {
        return Ok(json!({ "taken": false }));
    };
    session.stem_ranges.send(RangeJob {
        stems: current,
        folder: folder.into(),
        rate,
        ranges,
    });
    Ok(json!({ "taken": true }))
}

pub struct RangeJob {
    stems: Arc<Stems>,
    folder: PathBuf,
    rate: u32,
    ranges: Vec<(usize, usize)>,
}

#[derive(Default)]
pub struct RangeLoader {
    queue: Option<mpsc::Sender<RangeJob>>,
}

impl RangeLoader {
    pub fn send(&mut self, job: RangeJob) {
        let queue = self.queue.get_or_insert_with(|| {
            let (tx, rx) = mpsc::channel::<RangeJob>();
            thread::spawn(move || {
                for job in rx {
                    for (start, end) in job.ranges {
                        if let Err(message) = job.stems.load_range(&job.folder, job.rate, start, end) {
                            eprintln!("a finished section was not loaded: {message}");
                        }
                    }
                }
            });
            tx
        });
        let _ = queue.send(job);
    }
}

fn stem_settings(list: &[Value]) -> Result<Vec<Setting>, ProtoError> {
    if list.len() > MAX_PARTS {
        return Err(ProtoError::new("bad_params", "there are too many instrument settings"));
    }
    Ok(list
        .iter()
        .map(|entry| {
            let flag = |key: &str| entry.get(key).and_then(Value::as_bool).unwrap_or(false);
            Setting {
                db: entry
                    .get("db")
                    .and_then(Value::as_f64)
                    .unwrap_or(0.0)
                    .clamp(-60.0, 12.0) as f32,
                mute: flag("mute"),
                solo: flag("solo"),
            }
        })
        .collect())
}

pub fn analyze(session: &Session) -> Result<Value, ProtoError> {
    let loaded = session.loaded.as_ref().ok_or_else(no_track)?;
    match tempo::detect(&loaded.track, loaded.rate) {
        Some(grid) => Ok(json!({
            "found": true,
            "bpm": grid.bpm,
            "offsetMs": grid.offset_ms,
            "beatsPerBar": grid.beats_per_bar,
            "downbeat": grid.downbeat,
            "confidence": grid.confidence,
        })),
        None => Ok(json!({ "found": false })),
    }
}

pub fn control(session: &Session, params: &Value) -> Result<Value, ProtoError> {
    let handle = session.audio.as_ref().ok_or_else(not_started)?;
    let tx = &handle.shared.player_tx;
    let rate = handle.shared.rate;
    let at = params
        .get("atMs")
        .and_then(Value::as_f64)
        .map(|ms| ms_to_frames(ms, rate));
    let send = |c: Command| {
        let c = match (at, Scheduled::from_command(&c)) {
            (Some(frame), Some(what)) => Command::At { frame, what },
            _ => c,
        };
        tx.send(c).map_err(|_| not_started())
    };
    if let Some(list) = params.get("stems").and_then(Value::as_array) {
        send(Command::StemGains(stem_mix::gains(&stem_settings(list)?)))?;
    }
    if let Some(v) = params.get("speed").and_then(Value::as_f64) {
        send(Command::Speed(v))?;
    }
    if let Some(v) = params.get("pitch").and_then(Value::as_f64) {
        send(Command::Pitch(v))?;
    }
    if let Some(v) = params.get("volume").and_then(Value::as_f64) {
        send(Command::Volume(v as f32))?;
    }
    if let Some(l) = params.get("loop") {
        let start = ms_to_frames(
            l.get("startMs").and_then(Value::as_f64).unwrap_or(0.0),
            rate,
        );
        let end = ms_to_frames(l.get("endMs").and_then(Value::as_f64).unwrap_or(0.0), rate);
        let enabled = l.get("enabled").and_then(Value::as_bool).unwrap_or(false);
        send(Command::Loop {
            start,
            end,
            enabled,
        })?;
    }
    if let Some(c) = params.get("countIn") {
        let beats = c.get("beats").and_then(Value::as_u64).unwrap_or(0) as u32;
        let spacing = ms_to_frames(
            c.get("spacingMs").and_then(Value::as_f64).unwrap_or(0.0),
            rate,
        );
        send(Command::CountIn { beats, spacing })?;
    }
    if let Some(g) = params.get("guide") {
        let number = |key: &str| g.get(key).and_then(Value::as_f64).unwrap_or(0.0);
        let bpm = number("bpm");
        let enabled = g.get("enabled").and_then(Value::as_bool).unwrap_or(false) && bpm > 0.0;
        send(Command::Guide(enabled.then(|| Grid {
            frames_per_beat: f64::from(rate) * 60.0 / bpm,
            offset: number("offsetMs") * f64::from(rate) / 1000.0,
            beats_per_bar: number("beatsPerBar").clamp(1.0, 32.0) as u32,
            downbeat: number("downbeat") as i64,
        })))?;
    }
    if let Some(ms) = params.get("seekMs").and_then(Value::as_f64) {
        send(Command::Seek(ms_to_frames(ms, rate)))?;
    }
    match params.get("action").and_then(Value::as_str) {
        Some("play") => send(Command::Play)?,
        Some("pause") => send(Command::Pause)?,
        Some(other) => {
            return Err(ProtoError::new(
                "bad_params",
                format!("unknown action {other}"),
            ));
        }
        None => {}
    }
    Ok(json!({ "ok": true }))
}

pub fn status(session: &Session) -> Value {
    match &session.audio {
        Some(handle) => {
            let (pos, playing, loops) = handle.shared.player_state();
            let rate = f64::from(handle.shared.rate);
            json!({
                "loaded": session.loaded.as_ref().map(|l| l.path.clone()),
                "positionMs": pos * 1000.0 / rate,
                "playing": playing,
                "loops": loops,
            })
        }
        None => json!({ "loaded": null, "positionMs": 0.0, "playing": false, "loops": 0 }),
    }
}
