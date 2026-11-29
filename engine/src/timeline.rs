use std::sync::Mutex;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, Instant};

use serde_json::{Value, json};

const STALE: Duration = Duration::from_millis(500);

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct SongAnchor {
    pub position: f64,
    pub speed: f64,
    pub loops: u64,
    pub looping: Option<(f64, f64)>,
}

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct ClickAnchor {
    pub beat: f64,
    pub frames_per_beat: f64,
    pub beats_per_bar: u32,
}

#[derive(Clone, Copy, Debug)]
pub struct Anchor {
    pub heard: Instant,
    pub rate: u32,
    pub song: Option<SongAnchor>,
    pub click: Option<ClickAnchor>,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct SongTime {
    pub ms: f64,
    pub speed: f64,
    pub loops: u64,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct ClickTime {
    pub beat: f64,
    pub ms_per_beat: f64,
    pub beats_per_bar: u32,
}

impl Anchor {
    fn frames_since(&self, when: Instant) -> f64 {
        let rate = f64::from(self.rate);
        match when.checked_duration_since(self.heard) {
            Some(after) => after.as_secs_f64() * rate,
            None => -self.heard.duration_since(when).as_secs_f64() * rate,
        }
    }

    pub fn song_at(&self, when: Instant) -> Option<SongTime> {
        let song = self.song?;
        let mut position = song.position + self.frames_since(when) * song.speed;
        let mut loops = song.loops;
        if let Some((start, end)) = song.looping
            && end > start
        {
            if position >= end && song.position < end {
                position -= end - start;
                loops += 1;
            } else if position < start && song.position >= start && loops > 0 {
                position += end - start;
                loops -= 1;
            }
        }
        Some(SongTime {
            ms: position * 1000.0 / f64::from(self.rate),
            speed: song.speed,
            loops,
        })
    }

    pub fn click_at(&self, when: Instant) -> Option<ClickTime> {
        let click = self.click?;
        if click.frames_per_beat <= 0.0 {
            return None;
        }
        Some(ClickTime {
            beat: click.beat + self.frames_since(when) / click.frames_per_beat,
            ms_per_beat: click.frames_per_beat * 1000.0 / f64::from(self.rate),
            beats_per_bar: click.beats_per_bar,
        })
    }
}

#[derive(Default)]
pub struct Timeline {
    anchor: Mutex<Option<(Anchor, Instant)>>,
    delay_ns: AtomicU64,
}

impl Timeline {
    pub fn set_output_delay(&self, delay: Duration) {
        let ns = u64::try_from(delay.as_nanos()).unwrap_or(0);
        self.delay_ns.store(ns, Ordering::Relaxed);
    }

    pub fn output_delay(&self) -> Duration {
        Duration::from_nanos(self.delay_ns.load(Ordering::Relaxed))
    }

    pub fn publish(&self, anchor: Anchor, written: Instant) {
        if let Ok(mut slot) = self.anchor.try_lock() {
            *slot = Some((anchor, written));
        }
    }

    pub fn describe(&self, when: Instant) -> Value {
        let found = self.anchor.lock().ok().and_then(|slot| *slot);
        let live = found
            .filter(|(_, written)| when.saturating_duration_since(*written) < STALE)
            .map(|(anchor, _)| anchor);
        let song = live
            .and_then(|a| a.song_at(when))
            .map(|song| json!({ "ms": song.ms, "speed": song.speed, "loops": song.loops }));
        let click = live.and_then(|a| a.click_at(when)).map(|click| {
            json!({
                "beat": click.beat,
                "msPerBeat": click.ms_per_beat,
                "beatsPerBar": click.beats_per_bar,
            })
        });
        json!({ "song": song, "click": click })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn anchor(heard: Instant) -> Anchor {
        Anchor {
            heard,
            rate: 48000,
            song: Some(SongAnchor {
                position: 96_000.0,
                speed: 0.5,
                loops: 2,
                looping: Some((96_000.0, 192_000.0)),
            }),
            click: Some(ClickAnchor {
                beat: 8.0,
                frames_per_beat: 24_000.0,
                beats_per_bar: 4,
            }),
        }
    }

    #[test]
    fn a_hit_before_the_block_is_heard_is_placed_earlier_in_the_song_and_click() {
        let now = Instant::now();
        let heard = now + Duration::from_millis(20);
        let a = anchor(heard);
        let click = a.click_at(now).unwrap();
        assert!((click.beat - (8.0 - 0.04)).abs() < 1e-6, "{}", click.beat);
        assert!((click.ms_per_beat - 500.0).abs() < 1e-9);
        let song = a.song_at(heard + Duration::from_millis(100)).unwrap();
        assert!((song.ms - 2050.0).abs() < 1e-6, "{}", song.ms);
        assert_eq!(song.loops, 2);
    }

    #[test]
    fn a_hit_just_before_a_loop_start_belongs_to_the_pass_before() {
        let now = Instant::now();
        let a = anchor(now + Duration::from_millis(20));
        let song = a.song_at(now).unwrap();
        assert_eq!(song.loops, 1);
        assert!((song.ms - 3990.0).abs() < 1e-6, "{}", song.ms);
    }

    #[test]
    fn a_hit_after_the_loop_end_belongs_to_the_next_pass() {
        let now = Instant::now();
        let mut a = anchor(now);
        a.song = Some(SongAnchor {
            position: 191_000.0,
            speed: 1.0,
            loops: 0,
            looping: Some((96_000.0, 192_000.0)),
        });
        let song = a.song_at(now + Duration::from_millis(50)).unwrap();
        assert_eq!(song.loops, 1);
        assert!((song.ms - (97_400.0 / 48.0)).abs() < 1e-6, "{}", song.ms);
    }

    #[test]
    fn nothing_is_reported_without_a_recent_block() {
        let timeline = Timeline::default();
        let now = Instant::now();
        assert!(timeline.describe(now)["click"].is_null());
        timeline.publish(anchor(now), now);
        assert!(timeline.describe(now)["click"]["beat"].is_number());
        let later = now + Duration::from_secs(2);
        assert!(timeline.describe(later)["song"].is_null());
    }
}
