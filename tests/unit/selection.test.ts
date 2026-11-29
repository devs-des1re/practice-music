import { test } from "node:test";
import assert from "node:assert/strict";
import {
  binName,
  nameSongs,
  nothingPicked,
  pickAll,
  pickClick,
  pickKeep,
  pickOne,
  pickStep,
  pickedInOrder,
} from "../../src/lib/selection.ts";

const order = [10, 20, 30, 40, 50];
const sorted = (ids: number[]) => ids.slice().sort((a, b) => a - b);

test("a plain click selects only that song", () => {
  const state = pickClick(pickAll(nothingPicked(), order), order, 30, false, false);
  assert.deepEqual(state, pickOne(30));
});

test("ctrl click adds one song and takes it off again", () => {
  let state = pickClick(pickOne(10), order, 30, true, false);
  assert.deepEqual(sorted(state.ids), [10, 30]);
  assert.equal(state.focus, 30);
  state = pickClick(state, order, 30, true, false);
  assert.deepEqual(state.ids, [10]);
  assert.equal(state.focus, 10);
  assert.deepEqual(pickClick(state, order, 10, true, false).ids, []);
});

test("shift click selects the range from the starting song, in either direction", () => {
  const down = pickClick(pickOne(20), order, 40, false, true);
  assert.deepEqual(down.ids, [20, 30, 40]);
  const back = pickClick(down, order, 10, false, true);
  assert.deepEqual(back.ids, [10, 20]);
  assert.equal(back.anchor, 20);
});

test("ctrl shift click keeps what was picked and adds a range", () => {
  let state = pickClick(pickOne(10), order, 30, true, false);
  state = pickClick(state, order, 50, true, true);
  assert.deepEqual(sorted(state.ids), [10, 30, 40, 50]);
});

test("shift click with nothing picked selects just that song", () => {
  assert.deepEqual(pickClick(nothingPicked(), order, 30, false, true), pickOne(30));
});

test("arrows move the selection and shift arrows grow and shrink it", () => {
  let state = pickStep(nothingPicked(), order, 1, false);
  assert.deepEqual(state.ids, [10]);
  state = pickStep(state, order, 1, true);
  state = pickStep(state, order, 1, true);
  assert.deepEqual(state.ids, [10, 20, 30]);
  state = pickStep(state, order, -1, true);
  assert.deepEqual(state.ids, [10, 20]);
  assert.deepEqual(pickStep(state, order, 1, false).ids, [30]);
  assert.deepEqual(pickStep(pickOne(50), order, 1, false).ids, [50]);
  assert.deepEqual(pickStep(pickOne(10), [], 1, false).ids, []);
});

test("select all takes every song shown and keeps the place", () => {
  const state = pickAll(pickOne(30), order);
  assert.deepEqual(state.ids, order);
  assert.equal(state.focus, 30);
});

test("songs that leave the list leave the selection", () => {
  const state = pickAll(pickOne(30), order);
  assert.equal(pickKeep(state, order), state);
  const fewer = pickKeep(state, [10, 20]);
  assert.deepEqual(fewer.ids, [10, 20]);
  assert.equal(fewer.focus, 10);
  assert.deepEqual(pickKeep(state, []), nothingPicked());
});

test("bulk actions run in the order the list shows", () => {
  const state = pickClick(pickOne(40), order, 10, true, false);
  assert.deepEqual(pickedInOrder(state, order), [10, 40]);
});

test("a confirmation names a few songs and counts the rest", () => {
  assert.equal(nameSongs(["A"]), "A");
  assert.equal(nameSongs(["A", "B"]), "A and B");
  assert.equal(nameSongs(["A", "B", "C"]), "A, B and C");
  assert.equal(nameSongs(["A", "B", "C", "D", "E", "F"]), "A, B, C, D and 2 more");
});

test("the bin is called what the system calls it", () => {
  assert.equal(binName("Mozilla/5.0 (Windows NT 10.0; Win64; x64)"), "Recycle Bin");
  assert.equal(binName("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)"), "Trash");
  assert.equal(binName("Mozilla/5.0 (X11; Linux x86_64)"), "Trash");
});
