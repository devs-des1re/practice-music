use std::fs::{File, OpenOptions};
use std::io::{self, Read, Seek, SeekFrom, Write};
use std::path::{Path, PathBuf};

use crate::tape::{HEADER_BYTES, header, to_pcm};

pub const RATE: u32 = 44_100;
pub const MAX_PARTS: usize = 16;
pub const HEADROOM: f32 = 0.5;
pub const SIX: [&str; 6] = ["drums", "bass", "other", "vocals", "guitar", "piano"];
pub const KIT: [&str; 6] = ["kick", "snare", "toms", "hh", "ride", "crash"];
pub const KIT_REST: &str = "kitrest";
const FRAME_BYTES: u64 = 4;

pub fn valid_name(name: &str) -> bool {
    !name.is_empty() && name.len() <= 24 && name.bytes().all(|b| b.is_ascii_lowercase())
}

pub fn part_path(folder: &Path, name: &str) -> PathBuf {
    folder.join(format!("{name}.wav"))
}

pub fn encode(samples: &[f32]) -> Vec<i16> {
    samples.iter().map(|v| to_pcm(v * HEADROOM)).collect()
}

pub fn read_frames(path: &Path, start: usize, end: usize) -> io::Result<Vec<i16>> {
    let mut file = File::open(path)?;
    file.seek(SeekFrom::Start(HEADER_BYTES + start as u64 * FRAME_BYTES))?;
    let mut bytes = vec![0u8; end.saturating_sub(start) * FRAME_BYTES as usize];
    file.read_exact(&mut bytes)?;
    Ok(bytes
        .as_chunks::<2>()
        .0
        .iter()
        .map(|b| i16::from_le_bytes(*b))
        .collect())
}

pub fn frames_in(path: &Path) -> io::Result<usize> {
    Ok((std::fs::metadata(path)?.len().saturating_sub(HEADER_BYTES) / FRAME_BYTES) as usize)
}

#[derive(Debug)]
pub struct PartFiles {
    folder: PathBuf,
    names: Vec<String>,
    frames: usize,
}

impl PartFiles {
    pub fn create(folder: &Path, names: &[&str], frames: usize) -> io::Result<Self> {
        std::fs::create_dir_all(folder)?;
        let data = u32::try_from(frames as u64 * FRAME_BYTES).map_err(io::Error::other)?;
        for name in names {
            let mut file = File::create(part_path(folder, name))?;
            file.write_all(&header(RATE, data))?;
            file.set_len(HEADER_BYTES + u64::from(data))?;
        }
        Ok(Self {
            folder: folder.to_path_buf(),
            names: names.iter().map(|n| (*n).to_string()).collect(),
            frames,
        })
    }

    pub fn count(&self) -> usize {
        self.names.len()
    }

    pub fn names(&self) -> &[String] {
        &self.names
    }

    pub fn frames(&self) -> usize {
        self.frames
    }

    pub fn read(&self, part: usize, start: usize, end: usize) -> io::Result<Vec<i16>> {
        read_frames(&part_path(&self.folder, &self.names[part]), start, end)
    }

    pub fn write(&self, part: usize, start: usize, samples: &[i16]) -> io::Result<()> {
        if start + samples.len() / 2 > self.frames {
            return Err(io::Error::other(
                "a part would grow past the end of the song",
            ));
        }
        let mut file = OpenOptions::new()
            .write(true)
            .open(part_path(&self.folder, &self.names[part]))?;
        file.seek(SeekFrom::Start(HEADER_BYTES + start as u64 * FRAME_BYTES))?;
        let bytes: Vec<u8> = samples.iter().flat_map(|s| s.to_le_bytes()).collect();
        file.write_all(&bytes)
    }

    pub fn finish(&self) -> io::Result<()> {
        for name in &self.names {
            let path = part_path(&self.folder, name);
            if frames_in(&path)? != self.frames {
                return Err(io::Error::other(format!("{name} is incomplete")));
            }
        }
        Ok(())
    }
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use crate::decode;

    pub fn scratch(label: &str) -> PathBuf {
        let folder = std::env::temp_dir().join(format!("pm-{label}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&folder);
        folder
    }

    #[test]
    fn parts_start_silent_and_can_be_written_in_any_order() {
        let folder = scratch("parts");
        let files = PartFiles::create(&folder, &["drums", "bass"], 6).unwrap();
        files
            .write(0, 3, &encode(&[1.6, -1.6, 0.5, 0.5, 0.0, 0.0]))
            .unwrap();
        files.write(0, 0, &encode(&[0.2, 0.2])).unwrap();
        files.finish().unwrap();
        let track = decode::decode_file(&part_path(&folder, "drums").to_string_lossy()).unwrap();
        assert_eq!((track.rate, track.len_frames()), (RATE, 6));
        assert!((track.frames[0] - 0.1).abs() < 1e-3);
        assert_eq!(track.frames[2], 0.0);
        assert!((track.frames[6] - 0.8).abs() < 1e-3 && (track.frames[7] + 0.8).abs() < 1e-3);
        assert!((track.frames[8] - 0.25).abs() < 1e-3);
        assert_eq!(files.read(1, 2, 5).unwrap(), vec![0i16; 6]);
        assert!(files.write(0, 5, &[0; 4]).is_err());
        assert_eq!((files.count(), files.frames()), (2, 6));
        std::fs::remove_dir_all(folder).unwrap();
    }

    #[test]
    fn only_plain_names_are_parts() {
        for good in ["drums", "kitrest", "hh"] {
            assert!(valid_name(good));
        }
        for bad in [
            "",
            "../drums",
            "Drums",
            "kit rest",
            "a.wav",
            "abcdefghijklmnopqrstuvwxyz",
        ] {
            assert!(!valid_name(bad), "{bad}");
        }
    }
}
