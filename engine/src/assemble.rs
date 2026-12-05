use std::io;

use crate::parts::{PartFiles, encode};

#[derive(Clone, Copy)]
pub struct Plan {
    pub frames: usize,
    pub window: usize,
    pub pad: usize,
    pub fade: usize,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Span {
    pub start: usize,
    pub end: usize,
}

impl Plan {
    pub fn new(frames: usize, window: usize, pad: usize, fade: usize) -> Self {
        let window = window.max(fade * 4).max(1);
        Self {
            frames,
            window,
            pad: pad.max(fade),
            fade,
        }
    }

    pub fn count(&self) -> usize {
        let whole = self.frames / self.window;
        let rest = self.frames % self.window;
        let tiny = rest > 0 && rest <= self.fade * 4 && whole > 0;
        if rest == 0 || tiny { whole } else { whole + 1 }
    }

    pub fn core(&self, index: usize) -> Span {
        let start = index * self.window;
        let end = if index + 1 >= self.count() {
            self.frames
        } else {
            start + self.window
        };
        Span { start, end }
    }

    fn widened(&self, index: usize, by: usize) -> Span {
        let core = self.core(index);
        Span {
            start: core.start.saturating_sub(by),
            end: (core.end + by).min(self.frames),
        }
    }

    pub fn input(&self, index: usize) -> Span {
        self.widened(index, self.pad)
    }

    pub fn output(&self, index: usize) -> Span {
        self.widened(index, self.fade)
    }

    pub fn order(&self, first_frame: usize) -> Vec<usize> {
        let count = self.count();
        if count == 0 {
            return Vec::new();
        }
        let first = (first_frame / self.window).min(count - 1);
        (first..count).chain(0..first).collect()
    }
}

pub struct Assembler {
    plan: Plan,
    written: Vec<bool>,
}

impl Assembler {
    pub fn new(plan: Plan) -> Self {
        let written = vec![false; plan.count()];
        Self { plan, written }
    }

    pub fn plan(&self) -> &Plan {
        &self.plan
    }

    fn weight(&self, index: usize, frame: usize) -> f32 {
        let core = self.plan.core(index);
        let span = (self.plan.fade * 2) as f32;
        let ramp = |from: usize| ((frame - from) as f32 + 0.5) / span;
        if index > 0 && self.written[index - 1] && frame < core.start + self.plan.fade {
            return ramp(core.start - self.plan.fade);
        }
        if index + 1 < self.written.len()
            && self.written[index + 1]
            && frame + self.plan.fade >= core.end
        {
            return 1.0 - ramp(core.end - self.plan.fade);
        }
        1.0
    }

    pub fn put(&mut self, files: &PartFiles, index: usize, parts: &[Vec<f32>]) -> io::Result<Span> {
        let input = self.plan.input(index);
        let output = self.plan.output(index);
        if parts.len() != files.count()
            || parts
                .iter()
                .any(|p| p.len() != (input.end - input.start) * 2)
        {
            return Err(io::Error::other(
                "a piece of the song came back the wrong size",
            ));
        }
        let from = (output.start - input.start) * 2;
        let to = (output.end - input.start) * 2;
        for (part, samples) in parts.iter().enumerate() {
            let mut mine = encode(&samples[from..to]);
            let before = files.read(part, output.start, output.end)?;
            for (offset, frame) in (output.start..output.end).enumerate() {
                let weight = self.weight(index, frame);
                if weight < 1.0 {
                    for channel in 0..2 {
                        let at = offset * 2 + channel;
                        let blended =
                            f32::from(mine[at]) * weight + f32::from(before[at]) * (1.0 - weight);
                        mine[at] = blended.round() as i16;
                    }
                }
            }
            files.write(part, output.start, &mine)?;
        }
        self.written[index] = true;
        Ok(output)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::parts::tests::scratch;

    fn song(frames: usize) -> Vec<f32> {
        (0..frames)
            .flat_map(|i| {
                let v = (i as f32 * 0.037).sin() * 0.6;
                [v, -v * 0.5]
            })
            .collect()
    }

    fn assemble(frames: usize, order: &[usize], label: &str, shift: f32) -> Vec<i16> {
        let folder = scratch(label);
        let files = PartFiles::create(&folder, &["drums"], frames).unwrap();
        let mut assembler = Assembler::new(Plan::new(frames, 100, 30, 10));
        let mix = song(frames);
        for &index in order {
            let input = assembler.plan().input(index);
            let mut piece = mix[input.start * 2..input.end * 2].to_vec();
            for v in &mut piece {
                *v += shift * index as f32;
            }
            assembler.put(&files, index, &[piece]).unwrap();
        }
        let out = files.read(0, 0, frames).unwrap();
        std::fs::remove_dir_all(folder).unwrap();
        out
    }

    #[test]
    fn the_windows_cover_the_song_and_a_tiny_tail_joins_the_last_one() {
        let plan = Plan::new(250, 100, 30, 10);
        assert_eq!(plan.count(), 3);
        assert_eq!(
            plan.core(2),
            Span {
                start: 200,
                end: 250
            }
        );
        assert_eq!(
            plan.input(1),
            Span {
                start: 70,
                end: 230
            }
        );
        assert_eq!(plan.output(0), Span { start: 0, end: 110 });
        let tail = Plan::new(230, 100, 30, 10);
        assert_eq!(
            (tail.count(), tail.core(1)),
            (
                2,
                Span {
                    start: 100,
                    end: 230
                }
            )
        );
        assert_eq!(Plan::new(0, 100, 30, 10).count(), 0);
        assert_eq!(Plan::new(7, 100, 30, 10).count(), 1);
    }

    #[test]
    fn the_window_under_the_playhead_goes_first() {
        let plan = Plan::new(450, 100, 30, 10);
        assert_eq!(plan.order(0), vec![0, 1, 2, 3, 4]);
        assert_eq!(plan.order(250), vec![2, 3, 4, 0, 1]);
        assert_eq!(plan.order(99_999), vec![4, 0, 1, 2, 3]);
    }

    #[test]
    fn matching_pieces_rebuild_the_song_in_any_order() {
        let expected = encode(&song(450));
        for (label, order) in [
            ("straight", vec![0, 1, 2, 3, 4]),
            ("middle-first", vec![2, 3, 4, 0, 1]),
            ("backwards", vec![4, 3, 2, 1, 0]),
        ] {
            let got = assemble(450, &order, label, 0.0);
            let worst = got
                .iter()
                .zip(&expected)
                .map(|(a, b)| (i32::from(*a) - i32::from(*b)).abs())
                .max()
                .unwrap();
            assert!(worst <= 1, "{label}: {worst}");
        }
    }

    #[test]
    fn pieces_that_disagree_are_faded_into_each_other_whichever_comes_first() {
        let forward = assemble(200, &[0, 1], "fade-forward", 0.2);
        let backward = assemble(200, &[1, 0], "fade-backward", 0.2);
        let worst = forward
            .iter()
            .zip(&backward)
            .map(|(a, b)| (i32::from(*a) - i32::from(*b)).abs())
            .max()
            .unwrap();
        assert!(worst <= 2, "{worst}");
        let plain = encode(&song(200));
        let step = |at: usize| i32::from(forward[at * 2]) - i32::from(plain[at * 2]);
        assert_eq!(step(80), 0);
        assert!(step(95) > 500 && step(95) < 1800, "{}", step(95));
        assert!(step(100) > 1400 && step(100) < 1900, "{}", step(100));
        assert!((step(120) - 3277).abs() <= 2, "{}", step(120));
    }

    #[test]
    fn a_piece_of_the_wrong_size_is_refused() {
        let folder = scratch("wrong-size");
        let files = PartFiles::create(&folder, &["drums"], 100).unwrap();
        let mut assembler = Assembler::new(Plan::new(100, 100, 30, 10));
        assert!(assembler.put(&files, 0, &[vec![0.0; 10]]).is_err());
        assert!(assembler.put(&files, 0, &[]).is_err());
        std::fs::remove_dir_all(folder).unwrap();
    }
}
