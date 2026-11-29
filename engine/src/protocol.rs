use serde::Deserialize;
use serde_json::{Value, json};

use std::sync::Arc;
use std::sync::mpsc::Sender;

use crate::audio::{self, AudioHandle};
use crate::devices;
use crate::drum_api;
use crate::drum_loader;
use crate::drums;
use crate::loopback;
use crate::metronome_api;
use crate::midi;
use crate::midi_api;
use crate::mixer_api;
use crate::player_api::{self, Loaded};
use crate::record_api;

pub const PROTOCOL_VERSION: u32 = 1;

pub const ENGINE_NAME: &str = "pm-engine";

pub fn engine_version() -> &'static str {
    release_version(option_env!("PM_VERSION"), env!("CARGO_PKG_VERSION"))
}

fn release_version(tag: Option<&'static str>, written: &'static str) -> &'static str {
    match tag.map(|t| t.trim().trim_start_matches('v')) {
        Some(version) if !version.is_empty() => version,
        _ => written,
    }
}

#[derive(Debug, Deserialize)]
pub struct Request {
    pub v: u32,
    pub id: u64,
    pub method: String,
    #[serde(default)]
    pub params: Value,
}

#[derive(Debug, PartialEq)]
pub struct ProtoError {
    pub code: &'static str,
    pub message: String,
}

impl ProtoError {
    pub fn new(code: &'static str, message: impl Into<String>) -> Self {
        Self {
            code,
            message: message.into(),
        }
    }
}

#[derive(Debug, PartialEq)]
pub struct Outcome {
    pub frame: String,
    pub shutdown: bool,
}

#[derive(Default)]
pub struct Session {
    pub greeted: bool,
    pub audio: Option<AudioHandle>,
    pub loaded: Option<Loaded>,
    pub stems: crate::stem_mix::Keeper,
    pub stem_ranges: crate::player_api::RangeLoader,
    pub events: Option<Sender<String>>,
    pub midi: Option<midi::Link>,
    pub drums: Arc<drums::Hub>,
    pub loader: drum_loader::Loader,
}

impl Session {
    pub fn with_events(events: Sender<String>) -> Self {
        Self {
            greeted: false,
            audio: None,
            loaded: None,
            stems: Default::default(),
            stem_ranges: Default::default(),
            events: Some(events),
            midi: None,
            drums: Arc::default(),
            loader: drum_loader::Loader::default(),
        }
    }
}

pub fn ok_frame(id: u64, result: Value) -> String {
    json!({ "v": PROTOCOL_VERSION, "id": id, "ok": true, "result": result }).to_string()
}

pub fn err_frame(id: u64, error: &ProtoError) -> String {
    json!({
        "v": PROTOCOL_VERSION,
        "id": id,
        "ok": false,
        "error": { "code": error.code, "message": error.message },
    })
    .to_string()
}

pub fn event_frame(name: &str, data: Value) -> String {
    json!({ "v": PROTOCOL_VERSION, "event": name, "data": data }).to_string()
}

pub fn handle_line(session: &mut Session, line: &str, recv_us: u64) -> Option<Outcome> {
    let line = line.trim();
    if line.is_empty() {
        return None;
    }
    let request: Request = match serde_json::from_str(line) {
        Ok(request) => request,
        Err(error) => {
            let id = serde_json::from_str::<Value>(line)
                .ok()
                .and_then(|value| value.get("id").and_then(Value::as_u64))
                .unwrap_or(0);
            return Some(Outcome {
                frame: err_frame(id, &ProtoError::new("bad_request", error.to_string())),
                shutdown: false,
            });
        }
    };
    if request.v != PROTOCOL_VERSION {
        return Some(Outcome {
            frame: err_frame(
                request.id,
                &ProtoError::new(
                    "unsupported_version",
                    format!(
                        "engine speaks protocol {PROTOCOL_VERSION}, request used {}",
                        request.v
                    ),
                ),
            ),
            shutdown: false,
        });
    }
    let shutdown = request.method == "shutdown";
    let frame = match dispatch(session, &request, recv_us) {
        Ok(result) => ok_frame(request.id, result),
        Err(error) => err_frame(request.id, &error),
    };
    Some(Outcome { frame, shutdown })
}

fn dispatch(session: &mut Session, request: &Request, recv_us: u64) -> Result<Value, ProtoError> {
    match request.method.as_str() {
        "hello" => {
            if let Some(wanted) = request.params.get("protocol").and_then(Value::as_u64)
                && wanted != u64::from(PROTOCOL_VERSION)
            {
                return Err(ProtoError::new(
                    "unsupported_version",
                    format!("host wants protocol {wanted}, engine speaks {PROTOCOL_VERSION}"),
                ));
            }
            session.greeted = true;
            Ok(json!({
                "protocol": PROTOCOL_VERSION,
                "engine": ENGINE_NAME,
                "version": engine_version(),
                "os": std::env::consts::OS,
                "arch": std::env::consts::ARCH,
                "pid": std::process::id(),
                "features": features(),
            }))
        }
        "ping" => Ok(json!({ "pong": true, "nowUs": audio::now_us() })),
        "list_devices" => require_greeted(session).and_then(|_| devices::list()),
        "audio_start" => {
            require_greeted(session).and_then(|_| audio_start(session, &request.params))
        }
        "audio_stop" => require_greeted(session).map(|_| {
            session.drums.detach();
            session.audio = None;
            session.loaded = None;
            json!({ "stopped": true })
        }),
        "audio_status" => require_greeted(session).map(|_| match &session.audio {
            Some(handle) => handle.status(),
            None => json!({ "running": false }),
        }),
        "click" => require_greeted(session).and_then(|_| {
            let handle = running_audio(session)?;
            let id = handle.shared.trigger(recv_us);
            Ok(json!({ "id": id, "engineRecvUs": recv_us }))
        }),
        "loopback_measure" => require_greeted(session).and_then(|_| {
            let handle = running_audio(session)?;
            loopback::measure(
                handle,
                &loopback::Probe {
                    input_device: text(&request.params, "inputDevice"),
                    host: text(&request.params, "host"),
                    count: request
                        .params
                        .get("count")
                        .and_then(Value::as_u64)
                        .unwrap_or(8)
                        .clamp(1, 20) as usize,
                    volume: request
                        .params
                        .get("volume")
                        .and_then(Value::as_f64)
                        .unwrap_or(0.8)
                        .clamp(0.0, 1.0) as f32,
                },
            )
        }),
        "wasapi_probe" => require_greeted(session).map(|_| wasapi_probe(&request.params)),
        "player_load" => {
            require_greeted(session).and_then(|_| player_api::load(session, &request.params))
        }
        "player_stems_ready" => {
            require_greeted(session).and_then(|_| player_api::stems_ready(session, &request.params))
        }
        "player_stems" => {
            require_greeted(session).and_then(|_| player_api::stems(session, &request.params))
        }
        "player_analyze" => require_greeted(session).and_then(|_| player_api::analyze(session)),
        "player_control" => {
            require_greeted(session).and_then(|_| player_api::control(session, &request.params))
        }
        "player_status" => require_greeted(session).map(|_| player_api::status(session)),
        "metronome_set" => require_greeted(session).and_then(|_| {
            let handle = running_audio(session)?;
            metronome_api::set(&handle.shared, &request.params)
        }),
        "metronome_sound" => require_greeted(session).and_then(|_| {
            let handle = running_audio(session)?;
            metronome_api::load_sound(&handle.shared, &request.params)
        }),
        "mixer_set" => require_greeted(session).and_then(|_| {
            let handle = running_audio(session)?;
            mixer_api::apply(&handle.shared.params, &request.params)?;
            Ok(mixer_api::state(&handle.shared.params))
        }),
        "mixer_get" => require_greeted(session).and_then(|_| {
            let handle = running_audio(session)?;
            Ok(mixer_api::state(&handle.shared.params))
        }),
        "meters_reset" => require_greeted(session).and_then(|_| {
            let handle = running_audio(session)?;
            handle.shared.meters.reset_clips();
            Ok(json!({ "ok": true }))
        }),
        "record_start" => {
            require_greeted(session).and_then(|_| record_api::start(session, &request.params))
        }
        "record_stop" => require_greeted(session).and_then(|_| record_api::stop(session)),
        "midi_ports" => require_greeted(session).and_then(|_| midi_api::ports(session)),
        "timeline" => require_greeted(session)
            .map(|_| session.drums.time_at(std::time::Instant::now())),
        "midi_open" => {
            require_greeted(session).and_then(|_| midi_api::open(session, &request.params))
        }
        "drums_config" => {
            require_greeted(session).and_then(|_| drum_api::configure(session, &request.params))
        }
        "drums_load" => {
            require_greeted(session).and_then(|_| drum_api::load(session, &request.params))
        }
        "drums_trigger" => {
            require_greeted(session).and_then(|_| drum_api::trigger(session, &request.params))
        }
        "shutdown" => Ok(json!({ "bye": true })),
        other => Err(ProtoError::new(
            "unknown_method",
            format!("unknown method {other}"),
        )),
    }
}

#[cfg(windows)]
fn wasapi_probe(params: &Value) -> Value {
    let rate = params
        .get("sampleRate")
        .and_then(Value::as_u64)
        .unwrap_or(0) as u32;
    json!({ "devices": crate::wasapi_backend::probe(rate) })
}

#[cfg(not(windows))]
fn wasapi_probe(_params: &Value) -> Value {
    json!({ "devices": [] })
}

fn running_audio(session: &Session) -> Result<&AudioHandle, ProtoError> {
    session
        .audio
        .as_ref()
        .ok_or_else(|| ProtoError::new("audio_not_started", "start audio before using the click"))
}

fn text(params: &Value, key: &str) -> String {
    params
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string()
}

fn audio_start(session: &mut Session, params: &Value) -> Result<Value, ProtoError> {
    let events = session
        .events
        .clone()
        .ok_or_else(|| ProtoError::new("audio_unavailable", "this session has no event channel"))?;
    session.drums.detach();
    session.audio = None;
    session.loaded = None;
    let handle = audio::start(
        &audio::Params {
            host: text(params, "host"),
            output_device: text(params, "outputDevice"),
            monitor_device: text(params, "monitorDevice"),
            input_device: text(params, "inputDevice"),
            sample_rate: params
                .get("sampleRate")
                .and_then(Value::as_u64)
                .unwrap_or(0) as u32,
            buffer_frames: params
                .get("bufferFrames")
                .and_then(Value::as_u64)
                .unwrap_or(0) as u32,
            mode: text(params, "mode"),
        },
        events,
    )?;
    let info = handle.info.clone();
    session
        .drums
        .attach(handle.shared.drum_tx.clone(), handle.shared.rate);
    session.drums.follow(Arc::clone(&handle.shared.timeline));
    session.audio = Some(handle);
    Ok(info)
}

fn require_greeted(session: &Session) -> Result<(), ProtoError> {
    if session.greeted {
        Ok(())
    } else {
        Err(ProtoError::new(
            "not_greeted",
            "send hello before any other request",
        ))
    }
}

fn features() -> Vec<&'static str> {
    let mut list = Vec::new();
    if cfg!(feature = "asio") {
        list.push("asio");
    }
    if cfg!(feature = "jack") {
        list.push("jack");
    }
    list
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_release_tag_names_the_engine_and_anything_else_keeps_the_written_version() {
        let written = "0.1.0-alpha.4";
        assert_eq!(release_version(Some("v1.2.0-rc.1"), written), "1.2.0-rc.1");
        assert_eq!(release_version(Some("1.2.0-beta.2"), written), "1.2.0-beta.2");
        assert_eq!(release_version(Some(""), written), written);
        assert_eq!(release_version(None, written), written);
        assert!(env!("CARGO_PKG_VERSION").contains('.'));
    }

    fn run(session: &mut Session, line: &str) -> Value {
        let outcome = handle_line(session, line, 0).expect("frame expected");
        serde_json::from_str(&outcome.frame).expect("valid json frame")
    }

    #[test]
    fn hello_reports_protocol_and_version() {
        let mut session = Session::default();
        let reply = run(
            &mut session,
            r#"{"v":1,"id":7,"method":"hello","params":{"protocol":1}}"#,
        );
        assert_eq!(reply["id"], 7);
        assert_eq!(reply["ok"], true);
        assert_eq!(reply["result"]["protocol"], PROTOCOL_VERSION);
        assert_eq!(reply["result"]["engine"], ENGINE_NAME);
        assert!(session.greeted);
    }

    #[test]
    fn hello_rejects_a_host_that_wants_another_protocol() {
        let mut session = Session::default();
        let reply = run(
            &mut session,
            r#"{"v":1,"id":8,"method":"hello","params":{"protocol":2}}"#,
        );
        assert_eq!(reply["error"]["code"], "unsupported_version");
        assert!(!session.greeted);
    }

    #[test]
    fn devices_require_hello() {
        let mut session = Session::default();
        let reply = run(&mut session, r#"{"v":1,"id":2,"method":"list_devices"}"#);
        assert_eq!(reply["ok"], false);
        assert_eq!(reply["error"]["code"], "not_greeted");
    }

    #[test]
    fn wrong_version_is_rejected_with_its_id() {
        let mut session = Session::default();
        let reply = run(&mut session, r#"{"v":9,"id":3,"method":"hello"}"#);
        assert_eq!(reply["id"], 3);
        assert_eq!(reply["error"]["code"], "unsupported_version");
    }

    #[test]
    fn unknown_method_is_an_error_not_a_crash() {
        let mut session = Session::default();
        let reply = run(&mut session, r#"{"v":1,"id":4,"method":"nope"}"#);
        assert_eq!(reply["error"]["code"], "unknown_method");
    }

    #[test]
    fn malformed_json_keeps_the_session_alive() {
        let mut session = Session::default();
        let reply = run(&mut session, "{not json");
        assert_eq!(reply["error"]["code"], "bad_request");
        let reply = run(&mut session, r#"{"v":1,"id":5,"method":"ping"}"#);
        assert_eq!(reply["ok"], true);
    }

    #[test]
    fn missing_fields_report_the_id_when_present() {
        let mut session = Session::default();
        let reply = run(&mut session, r#"{"v":1,"id":11}"#);
        assert_eq!(reply["id"], 11);
        assert_eq!(reply["error"]["code"], "bad_request");
    }

    #[test]
    fn shutdown_sets_the_flag() {
        let mut session = Session::default();
        let outcome =
            handle_line(&mut session, r#"{"v":1,"id":6,"method":"shutdown"}"#, 0).unwrap();
        assert!(outcome.shutdown);
    }

    #[test]
    fn click_and_metronome_need_running_audio() {
        let mut session = Session::default();
        run(&mut session, r#"{"v":1,"id":1,"method":"hello"}"#);
        for method in [
            "click",
            "metronome_set",
            "mixer_set",
            "mixer_get",
            "meters_reset",
            "metronome_sound",
        ] {
            let line = format!(r#"{{"v":1,"id":2,"method":"{method}","params":{{"bpm":120}}}}"#);
            let reply = run(&mut session, &line);
            assert_eq!(reply["error"]["code"], "audio_not_started", "{method}");
        }
    }

    #[test]
    fn audio_start_without_an_event_channel_is_refused() {
        let mut session = Session::default();
        run(&mut session, r#"{"v":1,"id":1,"method":"hello"}"#);
        let reply = run(
            &mut session,
            r#"{"v":1,"id":2,"method":"audio_start","params":{}}"#,
        );
        assert_eq!(reply["error"]["code"], "audio_unavailable");
    }

    #[test]
    fn audio_status_reports_not_running_before_start() {
        let mut session = Session::default();
        run(&mut session, r#"{"v":1,"id":1,"method":"hello"}"#);
        let reply = run(&mut session, r#"{"v":1,"id":2,"method":"audio_status"}"#);
        assert_eq!(reply["result"]["running"], false);
    }

    #[test]
    fn blank_lines_are_ignored() {
        let mut session = Session::default();
        assert!(handle_line(&mut session, "   ", 0).is_none());
    }

    #[test]
    fn event_frames_have_no_id() {
        let frame: Value = serde_json::from_str(&event_frame("ready", json!({}))).unwrap();
        assert_eq!(frame["event"], "ready");
        assert!(frame.get("id").is_none());
    }
}
