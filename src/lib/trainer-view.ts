import type { ChartData } from "./chart-edit";

export interface LaneInfo {
  id: string;
  label: string;
  pad: string;
}

export interface JudgementShape {
  seq: number;
  lane: string;
  playBeat: number;
  chartBeat: number;
  offsetMs: number;
  result: string;
  pass: number;
}

export interface TotalShape {
  lane: string;
  hits: number;
  onTime: number;
  early: number;
  late: number;
  missed: number;
  extra: number;
  meanMs: number;
  spreadMs: number;
  accuracy: number;
}

export interface RecordShape {
  at: number;
  mode: string;
  name: string;
  level: string;
  speedPercent: number;
  accuracy: number;
  onTime: number;
  early: number;
  late: number;
  missed: number;
  extra: number;
  meanMs: number;
}

export interface VisibleNote {
  lane: string;
  playBeat: number;
  open: boolean;
  result: string;
}

export interface BeatMark {
  playBeat: number;
  bar: number;
}

export interface LaneRow {
  id: string;
  label: string;
  accuracy: string;
  timing: string;
  counts: string;
}

export function phaseIsActive(phase: string): boolean {
  return ["waiting", "running", "paused", "calibrating"].includes(phase);
}

export function offsetText(ms: number): string {
  const rounded = Math.round(ms);
  if (rounded === 0) return "right on the beat";
  return Math.abs(rounded) + " ms " + (rounded < 0 ? "early" : "late");
}

export function tendencyText(total: TotalShape): string {
  if (total.onTime + total.early + total.late === 0) return "";
  const spread = "Your hits vary by about " + Math.round(total.spreadMs) + " ms.";
  if (Math.abs(total.meanMs) < 5) return "On average you are right on the beat. " + spread;
  const way = total.meanMs < 0 ? "early" : "late";
  return "On average you play " + Math.round(Math.abs(total.meanMs)) + " ms " + way + ". " + spread;
}

export function laneName(lanes: LaneInfo[], id: string): string {
  return lanes.find((lane) => lane.id === id)?.label ?? id;
}

export function lastHitText(recent: JudgementShape[], lanes: LaneInfo[]): string {
  const last = recent[recent.length - 1];
  if (!last) return "";
  const name = laneName(lanes, last.lane);
  if (last.result === "missed") return "Missed: " + name;
  if (last.result === "extra") return "Extra hit: " + name;
  if (last.result === "ontime") return name + ": on time, " + offsetText(last.offsetMs);
  return name + ": " + offsetText(last.offsetMs);
}

export function countsText(total: TotalShape, chartMode: boolean): string {
  const parts = ["On time " + total.onTime, "Early " + total.early, "Late " + total.late];
  if (chartMode) parts.push("Missed " + total.missed);
  parts.push((chartMode ? "Extra " : "Off the grid ") + total.extra);
  return parts.join("   ");
}

export function laneRows(stats: TotalShape[], lanes: LaneInfo[]): LaneRow[] {
  return stats.map((row) => {
    const timed = row.onTime + row.early + row.late;
    const counts = [];
    if (row.missed) counts.push(row.missed + " missed");
    if (row.extra) counts.push(row.extra + " extra");
    return {
      id: row.lane,
      label: laneName(lanes, row.lane),
      accuracy: Math.round(row.accuracy) + "%",
      timing: timed ? offsetText(row.meanMs) + ", within " + Math.round(row.spreadMs) + " ms" : "no timed hits",
      counts: counts.join(", "),
    };
  });
}

export function historyText(record: RecordShape): string {
  const kind = record.mode === "chart" ? " at " + Math.round(record.speedPercent) + "%" : "";
  const timed = record.onTime + record.early + record.late;
  const average = timed ? ", average " + offsetText(record.meanMs) : ", no hits near a note";
  return record.name + kind + ": " + Math.round(record.accuracy) + "% on time" + average;
}

export function lanesForChart(chart: ChartData | null, lanes: LaneInfo[]): LaneInfo[] {
  if (!chart) return lanes;
  const used = new Set(chart.notes.map((note) => note.lane));
  const found = lanes.filter((lane) => used.has(lane.id));
  return found.length ? found : lanes;
}

export function resultKey(lane: string, playBeat: number): string {
  return lane + "@" + Math.round(playBeat * 100);
}

export function resultMap(recent: JudgementShape[]): Map<string, string> {
  const out = new Map<string, string>();
  for (const item of recent) {
    if (item.result !== "extra") out.set(resultKey(item.lane, item.playBeat), item.result);
  }
  return out;
}

export interface Region {
  start: number;
  length: number;
  loop: boolean;
}

function passes(region: Region, from: number, to: number): number[] {
  if (region.length <= 0) return [];
  if (!region.loop) return [0];
  const out: number[] = [];
  const last = Math.floor(to / region.length);
  for (let pass = Math.max(0, Math.floor(from / region.length)); pass <= last && out.length < 64; pass++)
    out.push(pass);
  return out;
}

export function visibleNotes(
  chart: ChartData,
  region: Region,
  from: number,
  to: number,
  results: Map<string, string>,
): VisibleNote[] {
  const out: VisibleNote[] = [];
  for (const pass of passes(region, from, to)) {
    for (const note of chart.notes) {
      const inside = note.beat >= region.start - 0.0001 && note.beat < region.start + region.length - 0.0001;
      const playBeat = pass * region.length + note.beat - region.start;
      if (!inside || playBeat < from || playBeat > to) continue;
      const result = results.get(resultKey(note.lane, playBeat)) ?? "";
      out.push({ lane: note.lane, playBeat, open: note.open, result });
    }
  }
  return out;
}

export function beatMarks(chart: ChartData, region: Region, from: number, to: number): BeatMark[] {
  const out: BeatMark[] = [];
  for (const pass of passes(region, from, to)) {
    for (let index = 0; index < chart.bars.length; index++) {
      const bar = chart.bars[index];
      if (bar.start < region.start - 0.0001 || bar.start >= region.start + region.length - 0.0001) continue;
      for (let beat = 0; beat < bar.beats - 0.0001; beat++) {
        const playBeat = pass * region.length + bar.start + beat - region.start;
        if (playBeat >= from && playBeat <= to) out.push({ playBeat, bar: beat === 0 ? index + 1 : 0 });
      }
    }
  }
  return out;
}

export function regionOfBars(chart: ChartData, fromBar: number, toBar: number, loop: boolean): Region {
  const count = chart.bars.length;
  if (count === 0) return { start: 0, length: 0, loop };
  const first = fromBar >= 1 && fromBar <= count ? fromBar : 1;
  const last = toBar >= first && toBar <= count ? toBar : count;
  const start = chart.bars[first - 1].start;
  return { start, length: chart.bars[last - 1].start + chart.bars[last - 1].beats - start, loop };
}

export function beatNow(playBeat: number, msPerBeat: number, phase: string, receivedAt: number, now: number): number {
  const moving = phase === "running" || phase === "calibrating";
  if (!moving || msPerBeat <= 0) return playBeat;
  return playBeat + Math.min(300, Math.max(0, now - receivedAt)) / msPerBeat;
}
