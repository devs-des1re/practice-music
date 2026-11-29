export interface ChartNote {
  beat: number;
  lane: string;
  open: boolean;
  velocity: number;
}

export interface ChartBar {
  start: number;
  beats: number;
  signature: string;
}

export interface ChartData {
  id: string;
  name: string;
  source: string;
  bpm: number;
  bars: ChartBar[];
  notes: ChartNote[];
  warnings: string[];
}

export interface GridLayout {
  labelWidth: number;
  cellWidth: number;
  rowHeight: number;
  cells: number;
  rows: number;
}

export type CellState = "" | "on" | "open";

const NEAR = 0.01;

export function signatureChoices(): string[] {
  return ["4/4", "3/4", "2/4", "5/4", "6/8", "7/8", "12/8"];
}

export function gridChoices(): { value: string; label: string }[] {
  return [
    { value: "2", label: "8th notes" },
    { value: "4", label: "16th notes" },
    { value: "3", label: "8th note triplets" },
    { value: "6", label: "16th note triplets" },
    { value: "8", label: "32nd notes" },
  ];
}

export function signatureBeats(signature: string): number {
  const [count, unit] = signature.split("/").map(Number);
  return count > 0 && unit > 0 ? (count * 4) / unit : 4;
}

export function newChart(): ChartData {
  return {
    id: "",
    name: "New chart",
    source: "grid",
    bpm: 90,
    bars: [
      { start: 0, beats: 4, signature: "4/4" },
      { start: 4, beats: 4, signature: "4/4" },
    ],
    notes: [],
    warnings: [],
  };
}

export function cellsInBar(bar: ChartBar, perBeat: number): number {
  return Math.max(1, Math.ceil(bar.beats * perBeat - NEAR));
}

function inBar(note: ChartNote, bar: ChartBar): boolean {
  return note.beat >= bar.start - NEAR / 10 && note.beat < bar.start + bar.beats - NEAR / 10;
}

function ordered(notes: ChartNote[]): ChartNote[] {
  return notes.slice().sort((a, b) => a.beat - b.beat || a.lane.localeCompare(b.lane));
}

export function noteInCell(chart: ChartData, barIndex: number, lane: string, cell: number, perBeat: number): number {
  const bar = chart.bars[barIndex];
  if (!bar) return -1;
  const beat = bar.start + cell / perBeat;
  return chart.notes.findIndex((note) => note.lane === lane && Math.abs(note.beat - beat) < NEAR);
}

export function cellState(note: ChartNote | undefined): CellState {
  if (!note) return "";
  return note.open ? "open" : "on";
}

export function toggleCell(chart: ChartData, barIndex: number, lane: string, cell: number, perBeat: number): ChartData {
  const bar = chart.bars[barIndex];
  if (!bar || cell < 0 || cell >= cellsInBar(bar, perBeat)) return chart;
  const found = noteInCell(chart, barIndex, lane, cell, perBeat);
  if (found < 0) {
    const added = { beat: bar.start + cell / perBeat, lane, open: false, velocity: 90 };
    return { ...chart, notes: ordered(chart.notes.concat([added])) };
  }
  const note = chart.notes[found];
  if (lane === "hihat" && !note.open) {
    return { ...chart, notes: chart.notes.map((n, i) => (i === found ? { ...n, open: true } : n)) };
  }
  return { ...chart, notes: chart.notes.filter((_, i) => i !== found) };
}

export function offGrid(chart: ChartData, barIndex: number, perBeat: number): ChartNote[] {
  const bar = chart.bars[barIndex];
  if (!bar) return [];
  return chart.notes.filter((note) => {
    if (!inBar(note, bar)) return false;
    const cell = (note.beat - bar.start) * perBeat;
    return Math.abs(cell - Math.round(cell)) / perBeat >= NEAR;
  });
}

function relaid(chart: ChartData, pieces: { bar: ChartBar; notes: ChartNote[] }[]): ChartData {
  let start = 0;
  const bars: ChartBar[] = [];
  const notes: ChartNote[] = [];
  for (const piece of pieces) {
    bars.push({ ...piece.bar, start });
    for (const note of piece.notes) {
      const offset = note.beat - piece.bar.start;
      if (offset < piece.bar.beats - NEAR / 10) notes.push({ ...note, beat: start + offset });
    }
    start += piece.bar.beats;
  }
  return { ...chart, bars, notes: ordered(notes) };
}

function split(chart: ChartData) {
  return chart.bars.map((bar) => ({ bar, notes: chart.notes.filter((note) => inBar(note, bar)) }));
}

export function addBar(chart: ChartData, after: number): ChartData {
  const pieces = split(chart);
  const model = chart.bars[after] ?? chart.bars[chart.bars.length - 1];
  pieces.splice(after + 1, 0, { bar: { ...model }, notes: [] });
  return relaid(chart, pieces);
}

export function copyBar(chart: ChartData, index: number): ChartData {
  const pieces = split(chart);
  if (!pieces[index]) return chart;
  pieces.splice(index + 1, 0, { bar: { ...pieces[index].bar }, notes: pieces[index].notes.slice() });
  return relaid(chart, pieces);
}

export function removeBar(chart: ChartData, index: number): ChartData {
  if (chart.bars.length <= 1 || !chart.bars[index]) return chart;
  const pieces = split(chart);
  pieces.splice(index, 1);
  return relaid(chart, pieces);
}

export function setSignature(chart: ChartData, index: number, signature: string): ChartData {
  const first = chart.bars[index];
  if (!first || first.signature === signature) return chart;
  const pieces = split(chart);
  for (let i = index; i < pieces.length && chart.bars[i].signature === first.signature; i++) {
    const length = signatureBeats(signature);
    const old = pieces[i].bar;
    pieces[i] = {
      bar: { start: old.start, beats: length, signature },
      notes: pieces[i].notes.filter((note) => note.beat - old.start < length - NEAR / 10),
    };
  }
  return relaid(chart, pieces);
}

export function gridLayout(width: number, height: number, rows: number, cells: number): GridLayout {
  const labelWidth = width < 520 ? 64 : 88;
  return {
    labelWidth,
    cellWidth: Math.max(1, width - labelWidth) / Math.max(1, cells),
    rowHeight: height / Math.max(1, rows),
    cells,
    rows,
  };
}

export function cellAt(layout: GridLayout, x: number, y: number): { row: number; cell: number } | null {
  if (x < layout.labelWidth || y < 0) return null;
  const row = Math.floor(y / layout.rowHeight);
  const cell = Math.floor((x - layout.labelWidth) / layout.cellWidth);
  return row < layout.rows && cell < layout.cells ? { row, cell } : null;
}

export function moveCursor(
  cursor: { row: number; cell: number },
  key: string,
  rows: number,
  cells: number,
): { row: number; cell: number } | null {
  const moves: Record<string, [number, number]> = {
    ArrowUp: [-1, 0],
    ArrowDown: [1, 0],
    ArrowLeft: [0, -1],
    ArrowRight: [0, 1],
  };
  const move = moves[key];
  if (!move) return null;
  return {
    row: Math.min(rows - 1, Math.max(0, cursor.row + move[0])),
    cell: Math.min(cells - 1, Math.max(0, cursor.cell + move[1])),
  };
}
