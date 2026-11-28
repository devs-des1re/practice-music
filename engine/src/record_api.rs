use std::path::PathBuf;
use std::sync::Arc;

use serde_json::{Value, json};

use crate::protocol::{ProtoError, Session};
use crate::tape::Recording;

fn failed(code: &'static str, message: impl Into<String>) -> ProtoError {
    ProtoError::new(code, message)
}

fn wav_path(params: &Value) -> Result<PathBuf, ProtoError> {
    let path = PathBuf::from(
        params
            .get("path")
            .and_then(Value::as_str)
            .unwrap_or_default(),
    );
    let wav = path
        .extension()
        .is_some_and(|e| e.eq_ignore_ascii_case("wav"));
    if !path.is_absolute() || !wav {
        return Err(failed("bad_request", "a recording needs a full path to a .wav file"));
    }
    Ok(path)
}

pub fn start(session: &mut Session, params: &Value) -> Result<Value, ProtoError> {
    let path = wav_path(params)?;
    let events = session
        .events
        .clone()
        .ok_or_else(|| failed("record_error", "the engine cannot report on a recording"))?;
    let audio = session
        .audio
        .as_mut()
        .ok_or_else(|| failed("audio_not_started", "start audio before recording"))?;
    if audio.recording.as_ref().is_some_and(Recording::running) {
        return Err(failed("already_recording", "a recording is already running"));
    }
    audio.recording = None;
    let rate = audio.shared.rate;
    let recording = Recording::start(Arc::clone(&audio.shared.tape), rate, path.clone(), events)
        .map_err(|e| failed("record_error", format!("could not create the recording: {e}")))?;
    audio.recording = Some(recording);
    Ok(json!({ "path": path.to_string_lossy(), "sampleRate": rate }))
}

pub fn stop(session: &mut Session) -> Result<Value, ProtoError> {
    session
        .audio
        .as_mut()
        .and_then(|audio| audio.recording.take())
        .and_then(Recording::finish)
        .map(|summary| summary.json(false))
        .ok_or_else(|| failed("not_recording", "nothing is being recorded"))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_a_full_wav_path_is_accepted() {
        let good = std::env::temp_dir().join("take.WAV");
        assert!(wav_path(&json!({ "path": good.to_string_lossy() })).is_ok());
        for bad in ["", "take.wav", "C:\\x\\take.exe", "/tmp/take"] {
            assert!(wav_path(&json!({ "path": bad })).is_err(), "{bad}");
        }
    }

    #[test]
    fn recording_needs_running_audio() {
        let (tx, _rx) = std::sync::mpsc::channel();
        let mut session = Session::with_events(tx);
        let path = std::env::temp_dir().join("never.wav");
        let refused = start(&mut session, &json!({ "path": path.to_string_lossy() }));
        assert_eq!(refused.unwrap_err().code, "audio_not_started");
        assert_eq!(stop(&mut session).unwrap_err().code, "not_recording");
    }
}
