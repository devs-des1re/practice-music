use std::path::Path;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use crate::decode;
use crate::mixer::level_gain;
use crate::separate::{HEADROOM, NAMES};
use crate::tape::to_pcm;

pub const COUNT: usize = NAMES.len();
const SMOOTH_SECONDS: f32 = 0.008;

pub struct Stems {
    tracks: Vec<Box<[i16]>>,
}

impl Stems {
    pub fn from_tracks(tracks: Vec<Box<[i16]>>) -> Result<Self, String> {
        if tracks.len() != COUNT || tracks.iter().any(|t| t.is_empty()) {
            return Err("six instrument tracks are needed".into());
        }
        Ok(Self { tracks })
    }

    pub fn load(folder: &Path, rate: u32) -> Result<Self, String> {
        let mut tracks = Vec::with_capacity(COUNT);
        for name in NAMES {
            let path = folder.join(format!("{name}.wav"));
            let native = decode::decode_file(&path.to_string_lossy())
                .map_err(|e| format!("the {name} track could not be read: {e}"))?;
            let track = decode::resample(&native, rate);
            drop(native);
            tracks.push(track.frames.iter().map(|v| to_pcm(*v)).collect());
        }
        Self::from_tracks(tracks)
    }

    pub fn frames(&self) -> usize {
        self.tracks.iter().map(|t| t.len() / 2).max().unwrap_or(0)
    }

    fn sample(&self, stem: usize, index: usize) -> f32 {
        const SCALE: f32 = 1.0 / (i16::MAX as f32 * HEADROOM);
        self.tracks[stem]
            .get(index)
            .map_or(0.0, |v| f32::from(*v) * SCALE)
    }
}

#[derive(Default)]
struct Held {
    ticket: u64,
    current: Option<Arc<Stems>>,
    retired: Option<Arc<Stems>>,
}

#[derive(Clone, Default)]
pub struct Keeper {
    held: Arc<Mutex<Held>>,
}

impl Keeper {
    fn held(&self) -> MutexGuard<'_, Held> {
        self.held.lock().unwrap_or_else(PoisonError::into_inner)
    }

    pub fn renew(&self) -> u64 {
        let mut held = self.held();
        held.ticket += 1;
        held.ticket
    }

    pub fn deliver(
        &self,
        ticket: u64,
        next: Option<Arc<Stems>>,
        send: impl FnOnce(Option<Arc<Stems>>) -> bool,
    ) -> bool {
        let mut held = self.held();
        if held.ticket != ticket || !send(next.clone()) {
            return false;
        }
        let previous = std::mem::replace(&mut held.current, next);
        held.retired = previous;
        true
    }
}

#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub struct Setting {
    pub db: f32,
    pub mute: bool,
    pub solo: bool,
}

pub fn gains(settings: &[Setting; COUNT]) -> [f32; COUNT] {
    let any_solo = settings.iter().any(|s| s.solo);
    std::array::from_fn(|i| {
        let s = settings[i];
        if s.mute || (any_solo && !s.solo) {
            0.0
        } else {
            level_gain(s.db)
        }
    })
}

pub struct Deck {
    stems: Option<Arc<Stems>>,
    target: [f32; COUNT],
    gain: [f32; COUNT],
    peak: [f32; COUNT],
    step: f32,
}

impl Deck {
    pub fn new(rate: u32) -> Self {
        Self {
            stems: None,
            target: [1.0; COUNT],
            gain: [1.0; COUNT],
            peak: [0.0; COUNT],
            step: 1.0 - (-1.0 / (SMOOTH_SECONDS * rate as f32)).exp(),
        }
    }

    pub fn load(&mut self, stems: Option<Arc<Stems>>) {
        self.stems = stems;
        self.gain = self.target;
        self.peak = [0.0; COUNT];
    }

    pub fn clear(&mut self) {
        self.stems = None;
        self.target = [1.0; COUNT];
        self.gain = self.target;
        self.peak = [0.0; COUNT];
    }

    pub fn set_gains(&mut self, target: [f32; COUNT]) {
        self.target = target;
    }

    pub fn frame(&mut self, track: &[f32], pos: usize) -> (f32, f32) {
        let Some(stems) = &self.stems else {
            return (track[pos * 2], track[pos * 2 + 1]);
        };
        let (mut left, mut right) = (0.0f32, 0.0f32);
        for s in 0..COUNT {
            self.gain[s] += (self.target[s] - self.gain[s]) * self.step;
            let l = stems.sample(s, pos * 2) * self.gain[s];
            let r = stems.sample(s, pos * 2 + 1) * self.gain[s];
            self.peak[s] = self.peak[s].max(l.abs()).max(r.abs());
            left += l;
            right += r;
        }
        (left, right)
    }

    pub fn take_peaks(&mut self) -> [f32; COUNT] {
        std::mem::take(&mut self.peak)
    }
}

#[cfg(test)]
pub mod tests {
    use super::*;

    pub fn constant(values: [f32; COUNT], frames: usize) -> Arc<Stems> {
        Arc::new(
            Stems::from_tracks(
                values
                    .iter()
                    .map(|v| vec![to_pcm(v * HEADROOM); frames * 2].into_boxed_slice())
                    .collect(),
            )
            .unwrap(),
        )
    }

    const PARTS: [f32; COUNT] = [0.1, 0.2, 0.05, 0.04, 0.02, 0.01];

    fn settle(deck: &mut Deck) -> f32 {
        let track = vec![0.9f32; 2];
        let mut last = 0.0;
        for _ in 0..4800 {
            last = deck.frame(&track, 0).0;
        }
        last
    }

    #[test]
    fn without_instruments_the_song_plays_untouched() {
        let mut deck = Deck::new(48000);
        deck.set_gains([0.0; COUNT]);
        assert_eq!(deck.frame(&[0.25, -0.5], 0), (0.25, -0.5));
    }

    #[test]
    fn flat_faders_add_the_instruments_back_together() {
        let mut deck = Deck::new(48000);
        deck.load(Some(constant(PARTS, 10)));
        let (left, _) = deck.frame(&[0.9, 0.9], 0);
        assert!((left - 0.42).abs() < 1e-3, "{left}");
    }

    #[test]
    fn mute_solo_and_level_change_what_is_heard_without_a_jump() {
        let mut deck = Deck::new(48000);
        deck.load(Some(constant(PARTS, 10)));
        let mut settings = [Setting::default(); COUNT];
        settings[0].mute = true;
        deck.set_gains(gains(&settings));
        let first = deck.frame(&[0.9, 0.9], 0).0;
        assert!(first > 0.40, "the change must be eased in, got {first}");
        assert!((settle(&mut deck) - 0.32).abs() < 1e-3);
        settings[0] = Setting { db: 0.0, mute: false, solo: true };
        deck.set_gains(gains(&settings));
        assert!((settle(&mut deck) - 0.1).abs() < 1e-3);
        settings[0].db = -60.0;
        deck.set_gains(gains(&settings));
        assert!(settle(&mut deck).abs() < 1e-3);
    }

    #[test]
    fn solo_and_mute_follow_the_mixer_rules() {
        let mut settings = [Setting::default(); COUNT];
        settings[1].db = -6.0206;
        settings[2].solo = true;
        settings[3].solo = true;
        settings[3].mute = true;
        let out = gains(&settings);
        assert_eq!(out, [0.0, 0.0, 1.0, 0.0, 0.0, 0.0]);
        settings[2].solo = false;
        settings[3].solo = false;
        assert!((gains(&settings)[1] - 0.5).abs() < 1e-4);
    }

    #[test]
    fn each_instrument_is_metered_after_its_fader_and_short_tracks_end_quietly() {
        let mut deck = Deck::new(48000);
        let mut muted = [1.0; COUNT];
        muted[1] = 0.0;
        deck.set_gains(muted);
        deck.load(Some(constant(PARTS, 2)));
        deck.frame(&[0.0; 20], 0);
        let peaks = deck.take_peaks();
        assert!((peaks[0] - 0.1).abs() < 1e-3 && peaks[1] == 0.0);
        assert_eq!(deck.take_peaks(), [0.0; COUNT]);
        assert_eq!(deck.frame(&[0.5; 20], 9), (0.0, 0.0));
        deck.clear();
        assert_eq!(deck.frame(&[0.5; 20], 9), (0.5, 0.5));
    }

    #[test]
    fn instruments_that_arrive_after_another_song_loaded_are_dropped() {
        let keeper = Keeper::default();
        let first = keeper.renew();
        let second = keeper.renew();
        let mut sent = 0;
        assert!(!keeper.deliver(first, Some(constant(PARTS, 2)), |_| {
            sent += 1;
            true
        }));
        assert!(keeper.deliver(second, Some(constant(PARTS, 2)), |_| {
            sent += 1;
            true
        }));
        assert_eq!(sent, 1);
        assert!(!keeper.deliver(second, None, |_| false));
    }

    #[test]
    fn the_previous_instruments_are_not_freed_by_the_audio_thread() {
        let keeper = Keeper::default();
        let first = constant(PARTS, 2);
        let watch = Arc::downgrade(&first);
        assert!(keeper.deliver(keeper.renew(), Some(first), |_| true));
        assert!(keeper.deliver(keeper.renew(), None, |_| true));
        assert!(watch.upgrade().is_some(), "kept until the next change");
        assert!(keeper.deliver(keeper.renew(), None, |_| true));
        assert!(watch.upgrade().is_none());
    }

    #[test]
    fn six_tracks_are_required() {
        assert!(Stems::from_tracks(vec![vec![0i16; 2].into_boxed_slice(); 5]).is_err());
        assert!(Stems::load(Path::new("/definitely/missing"), 48000).is_err());
    }
}
