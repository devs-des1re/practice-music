import type { BeatMark, JudgementShape, LaneInfo, VisibleNote } from "./trainer-view";
import type { CellState, GridLayout } from "./chart-edit";

export interface LaneColors {
  text: string;
  muted: string;
  dim: string;
  line: string;
  strong: string;
  row: string;
  good: string;
  goodSoft: string;
  near: string;
  bad: string;
  font: string;
}

export interface Surface {
  context: CanvasRenderingContext2D;
  width: number;
  height: number;
}

export function readColors(): LaneColors {
  const style = getComputedStyle(document.documentElement);
  const token = (name: string) => style.getPropertyValue(name).trim();
  return {
    text: token("--color-text"),
    muted: token("--color-text-muted"),
    dim: token("--color-text-dim"),
    line: token("--color-border"),
    strong: token("--color-border-strong"),
    row: token("--color-surface-raised"),
    good: token("--color-success"),
    goodSoft: token("--color-success-soft"),
    near: token("--color-warning"),
    bad: token("--color-danger"),
    font: token("--font-sans"),
  };
}

export function surfaceOf(canvas: HTMLCanvasElement): Surface | null {
  const width = canvas.clientWidth;
  const height = canvas.clientHeight;
  const context = canvas.getContext("2d");
  if (!context || width < 2 || height < 2) return null;
  const scale = window.devicePixelRatio || 1;
  const wide = Math.round(width * scale);
  const tall = Math.round(height * scale);
  if (canvas.width !== wide || canvas.height !== tall) {
    canvas.width = wide;
    canvas.height = tall;
  }
  context.setTransform(scale, 0, 0, scale, 0, 0);
  context.clearRect(0, 0, width, height);
  return { context, width, height };
}

function resultColor(result: string, colors: LaneColors): string {
  if (result === "ontime") return colors.good;
  if (result === "early" || result === "late") return colors.near;
  if (result === "missed" || result === "extra") return colors.bad;
  return colors.text;
}

function rows(surface: Surface, lanes: LaneInfo[], labelWidth: number, colors: LaneColors): number {
  const { context, width, height } = surface;
  const rowHeight = height / Math.max(1, lanes.length);
  context.font = "12px " + colors.font;
  context.textBaseline = "middle";
  lanes.forEach((lane, i) => {
    if (i % 2 === 0) {
      context.fillStyle = colors.row;
      context.fillRect(0, i * rowHeight, width, rowHeight);
    }
    context.fillStyle = colors.muted;
    context.textAlign = "left";
    context.fillText(lane.label, 8, i * rowHeight + rowHeight / 2, labelWidth - 12);
  });
  return rowHeight;
}

function upright(context: CanvasRenderingContext2D, x: number, height: number, color: string, thick: number) {
  context.fillStyle = color;
  context.fillRect(Math.round(x - thick / 2), 0, thick, height);
}

function noteShape(
  context: CanvasRenderingContext2D,
  lane: string,
  open: boolean,
  x: number,
  y: number,
  radius: number,
  color: string,
) {
  context.fillStyle = color;
  context.strokeStyle = color;
  context.lineWidth = 2.5;
  context.beginPath();
  if (["crash", "ride", "hihat", "pedal"].includes(lane)) {
    context.moveTo(x - radius, y - radius);
    context.lineTo(x + radius, y + radius);
    context.moveTo(x + radius, y - radius);
    context.lineTo(x - radius, y + radius);
    context.stroke();
    if (open) {
      context.beginPath();
      context.arc(x, y, radius * 1.5, 0, Math.PI * 2);
      context.lineWidth = 1.5;
      context.stroke();
    }
    return;
  }
  context.arc(x, y, radius, 0, Math.PI * 2);
  context.fill();
}

export interface ScrollModel {
  lanes: LaneInfo[];
  notes: VisibleNote[];
  marks: BeatMark[];
  extras: JudgementShape[];
  beat: number;
  behind: number;
  ahead: number;
}

export function drawScroll(surface: Surface, model: ScrollModel, colors: LaneColors) {
  const { context, width, height } = surface;
  const labelWidth = width < 520 ? 64 : 88;
  const rowHeight = rows(surface, model.lanes, labelWidth, colors);
  const perBeat = (width - labelWidth) / (model.behind + model.ahead);
  const lineX = labelWidth + model.behind * perBeat;
  const xOf = (beat: number) => lineX + (beat - model.beat) * perBeat;
  context.save();
  context.beginPath();
  context.rect(labelWidth, 0, width - labelWidth, height);
  context.clip();
  for (const mark of model.marks) {
    upright(context, xOf(mark.playBeat), height, mark.bar ? colors.strong : colors.line, mark.bar ? 2 : 1);
    if (mark.bar) {
      context.fillStyle = colors.dim;
      context.textAlign = "left";
      context.fillText(String(mark.bar), xOf(mark.playBeat) + 4, 9);
    }
  }
  upright(context, lineX, height, colors.text, 2);
  const radius = Math.max(3, Math.min(9, rowHeight * 0.24));
  const place = (lane: string) => model.lanes.findIndex((l) => l.id === lane);
  for (const note of model.notes) {
    const row = place(note.lane);
    if (row < 0) continue;
    const color = resultColor(note.result, colors);
    noteShape(context, note.lane, note.open, xOf(note.playBeat), (row + 0.5) * rowHeight, radius, color);
  }
  context.fillStyle = colors.bad;
  for (const extra of model.extras) {
    const row = place(extra.lane);
    if (row >= 0) context.fillRect(xOf(extra.playBeat) - 1.5, row * rowHeight + 3, 3, rowHeight - 6);
  }
  context.restore();
}

export interface OffsetModel {
  lanes: LaneInfo[];
  hits: JudgementShape[];
  matchMs: number;
  goodMs: number;
}

export function drawOffsets(surface: Surface, model: OffsetModel, colors: LaneColors) {
  const { context, width, height } = surface;
  const labelWidth = width < 520 ? 64 : 88;
  const foot = 20;
  const area = { context, width, height: height - foot };
  const rowHeight = rows(area, model.lanes, labelWidth, colors);
  const middle = labelWidth + (width - labelWidth) / 2;
  const half = (width - labelWidth) / 2 - 12;
  const reach = Math.max(1, model.matchMs);
  const good = (model.goodMs / reach) * half;
  context.fillStyle = colors.goodSoft;
  context.globalAlpha = 0.6;
  context.fillRect(middle - good, 0, good * 2, area.height);
  context.globalAlpha = 1;
  upright(context, middle, area.height, colors.text, 2);
  for (const share of [-1, -0.5, 0.5, 1]) upright(context, middle + share * half, area.height, colors.line, 1);
  context.fillStyle = colors.dim;
  context.textBaseline = "middle";
  const footY = height - foot / 2;
  context.textAlign = "left";
  context.fillText("early " + reach + " ms", labelWidth + 4, footY);
  context.textAlign = "center";
  context.fillText("on the beat", middle, footY);
  context.textAlign = "right";
  context.fillText("late " + reach + " ms", width - 4, footY);
  const timed = model.hits.filter((hit) => hit.result === "ontime" || hit.result === "early" || hit.result === "late");
  const radius = Math.max(3, Math.min(8, rowHeight * 0.2));
  model.lanes.forEach((lane, row) => {
    const mine = timed.filter((hit) => hit.lane === lane.id).slice(-12);
    mine.forEach((hit, i) => {
      const newest = i === mine.length - 1;
      context.globalAlpha = newest ? 1 : 0.25 + (0.5 * i) / mine.length;
      context.fillStyle = resultColor(hit.result, colors);
      context.beginPath();
      const x = middle + Math.max(-1, Math.min(1, hit.offsetMs / reach)) * half;
      context.arc(x, (row + 0.5) * rowHeight, newest ? radius * 1.3 : radius, 0, Math.PI * 2);
      context.fill();
    });
  });
  context.globalAlpha = 1;
}

export function drawHistogram(surface: Surface, bins: number[], colors: LaneColors) {
  const { context, width, height } = surface;
  const most = Math.max(1, ...bins);
  const step = width / Math.max(1, bins.length);
  bins.forEach((count, i) => {
    const tall = (count / most) * (height - 4);
    context.fillStyle = colors.muted;
    context.fillRect(i * step + 1, height - tall, Math.max(1, step - 2), tall);
  });
  upright(context, width / 2, height, colors.strong, 1);
  context.fillStyle = colors.line;
  context.fillRect(0, height - 1, width, 1);
}

export interface GridModel {
  lanes: LaneInfo[];
  layout: GridLayout;
  perBeat: number;
  state: (row: number, cell: number) => CellState;
  off: { lane: string; at: number }[];
  cursor: { row: number; cell: number } | null;
}

export function drawGrid(surface: Surface, model: GridModel, colors: LaneColors) {
  const { context, height } = surface;
  const { labelWidth, cellWidth, rowHeight, cells } = model.layout;
  rows(surface, model.lanes, labelWidth, colors);
  for (let cell = 0; cell <= cells; cell++) {
    const strong = cell % model.perBeat === 0;
    upright(context, labelWidth + cell * cellWidth, height, strong ? colors.strong : colors.line, strong ? 2 : 1);
  }
  context.fillStyle = colors.line;
  for (let row = 1; row < model.lanes.length; row++)
    context.fillRect(labelWidth, Math.round(row * rowHeight), cells * cellWidth, 1);
  const radius = Math.max(3, Math.min(9, Math.min(cellWidth, rowHeight) * 0.28));
  model.lanes.forEach((lane, row) => {
    for (let cell = 0; cell < cells; cell++) {
      const state = model.state(row, cell);
      if (!state) continue;
      const x = labelWidth + (cell + 0.5) * cellWidth;
      noteShape(context, lane.id, state === "open", x, (row + 0.5) * rowHeight, radius, colors.text);
    }
  });
  for (const note of model.off) {
    const row = model.lanes.findIndex((lane) => lane.id === note.lane);
    if (row < 0) continue;
    context.strokeStyle = colors.near;
    context.lineWidth = 2;
    context.beginPath();
    context.arc(labelWidth + (note.at + 0.5) * cellWidth, (row + 0.5) * rowHeight, radius, 0, Math.PI * 2);
    context.stroke();
  }
  if (model.cursor) {
    context.strokeStyle = colors.text;
    context.lineWidth = 2;
    context.strokeRect(
      labelWidth + model.cursor.cell * cellWidth + 2,
      model.cursor.row * rowHeight + 2,
      cellWidth - 4,
      rowHeight - 4,
    );
  }
}
