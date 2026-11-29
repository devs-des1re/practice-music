import { test } from "node:test";
import assert from "node:assert/strict";
import {
  addBar,
  cellAt,
  cellsInBar,
  copyBar,
  gridLayout,
  moveCursor,
  newChart,
  noteInCell,
  offGrid,
  removeBar,
  setSignature,
  toggleCell,
  type ChartData,
} from "../../src/lib/chart-edit.ts";
import {
  beatMarks,
  beatNow,
  historyText,
  lanesForChart,
  lastHitText,
  offsetText,
  regionOfBars,
  resultMap,
  tendencyText,
  visibleNotes,
} from "../../src/lib/trainer-view.ts";

const beats = (chart: ChartData) => chart.notes.map((n) => n.lane + "@" + n.beat);

test("a square adds a note, and the hi-hat goes closed, open, then away", () => {
  let chart = toggleCell(newChart(), 0, "hihat", 2, 4);
  assert.deepEqual(beats(chart), ["hihat@0.5"]);
  chart = toggleCell(chart, 0, "hihat", 2, 4);
  assert.equal(chart.notes[0].open, true);
  chart = toggleCell(chart, 0, "hihat", 2, 4);
  assert.deepEqual(chart.notes, []);
  chart = toggleCell(toggleCell(chart, 1, "kick", 0, 4), 1, "kick", 0, 4);
  assert.deepEqual(chart.notes, []);
  assert.equal(toggleCell(chart, 0, "kick", 16, 4), chart);
});

test("notes between grid lines are shown apart and kept", () => {
  let chart = toggleCell(newChart(), 0, "snare", 1, 3);
  assert.equal(offGrid(chart, 0, 4).length, 1);
  assert.equal(offGrid(chart, 0, 3).length, 0);
  assert.equal(noteInCell(chart, 0, "snare", 1, 3), 0);
  chart = toggleCell(chart, 0, "kick", 0, 4);
  assert.equal(chart.notes.length, 2);
});

test("adding, copying and removing bars moves the later notes with their bars", () => {
  let chart = toggleCell(newChart(), 0, "kick", 0, 4);
  chart = toggleCell(chart, 1, "snare", 4, 4);
  assert.deepEqual(beats(addBar(chart, 0)), ["kick@0", "snare@9"]);
  assert.deepEqual(beats(copyBar(chart, 0)), ["kick@0", "kick@4", "snare@9"]);
  assert.deepEqual(beats(removeBar(chart, 0)), ["snare@1"]);
  assert.deepEqual(
    copyBar(chart, 0).bars.map((b) => b.start),
    [0, 4, 8],
  );
  const one = removeBar(chart, 0);
  assert.equal(removeBar(one, 0), one);
});

test("a new time signature applies from that bar and drops notes that no longer fit", () => {
  let chart = toggleCell(newChart(), 0, "kick", 14, 4);
  chart = toggleCell(chart, 1, "snare", 0, 4);
  const short = setSignature(chart, 0, "3/4");
  assert.deepEqual(
    short.bars.map((b) => [b.start, b.beats, b.signature]),
    [
      [0, 3, "3/4"],
      [3, 3, "3/4"],
    ],
  );
  assert.deepEqual(beats(short), ["snare@3"]);
  const later = setSignature(chart, 1, "7/8");
  assert.equal(later.bars[0].beats, 4);
  assert.equal(later.bars[1].beats, 3.5);
  assert.equal(cellsInBar(later.bars[1], 4), 14);
  assert.equal(cellsInBar(later.bars[1], 3), 11);
});

test("the grid knows which square was clicked and where the keys go", () => {
  const layout = gridLayout(888, 90, 9, 16);
  assert.deepEqual(cellAt(layout, 88 + 50 * 2 + 1, 25), { row: 2, cell: 2 });
  assert.equal(cellAt(layout, 20, 25), null);
  assert.equal(cellAt(layout, 887, 95), null);
  assert.deepEqual(moveCursor({ row: 0, cell: 15 }, "ArrowRight", 9, 16), { row: 0, cell: 15 });
  assert.deepEqual(moveCursor({ row: 0, cell: 3 }, "ArrowDown", 9, 16), { row: 1, cell: 3 });
  assert.equal(moveCursor({ row: 0, cell: 3 }, "a", 9, 16), null);
});

const lanes = [
  { id: "snare", label: "Snare", pad: "snare" },
  { id: "kick", label: "Kick", pad: "kick" },
];

test("a looped region repeats its notes and colours the ones already judged", () => {
  let chart = toggleCell(newChart(), 1, "kick", 0, 4);
  chart = toggleCell(chart, 0, "snare", 0, 4);
  const region = regionOfBars(chart, 2, 2, true);
  assert.deepEqual(region, { start: 4, length: 4, loop: true });
  const judged = { seq: 1, lane: "kick", playBeat: 4, chartBeat: 4, offsetMs: 3, result: "ontime", pass: 1 };
  const shown = visibleNotes(chart, region, -1, 9, resultMap([judged]));
  assert.deepEqual(
    shown.map((n) => n.lane + " " + n.playBeat + " " + n.result),
    ["kick 0 ", "kick 4 ontime", "kick 8 "],
  );
  assert.equal(visibleNotes(chart, { ...region, loop: false }, -1, 9, new Map()).length, 1);
  assert.deepEqual(
    beatMarks(chart, region, 3, 5).map((m) => [m.playBeat, m.bar]),
    [
      [3, 0],
      [4, 2],
      [5, 0],
    ],
  );
  assert.deepEqual(
    lanesForChart(toggleCell(newChart(), 0, "kick", 0, 4), lanes).map((l) => l.id),
    ["kick"],
  );
});

test("results are written in plain words", () => {
  assert.equal(offsetText(-12.4), "12 ms early");
  assert.equal(offsetText(0.2), "right on the beat");
  const hit = { seq: 1, lane: "snare", playBeat: 0, chartBeat: 0, offsetMs: 41, result: "late", pass: 0 };
  assert.equal(lastHitText([hit], lanes), "Snare: 41 ms late");
  assert.equal(lastHitText([{ ...hit, result: "missed" }], lanes), "Missed: Snare");
  const total = {
    lane: "",
    hits: 4,
    onTime: 4,
    early: 0,
    late: 0,
    missed: 0,
    extra: 0,
    meanMs: -9,
    spreadMs: 6,
    accuracy: 100,
  };
  assert.equal(tendencyText(total), "On average you play 9 ms early. Your hits vary by about 6 ms.");
  assert.equal(tendencyText({ ...total, onTime: 0 }), "");
  const record = { at: 1, mode: "chart", name: "Beat", level: "normal", speedPercent: 80, accuracy: 0 };
  assert.equal(
    historyText({ ...record, onTime: 0, early: 0, late: 0, missed: 3, extra: 2, meanMs: 0 }),
    "Beat at 80%: 0% on time, no hits near a note",
  );
});

test("the view only moves while the click or song is running", () => {
  assert.equal(beatNow(2, 500, "running", 1000, 1100), 2.2);
  assert.equal(beatNow(2, 500, "paused", 1000, 1100), 2);
  assert.equal(beatNow(2, 500, "running", 1000, 9000), 2.6);
});
