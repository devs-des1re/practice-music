import { test } from "node:test";
import assert from "node:assert/strict";
import {
  INSTRUMENTS,
  besidePart,
  changePart,
  drumless,
  drumsOnly,
  flatParts,
  isDrumless,
  isDrumsOnly,
  isFlat,
  jobText,
  megabytes,
  noParts,
  partProblem,
  partView,
  percentOf,
  type PartState,
} from "../../src/lib/instrument-model.ts";

function state(patch: Partial<PartState>): PartState {
  return { ...noParts(), ...patch };
}

const busy = { running: true, songId: 4, title: "Four", stage: "separating", done: 2, total: 9 };

test("the panel asks for the one next step", () => {
  assert.equal(partView(noParts(), 0), "download");
  assert.equal(partView(state({ downloading: true }), 3), "downloading");
  assert.equal(partView(state({ modelReady: true }), 0), "no-song");
  assert.equal(partView(state({ modelReady: true }), 3), "separate");
  assert.equal(partView(state({ modelReady: true, job: busy }), 3), "working");
});

test("separated instruments show only for the song that is loaded", () => {
  const song = { songId: 3, ready: true, loading: false, active: true, mix: flatParts() };
  assert.equal(partView(state({ song }), 3), "mixer");
  assert.equal(partView(state({ song, job: busy }), 3), "mixer");
  assert.equal(partView(state({ modelReady: true, song }), 8), "separate");
  assert.equal(partView(state({ modelReady: true, song }), 0), "no-song");
  assert.equal(partView(state({ song: { ...song, active: false, loading: true } }), 3), "loading");
});

test("progress is described in plain words", () => {
  assert.equal(jobText({ ...busy, stage: "reading", total: 0 }), "Reading the song");
  assert.equal(jobText({ ...busy, stage: "preparing" }), "Preparing the model");
  assert.equal(jobText(busy), "Separating part 3 of 9");
  assert.equal(jobText({ ...busy, done: 9 }), "Finishing");
  assert.equal(percentOf(2, 9), 22);
  assert.equal(percentOf(1, 0), 0);
  assert.equal(percentOf(20, 10), 100);
  assert.equal(megabytes(136428532), "136 MB");
});

test("a problem with another song or the download is still shown", () => {
  assert.equal(partProblem(state({ problem: "song broke", problemSongId: 3 }), 3), "song broke");
  assert.equal(partProblem(state({ modelProblem: "download broke" }), 3), "download broke");
  assert.equal(partProblem(noParts(), 3), "");
});

test("every instrument has one strip, drums first", () => {
  assert.equal(INSTRUMENTS[0].label, "Drums");
  assert.deepEqual(INSTRUMENTS.map((x) => x.index).sort(), [0, 1, 2, 3, 4, 5]);
  assert.equal(besidePart(0, -1), 2);
  assert.equal(besidePart(1, 1), 4);
});

test("no drums and drums only keep the levels that were set", () => {
  const set = changePart(flatParts(), 1, { db: -6 });
  assert.ok(!isFlat(set));
  const without = drumless(set);
  assert.ok(isDrumless(without) && !isDrumsOnly(without));
  assert.equal(without[1].db, -6);
  const only = drumsOnly(without);
  assert.ok(isDrumsOnly(only) && !isDrumless(only));
  assert.ok(isFlat(flatParts()));
});
