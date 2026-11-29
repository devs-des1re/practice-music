use std::path::Path;
use std::sync::atomic::{AtomicBool, AtomicI16, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use crate::decode;
use crate::mixer::level_gain;
use crate::parts::{self, HEADROOM, MAX_PARTS, RATE, part_path, valid_name};

const SMOOTH_SECONDS: f32 = 0.008;
const BLOCK: usize = 1024;
const EDGE: usize = 32;

pub struct Stems {
    tracks: Vec<Box<[AtomicI16]>>,
    names: Vec<String>,
    frames: usize,
    ready: Box<[AtomicBool]>,
    covered: Mutex<Vec<(usize, usize)>>,
}

fn atomics(samples: impl Iterator<Item = i16>) -> Box<[AtomicI16]> {
    samples.map(AtomicI16::new).collect()
}

pub fn check_names(names: &[String]) -> Result<(), String> {
    let distinct = names
        .iter()
        .enumerate()
        .all(|(i, n)| !names[..i].contains(n));
    if names.is_empty()
        || names.len() > MAX_PARTS
        || !distinct
        || names.iter().any(|n| !valid_name(n))
    {
        return Err("the list of instruments is not usable".into());
    }
    Ok(())
}

fn merge(spans: &mut Vec<(usize, usize)>, start: usize, end: usize) {
    spans.push((start, end));
    spans.sort_unstable();
    let mut out: Vec<(usize, usize)> = Vec::with_capacity(spans.len());
    for &(a, b) in spans.iter() {
        match out.last_mut() {
            Some(last) if a <= last.1 => last.1 = last.1.max(b),
            _ => out.push((a, b)),
        }
    }
    *spans = out;
}

impl Stems {
    fn assemble(
        names: Vec<String>,
        tracks: Vec<Box<[AtomicI16]>>,
        frames: usize,
        ready: bool,
    ) -> Self {
        Self {
            names,
            tracks,
            frames,
            ready: (0..frames.div_ceil(BLOCK))
                .map(|_| AtomicBool::new(ready))
                .collect(),
            covered: Mutex::new(if ready { vec![(0, frames)] } else { Vec::new() }),
        }
    }

    pub fn from_tracks(names: Vec<String>, tracks: Vec<Vec<i16>>) -> Result<Self, String> {
        check_names(&names)?;
        if tracks.len() != names.len() || tracks.iter().any(Vec::is_empty) {
            return Err("every instrument needs a track".into());
        }
        let frames = tracks.iter().map(|t| t.len() / 2).max().unwrap_or(0);
        let tracks = tracks.into_iter().map(|t| atomics(t.into_iter())).collect();
        Ok(Self::assemble(names, tracks, frames, true))
    }

    pub fn blank(names: Vec<String>, frames: usize) -> Result<Self, String> {
        check_names(&names)?;
        if frames == 0 {
            return Err("the song has no sound in it".into());
        }
        let tracks = names
            .iter()
            .map(|_| atomics(std::iter::repeat_n(0, frames * 2)))
            .collect();
        Ok(Self::assemble(names, tracks, frames, false))
    }

    pub fn load(folder: &Path, names: &[String], rate: u32) -> Result<Self, String> {
        check_names(names)?;
        let mut tracks = Vec::with_capacity(names.len());
        for name in names {
            let path = part_path(folder, name);
            let native = decode::decode_file(&path.to_string_lossy())
                .map_err(|e| format!("the {name} track could not be read: {e}"))?;
            let track = decode::resample(&native, rate);
            drop(native);
            tracks.push(
                track
                    .frames
                    .iter()
                    .map(|v| crate::tape::to_pcm(*v))
                    .collect(),
            );
        }
        Self::from_tracks(names.to_vec(), tracks)
    }

    pub fn load_range(
        &self,
        folder: &Path,
        rate: u32,
        start: usize,
        end: usize,
    ) -> Result<(), String> {
        let ratio = f64::from(RATE) / f64::from(rate);
        let first_path = part_path(folder, &self.names[0]);
        let available = parts::frames_in(&first_path)
            .map_err(|e| format!("the instruments could not be read: {e}"))?;
        let end = end.min(available);
        if start >= end {
            return Ok(());
        }
        let edge = |at: usize, whole: bool| if whole { 0 } else { at };
        let from = (start + edge(EDGE, start == 0)).min(end);
        let to = end - edge(EDGE, end == available).min(end - from);
        let out_start = (from as f64 / ratio).ceil() as usize;
        let out_end = if end == available {
            self.frames
        } else {
            ((to as f64 / ratio).floor() as usize).min(self.frames)
        };
        if out_start >= out_end {
            return Ok(());
        }
        let margin = decode::TAPS_SIDE + 2;
        let slice_start = ((out_start as f64 * ratio) as usize).saturating_sub(margin);
        let slice_end = (((out_end as f64 * ratio).ceil() as usize) + margin).min(available);
        for (name, track) in self.names.iter().zip(&self.tracks) {
            let raw = parts::read_frames(&part_path(folder, name), slice_start, slice_end)
                .map_err(|e| format!("the {name} track could not be read: {e}"))?;
            let samples: Vec<i16> = if rate == RATE {
                let skip = (out_start - slice_start) * 2;
                raw.into_iter()
                    .skip(skip)
                    .take((out_end - out_start) * 2)
                    .collect()
            } else {
                let floats: Vec<f32> = raw.iter().map(|v| f32::from(*v) / 32768.0).collect();
                decode::resample_window(
                    &floats,
                    slice_start,
                    available,
                    RATE,
                    rate,
                    out_start..out_end,
                )
                .iter()
                .map(|v| crate::tape::to_pcm(*v))
                .collect()
            };
            for (slot, value) in track[out_start * 2..].iter().zip(samples) {
                slot.store(value, Ordering::Relaxed);
            }
        }
        self.mark(out_start, out_end);
        Ok(())
    }

    fn mark(&self, start: usize, end: usize) {
        let mut covered = self.covered.lock().unwrap_or_else(PoisonError::into_inner);
        merge(&mut covered, start, end);
        for &(a, b) in covered.iter() {
            let first = a.div_ceil(BLOCK);
            let last = if b >= self.frames {
                self.ready.len()
            } else {
                b / BLOCK
            };
            for slot in self.ready.iter().take(last).skip(first) {
                slot.store(true, Ordering::Release);
            }
        }
    }

    pub fn frames(&self) -> usize {
        self.frames
    }

    pub fn count(&self) -> usize {
        self.tracks.len()
    }

    pub fn is_ready(&self, frame: usize) -> bool {
        self.ready
            .get(frame / BLOCK)
            .is_none_or(|b| b.load(Ordering::Acquire))
    }

    fn sample(&self, stem: usize, index: usize) -> f32 {
        const SCALE: f32 = 1.0 / (i16::MAX as f32 * HEADROOM);
        self.tracks[stem]
            .get(index)
            .map_or(0.0, |v| f32::from(v.load(Ordering::Relaxed)) * SCALE)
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

    pub fn current(&self) -> Option<Arc<Stems>> {
        self.held().current.clone()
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

pub fn gains(settings: &[Setting]) -> [f32; MAX_PARTS] {
    let any_solo = settings.iter().any(|s| s.solo);
    std::array::from_fn(|i| {
        let Some(s) = settings.get(i) else {
            return 1.0;
        };
        if s.mute || (any_solo && !s.solo) {
            0.0
        } else {
            level_gain(s.db)
        }
    })
}

pub struct Deck {
    stems: Option<Arc<Stems>>,
    target: [f32; MAX_PARTS],
    gain: [f32; MAX_PARTS],
    peak: [f32; MAX_PARTS],
    blend: f32,
    step: f32,
}

impl Deck {
    pub fn new(rate: u32) -> Self {
        Self {
            stems: None,
            target: [1.0; MAX_PARTS],
            gain: [1.0; MAX_PARTS],
            peak: [0.0; MAX_PARTS],
            blend: 1.0,
            step: 1.0 - (-1.0 / (SMOOTH_SECONDS * rate as f32)).exp(),
        }
    }

    pub fn load(&mut self, stems: Option<Arc<Stems>>) {
        self.blend = match &stems {
            Some(found) if found.is_ready(0) => 1.0,
            _ => 0.0,
        };
        self.stems = stems;
        self.gain = self.target;
        self.peak = [0.0; MAX_PARTS];
    }

    pub fn clear(&mut self) {
        self.stems = None;
        self.target = [1.0; MAX_PARTS];
        self.gain = self.target;
        self.peak = [0.0; MAX_PARTS];
    }

    pub fn set_gains(&mut self, target: [f32; MAX_PARTS]) {
        self.target = target;
    }

    pub fn frame(&mut self, track: &[f32], pos: usize) -> (f32, f32) {
        let original = (track[pos * 2], track[pos * 2 + 1]);
        let Some(stems) = &self.stems else {
            return original;
        };
        let wanted = if stems.is_ready(pos) { 1.0 } else { 0.0 };
        self.blend += (wanted - self.blend) * self.step;
        let (mut left, mut right) = (0.0f32, 0.0f32);
        for s in 0..stems.count() {
            self.gain[s] += (self.target[s] - self.gain[s]) * self.step;
            let l = stems.sample(s, pos * 2) * self.gain[s];
            let r = stems.sample(s, pos * 2 + 1) * self.gain[s];
            self.peak[s] = self.peak[s].max(l.abs()).max(r.abs());
            left += l;
            right += r;
        }
        if wanted == 1.0 && self.blend > 0.999 {
            return (left, right);
        }
        if wanted == 0.0 && self.blend < 0.001 {
            return original;
        }
        (
            left * self.blend + original.0 * (1.0 - self.blend),
            right * self.blend + original.1 * (1.0 - self.blend),
        )
    }

    pub fn take_peaks(&mut self) -> [f32; MAX_PARTS] {
        std::mem::take(&mut self.peak)
    }
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use crate::parts::{PartFiles, encode, tests::scratch};
    use crate::tape::to_pcm;

    pub fn names(count: usize) -> Vec<String> {
        (0..count)
            .map(|i| format!("part{}", char::from(b'a' + i as u8)))
            .collect()
    }

    pub fn constant(values: &[f32], frames: usize) -> Arc<Stems> {
        Arc::new(
            Stems::from_tracks(
                names(values.len()),
                values
                    .iter()
                    .map(|v| vec![to_pcm(v * HEADROOM); frames * 2])
                    .collect(),
            )
            .unwrap(),
        )
    }

    const PARTS: [f32; 6] = [0.1, 0.2, 0.05, 0.04, 0.02, 0.01];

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
        deck.set_gains([0.0; MAX_PARTS]);
        assert_eq!(deck.frame(&[0.25, -0.5], 0), (0.25, -0.5));
    }

    #[test]
    fn flat_faders_add_the_instruments_back_together() {
        let mut deck = Deck::new(48000);
        deck.load(Some(constant(&PARTS, 10)));
        let (left, _) = deck.frame(&[0.9, 0.9], 0);
        assert!((left - 0.42).abs() < 1e-3, "{left}");
    }

    #[test]
    fn mute_solo_and_level_change_what_is_heard_without_a_jump() {
        let mut deck = Deck::new(48000);
        deck.load(Some(constant(&PARTS, 10)));
        let mut settings = [Setting::default(); 6];
        settings[0].mute = true;
        deck.set_gains(gains(&settings));
        let first = deck.frame(&[0.9, 0.9], 0).0;
        assert!(first > 0.40, "the change must be eased in, got {first}");
        assert!((settle(&mut deck) - 0.32).abs() < 1e-3);
        settings[0] = Setting {
            db: 0.0,
            mute: false,
            solo: true,
        };
        deck.set_gains(gains(&settings));
        assert!((settle(&mut deck) - 0.1).abs() < 1e-3);
        settings[0].db = -60.0;
        deck.set_gains(gains(&settings));
        assert!(settle(&mut deck).abs() < 1e-3);
    }

    #[test]
    fn solo_and_mute_follow_the_mixer_rules() {
        let mut settings = [Setting::default(); 6];
        settings[1].db = -6.0206;
        settings[2].solo = true;
        settings[3].solo = true;
        settings[3].mute = true;
        let out = gains(&settings);
        assert_eq!(out[..6], [0.0, 0.0, 1.0, 0.0, 0.0, 0.0]);
        assert!(out[6..].iter().all(|g| *g == 1.0));
        settings[2].solo = false;
        settings[3].solo = false;
        assert!((gains(&settings)[1] - 0.5).abs() < 1e-4);
    }

    #[test]
    fn each_instrument_is_metered_after_its_fader_and_short_tracks_end_quietly() {
        let mut deck = Deck::new(48000);
        let mut muted = [1.0; MAX_PARTS];
        muted[1] = 0.0;
        deck.set_gains(muted);
        deck.load(Some(constant(&PARTS, 2)));
        deck.frame(&[0.0; 20], 0);
        let peaks = deck.take_peaks();
        assert!((peaks[0] - 0.1).abs() < 1e-3 && peaks[1] == 0.0 && peaks[15] == 0.0);
        assert_eq!(deck.take_peaks(), [0.0; MAX_PARTS]);
        assert_eq!(deck.frame(&[0.5; 20], 9), (0.0, 0.0));
        deck.clear();
        assert_eq!(deck.frame(&[0.5; 20], 9), (0.5, 0.5));
    }

    #[test]
    fn sixteen_parts_can_be_mixed_but_not_seventeen() {
        let mut deck = Deck::new(48000);
        deck.load(Some(constant(&[0.01; 16], 4)));
        assert!((deck.frame(&[0.9, 0.9], 0).0 - 0.16).abs() < 1e-3);
        assert!(Stems::blank(names(17), 10).is_err());
        assert!(Stems::blank(names(2), 0).is_err());
        assert!(Stems::blank(vec!["a".into(), "a".into()], 4).is_err());
        assert!(Stems::blank(vec!["../x".into()], 4).is_err());
        assert!(Stems::load(Path::new("/definitely/missing"), &names(6), 48000).is_err());
    }

    fn write_range(files: &PartFiles, start: usize, end: usize, value: f32) {
        for part in 0..files.count() {
            files
                .write(part, start, &encode(&vec![value; (end - start) * 2]))
                .unwrap();
        }
    }

    #[test]
    fn the_song_plays_until_a_stretch_is_ready_then_the_instruments_take_over() {
        let folder = scratch("progressive");
        let frames = 20_000;
        let files = PartFiles::create(&folder, &["drums", "bass"], frames).unwrap();
        let names = vec!["drums".to_string(), "bass".to_string()];
        let stems = Arc::new(Stems::blank(names, frames).unwrap());
        let mut deck = Deck::new(44100);
        deck.load(Some(stems.clone()));
        let track = vec![0.7f32; frames * 2];
        assert_eq!(deck.frame(&track, 5000), (0.7, 0.7));
        write_range(&files, 8000, 16_000, 0.1);
        stems.load_range(&folder, 44100, 8000, 16_000).unwrap();
        assert!(!stems.is_ready(0) && !stems.is_ready(7000));
        assert!(stems.is_ready(9000) && stems.is_ready(15_000));
        assert!(!stems.is_ready(17_000));
        let mut last = 0.0;
        for _ in 0..4000 {
            last = deck.frame(&track, 12_000).0;
        }
        assert!((last - 0.2).abs() < 1e-3, "{last}");
        write_range(&files, 0, 8100, 0.1);
        stems.load_range(&folder, 44100, 0, 8100).unwrap();
        write_range(&files, 15_900, frames, 0.1);
        stems.load_range(&folder, 44100, 15_900, frames).unwrap();
        for at in [0, 1023, 1024, 7999, 8192, 15_999, 16_384, frames - 1] {
            assert!(stems.is_ready(at), "{at}");
        }
        std::fs::remove_dir_all(folder).unwrap();
    }

    #[test]
    fn a_stretch_loaded_at_another_rate_matches_loading_the_whole_file() {
        let folder = scratch("progressive-rate");
        let frames = 44_100;
        let files = PartFiles::create(&folder, &["drums"], frames).unwrap();
        let wave: Vec<f32> = (0..frames)
            .flat_map(|i| {
                let v = (i as f32 * 0.05).sin() * 0.6;
                [v, -v]
            })
            .collect();
        files.write(0, 0, &encode(&wave)).unwrap();
        let names = vec!["drums".to_string()];
        let whole = Stems::load(&folder, &names, 48000).unwrap();
        let pieces = Stems::blank(names, whole.frames()).unwrap();
        pieces.load_range(&folder, 48000, 20_000, frames).unwrap();
        pieces.load_range(&folder, 48000, 0, 20_100).unwrap();
        assert_eq!(whole.frames(), 48_000);
        let worst = (0..whole.frames() * 2)
            .map(|i| (whole.sample(0, i) - pieces.sample(0, i)).abs())
            .fold(0.0f32, f32::max);
        assert!(worst < 2e-3, "{worst}");
        assert!((0..48_000).step_by(500).all(|f| pieces.is_ready(f)));
        std::fs::remove_dir_all(folder).unwrap();
    }

    #[test]
    fn instruments_that_arrive_after_another_song_loaded_are_dropped() {
        let keeper = Keeper::default();
        let first = keeper.renew();
        let second = keeper.renew();
        let mut sent = 0;
        assert!(!keeper.deliver(first, Some(constant(&PARTS, 2)), |_| {
            sent += 1;
            true
        }));
        assert!(keeper.deliver(second, Some(constant(&PARTS, 2)), |_| {
            sent += 1;
            true
        }));
        assert_eq!(sent, 1);
        assert!(keeper.current().is_some());
        assert!(!keeper.deliver(second, None, |_| false));
    }

    #[test]
    fn the_previous_instruments_are_not_freed_by_the_audio_thread() {
        let keeper = Keeper::default();
        let first = constant(&PARTS, 2);
        let watch = Arc::downgrade(&first);
        assert!(keeper.deliver(keeper.renew(), Some(first), |_| true));
        assert!(keeper.deliver(keeper.renew(), None, |_| true));
        assert!(watch.upgrade().is_some(), "kept until the next change");
        assert!(keeper.deliver(keeper.renew(), None, |_| true));
        assert!(watch.upgrade().is_none());
    }
}
