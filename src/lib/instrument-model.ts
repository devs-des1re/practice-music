export interface PartChannel {
  db: number;
  mute: boolean;
  solo: boolean;
}

export interface SeparationChoices {
  drums: boolean;
  vocals: boolean;
  engine: string;
  device: string;
}

export interface PartJob {
  running: boolean;
  songId: number;
  title: string;
  stage: string;
  done: number;
  total: number;
  percent: number;
  ready: number[][];
  engine: string;
  backend: string;
}

export interface QueuedSong {
  songId: number;
  title: string;
}

export interface PartSong {
  songId: number;
  ready: boolean;
  loading: boolean;
  active: boolean;
  partial: boolean;
  parts: string[];
  mix: PartChannel[];
  hasKit: boolean;
  hasVocals: boolean;
}

export interface EngineChoices {
  fast: boolean;
  builtin: boolean;
  drums: boolean;
  vocals: boolean;
  cloud: boolean;
}

export interface PartState {
  modelReady: boolean;
  modelBytes: number;
  downloading: boolean;
  downloaded: number;
  modelProblem: string;
  tools: EngineChoices;
  options: SeparationChoices;
  job: PartJob;
  queue: QueuedSong[];
  queuePaused: boolean;
  problem: string;
  notice: string;
  notices: number;
  problemSongId: number;
  finished: number;
  finishedTitle: string;
  song: PartSong;
}

export type PartView = "mixer" | "loading" | "waiting" | "install" | "no-song" | "setup";

export interface PartSlot {
  id: string;
  label: string;
  tone: string;
}

export const PART_SLOTS: PartSlot[] = [
  { id: "kick", label: "Kick", tone: "7" },
  { id: "snare", label: "Snare", tone: "7" },
  { id: "toms", label: "Toms", tone: "7" },
  { id: "hh", label: "Hi-hat", tone: "7" },
  { id: "ride", label: "Ride", tone: "7" },
  { id: "crash", label: "Crash", tone: "7" },
  { id: "kitrest", label: "Kit rest", tone: "7" },
  { id: "drums", label: "Drums", tone: "7" },
  { id: "bass", label: "Bass", tone: "4" },
  { id: "guitar", label: "Guitar", tone: "3" },
  { id: "piano", label: "Piano", tone: "6" },
  { id: "vocals", label: "Vocals", tone: "5" },
  { id: "other", label: "Other", tone: "1" },
];

const DRUM_PARTS = ["kick", "snare", "toms", "hh", "ride", "crash", "kitrest", "drums"];

export const PART_KEY_EVENT = "pm:instrument-key";

const SILENT: PartChannel = { db: 0, mute: false, solo: false };

function isDrumPart(id: string): boolean {
  return DRUM_PARTS.includes(id);
}

export function partLabel(id: string): string {
  return PART_SLOTS.find((slot) => slot.id === id)?.label ?? id;
}

export function flatParts(count: number): PartChannel[] {
  return Array.from({ length: count }, () => ({ ...SILENT }));
}

export function noParts(): PartState {
  return {
    modelReady: false,
    modelBytes: 0,
    downloading: false,
    downloaded: 0,
    modelProblem: "",
    tools: { fast: false, builtin: false, drums: false, vocals: false, cloud: false },
    options: { drums: false, vocals: false, engine: "auto", device: "auto" },
    job: {
      running: false,
      songId: 0,
      title: "",
      stage: "",
      done: 0,
      total: 0,
      percent: 0,
      ready: [],
      engine: "",
      backend: "",
    },
    queue: [],
    queuePaused: false,
    problem: "",
    notice: "",
    notices: 0,
    problemSongId: 0,
    finished: 0,
    finishedTitle: "",
    song: {
      songId: 0,
      ready: false,
      loading: false,
      active: false,
      partial: false,
      parts: [],
      mix: [],
      hasKit: false,
      hasVocals: false,
    },
  };
}

function isQueued(state: PartState, songId: number): boolean {
  return (state.job.running && state.job.songId === songId) || state.queue.some((item) => item.songId === songId);
}

export function partView(state: PartState, loadedSong: number): PartView {
  const mine = loadedSong > 0 && state.song.songId === loadedSong;
  if (mine && state.song.active) return "mixer";
  if (mine && state.song.loading) return "loading";
  if (loadedSong > 0 && isQueued(state, loadedSong)) return "waiting";
  if (!state.modelReady) return "install";
  return loadedSong > 0 ? "setup" : "no-song";
}

export function shownSlots(parts: string[]): PartSlot[] {
  return PART_SLOTS.filter((slot) => parts.includes(slot.id));
}

export function channelOf(parts: string[], mix: PartChannel[], id: string): PartChannel {
  return mix[parts.indexOf(id)] ?? SILENT;
}

export function jobText(job: PartJob): string {
  if (job.stage === "separating") {
    if (job.total > 0 && job.done >= job.total) return "Finishing";
    return "Separating, " + Math.round(job.percent) + "% done";
  }
  if (job.stage === "cloud") return "Starting the cloud graphics card";
  return job.stage === "preparing" ? "Loading the models" : "Reading the song";
}

export function jobDevice(job: PartJob): string {
  if (!job.backend) return "";
  if (job.engine === "cloud") return "on " + job.backend.replace(/, CUDA\d*$/, "");
  return job.backend === "CPU" ? "on the processor" : "on the graphics card (" + job.backend + ")";
}

export interface ReadySpan {
  left: number;
  width: number;
}

export function readySpans(ready: number[][], seconds: number): ReadySpan[] {
  if (!(seconds > 0)) return [];
  return ready.map(([start, end]) => {
    const left = Math.max(0, Math.min(100, (start / seconds) * 100));
    return { left, width: Math.max(0, Math.min(100, (end / seconds) * 100) - left) };
  });
}

export function durationText(seconds: number): string {
  if (seconds < 90) return "about " + Math.max(5, Math.round(seconds / 5) * 5) + " seconds";
  return "about " + Math.round(seconds / 60) + " minutes";
}

export interface EstimateShape {
  known: boolean;
  seconds: number;
  engine: string;
  drumsOnly: boolean;
  problem: string;
  alreadyHas: boolean;
  gpu: string;
  cost: number;
}

export function estimateText(estimate: EstimateShape | null, choices: SeparationChoices): string {
  if (!estimate) return "";
  if (estimate.alreadyHas) return "This song is already split this way.";
  if (estimate.problem) return estimate.problem;
  const engine = estimate.engine === "builtin" ? "built-in engine" : "fast engine";
  const took = estimate.known
    ? "It should take " + durationText(estimate.seconds) + " with the " + engine + " on this computer."
    : "Uses the " + engine + ". This kind of split has not been timed on this computer yet.";
  const extra =
    choices.drums && !estimate.drumsOnly
      ? " Splitting the drums is the slow step, often longer than the song itself."
      : "";
  const slow =
    estimate.engine === "builtin"
      ? " The built-in engine needs about 4 GB of free memory for a short while."
      : choices.device === "cpu" && (choices.drums || choices.vocals)
        ? " On the processor alone, the extra splits can take many times the length of the song."
        : "";
  return took + extra + slow;
}

export function percentOf(done: number, total: number): number {
  if (!(total > 0)) return 0;
  return Math.max(0, Math.min(100, Math.round((done / total) * 100)));
}

export function megabytes(bytes: number): string {
  return Math.round(bytes / 1_000_000) + " MB";
}

export function changePart(
  parts: string[],
  mix: PartChannel[],
  id: string,
  patch: Partial<PartChannel>,
): PartChannel[] {
  return mix.map((channel, i) => (parts[i] === id ? { ...channel, ...patch } : channel));
}

export function drumless(parts: string[], mix: PartChannel[]): PartChannel[] {
  return mix.map((channel, i) => ({ ...channel, solo: false, mute: isDrumPart(parts[i]) }));
}

export function drumsOnly(parts: string[], mix: PartChannel[]): PartChannel[] {
  return mix.map((channel, i) => ({ ...channel, solo: isDrumPart(parts[i]), mute: false }));
}

export function isDrumless(parts: string[], mix: PartChannel[]): boolean {
  return mix.length > 0 && mix.every((c, i) => !c.solo && c.mute === isDrumPart(parts[i]));
}

export function isDrumsOnly(parts: string[], mix: PartChannel[]): boolean {
  return mix.length > 0 && mix.every((c, i) => !c.mute && c.solo === isDrumPart(parts[i]));
}

export function isFlat(mix: PartChannel[]): boolean {
  return mix.every((c) => !c.mute && !c.solo && c.db === 0);
}

export function chosenPart(parts: string[], wanted: string): string {
  if (parts.includes(wanted)) return wanted;
  return shownSlots(parts)[0]?.id ?? "";
}

export function besidePart(parts: string[], id: string, delta: number): string {
  const slots = shownSlots(parts);
  if (slots.length === 0) return "";
  const at = Math.max(
    0,
    slots.findIndex((slot) => slot.id === chosenPart(parts, id)),
  );
  return slots[(at + delta + slots.length) % slots.length].id;
}
