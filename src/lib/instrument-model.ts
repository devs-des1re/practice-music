export interface PartChannel {
  db: number;
  mute: boolean;
  solo: boolean;
}

export interface PartJob {
  running: boolean;
  songId: number;
  title: string;
  stage: string;
  done: number;
  total: number;
}

export interface PartSong {
  songId: number;
  ready: boolean;
  loading: boolean;
  active: boolean;
  mix: PartChannel[];
}

export interface PartState {
  modelReady: boolean;
  modelBytes: number;
  downloading: boolean;
  downloaded: number;
  modelProblem: string;
  job: PartJob;
  problem: string;
  problemSongId: number;
  song: PartSong;
}

export type PartView = "mixer" | "loading" | "working" | "download" | "downloading" | "no-song" | "separate";

export interface Instrument {
  index: number;
  label: string;
  tone: string;
}

export const INSTRUMENTS: Instrument[] = [
  { index: 0, label: "Drums", tone: "7" },
  { index: 1, label: "Bass", tone: "4" },
  { index: 4, label: "Guitar", tone: "3" },
  { index: 5, label: "Piano", tone: "6" },
  { index: 3, label: "Vocals", tone: "5" },
  { index: 2, label: "Other", tone: "1" },
];

export const PART_COUNT = 6;
export const PART_KEY_EVENT = "pm:instrument-key";

export function flatParts(): PartChannel[] {
  return Array.from({ length: PART_COUNT }, () => ({ db: 0, mute: false, solo: false }));
}

export function noParts(): PartState {
  return {
    modelReady: false,
    modelBytes: 0,
    downloading: false,
    downloaded: 0,
    modelProblem: "",
    job: { running: false, songId: 0, title: "", stage: "", done: 0, total: 0 },
    problem: "",
    problemSongId: 0,
    song: { songId: 0, ready: false, loading: false, active: false, mix: flatParts() },
  };
}

export function partView(state: PartState, loadedSong: number): PartView {
  const mine = loadedSong > 0 && state.song.songId === loadedSong;
  if (mine && state.song.active) return "mixer";
  if (mine && state.song.loading) return "loading";
  if (state.job.running) return "working";
  if (state.downloading) return "downloading";
  if (!state.modelReady) return "download";
  return loadedSong > 0 ? "separate" : "no-song";
}

export function jobText(job: PartJob): string {
  if (job.stage === "separating" && job.total > 0) {
    return job.done >= job.total ? "Finishing" : "Separating part " + (job.done + 1) + " of " + job.total;
  }
  return job.stage === "preparing" ? "Preparing the model" : "Reading the song";
}

export function percentOf(done: number, total: number): number {
  if (!(total > 0)) return 0;
  return Math.max(0, Math.min(100, Math.round((done / total) * 100)));
}

export function megabytes(bytes: number): string {
  return Math.round(bytes / 1_000_000) + " MB";
}

export function partProblem(state: PartState, loadedSong: number): string {
  if (state.problem && (state.problemSongId === 0 || state.problemSongId === loadedSong)) return state.problem;
  return state.problem || state.modelProblem;
}

export function changePart(mix: PartChannel[], index: number, patch: Partial<PartChannel>): PartChannel[] {
  return mix.map((channel, i) => (i === index ? { ...channel, ...patch } : channel));
}

export function drumless(mix: PartChannel[]): PartChannel[] {
  return mix.map((channel, i) => ({ ...channel, solo: false, mute: i === 0 }));
}

export function drumsOnly(mix: PartChannel[]): PartChannel[] {
  return mix.map((channel, i) => ({ ...channel, solo: i === 0, mute: false }));
}

export function isDrumless(mix: PartChannel[]): boolean {
  return mix.every((c, i) => !c.solo && c.mute === (i === 0));
}

export function isDrumsOnly(mix: PartChannel[]): boolean {
  return mix.every((c, i) => !c.mute && c.solo === (i === 0));
}

export function isFlat(mix: PartChannel[]): boolean {
  return mix.every((c) => !c.mute && !c.solo && c.db === 0);
}

export function besidePart(index: number, delta: number): number {
  const at = Math.max(
    0,
    INSTRUMENTS.findIndex((x) => x.index === index),
  );
  return INSTRUMENTS[(at + delta + INSTRUMENTS.length) % INSTRUMENTS.length].index;
}
