import { test } from "node:test";
import assert from "node:assert/strict";
import {
  PART_SLOTS,
  besidePart,
  changePart,
  channelOf,
  chosenPart,
  drumless,
  drumsOnly,
  durationText,
  estimateText,
  flatParts,
  isDrumless,
  isDrumsOnly,
  isFlat,
  jobDevice,
  jobText,
  megabytes,
  noParts,
  partProblem,
  partView,
  percentOf,
  readySpans,
  shownSlots,
  type PartState,
} from "../../src/lib/instrument-model.ts";

function state(patch: Partial<PartState>): PartState {
  return { ...noParts(), ...patch };
}

const six = ["drums", "bass", "other", "vocals", "guitar", "piano"];
const kit = ["bass", "other", "vocals", "guitar", "piano", "kick", "snare", "toms", "hh", "ride", "crash", "kitrest"];
const busy = { ...noParts().job, running: true, songId: 4, title: "Four", stage: "separating", done: 2, total: 7 };

test("the panel asks for the one next step", () => {
  assert.equal(partView(noParts(), 0), "install");
  assert.equal(partView(state({ modelReady: true }), 0), "no-song");
  assert.equal(partView(state({ modelReady: true }), 3), "setup");
  assert.equal(partView(state({ modelReady: true, job: busy }), 4), "waiting");
  assert.equal(partView(state({ modelReady: true, job: busy }), 3), "setup");
  assert.equal(partView(state({ modelReady: true, queue: [{ songId: 3, title: "Three" }] }), 3), "waiting");
});

test("separated instruments show only for the song that is loaded", () => {
  const song = { ...noParts().song, songId: 3, ready: true, active: true, parts: six, mix: flatParts(6) };
  assert.equal(partView(state({ song }), 3), "mixer");
  assert.equal(partView(state({ song, job: { ...busy, songId: 3 } }), 3), "mixer");
  assert.equal(partView(state({ modelReady: true, song }), 8), "setup");
  assert.equal(partView(state({ modelReady: true, song }), 0), "no-song");
  assert.equal(partView(state({ song: { ...song, active: false, loading: true } }), 3), "loading");
});

test("progress is described in plain words", () => {
  assert.equal(jobText({ ...busy, stage: "reading" }), "Reading the song");
  assert.equal(jobText({ ...busy, stage: "preparing" }), "Loading the models");
  assert.equal(jobText({ ...busy, percent: 41.4 }), "Separating, 41% done");
  assert.equal(jobText({ ...busy, done: 7 }), "Finishing");
  assert.equal(jobDevice(busy), "");
  assert.equal(jobDevice({ ...busy, backend: "CPU" }), "on the processor");
  assert.equal(jobDevice({ ...busy, backend: "Vulkan0" }), "on the graphics card (Vulkan0)");
  assert.equal(percentOf(2, 9), 22);
  assert.equal(percentOf(20, 10), 100);
  assert.equal(megabytes(136428532), "136 MB");
});

test("finished stretches are drawn as part of the song", () => {
  assert.deepEqual(readySpans([[54, 81]], 180), [{ left: 30, width: 15 }]);
  assert.deepEqual(readySpans([[170, 200]], 180)[0].width.toFixed(2), "5.56");
  assert.deepEqual(readySpans([[1, 2]], 0), []);
});

test("estimates say what is known", () => {
  const choices = { drums: false, vocals: false, engine: "auto", device: "auto" };
  const known = { known: true, seconds: 41, engine: "fast", drumsOnly: false, problem: "", alreadyHas: false };
  assert.equal(durationText(41), "about 40 seconds");
  assert.equal(durationText(400), "about 7 minutes");
  assert.match(estimateText(known, choices), /about 40 seconds with the fast engine/);
  assert.match(estimateText({ ...known, known: false }, { ...choices, drums: true }), /not been timed.*slow step/);
  assert.match(estimateText({ ...known, engine: "builtin" }, choices), /4 GB/);
  assert.equal(estimateText({ ...known, problem: "Install it." }, choices), "Install it.");
  assert.equal(estimateText({ ...known, alreadyHas: true }, choices), "This song is already split this way.");
  assert.equal(estimateText(null, choices), "");
});

test("a problem with another song or the download is still shown", () => {
  assert.equal(partProblem(state({ problem: "song broke", problemSongId: 3 }), 3), "song broke");
  assert.equal(partProblem(state({ modelProblem: "download broke" }), 3), "download broke");
  assert.equal(partProblem(noParts(), 3), "");
});

test("every part has a strip and the shown ones follow the screen order", () => {
  assert.equal(new Set(PART_SLOTS.map((s) => s.id)).size, 13);
  assert.deepEqual(
    shownSlots(six).map((s) => s.id),
    ["drums", "bass", "guitar", "piano", "vocals", "other"],
  );
  assert.equal(shownSlots(kit).length, 12);
  assert.equal(shownSlots(kit)[0].id, "kick");
  assert.equal(besidePart(six, "drums", -1), "other");
  assert.equal(besidePart(six, "bass", 1), "guitar");
  assert.equal(chosenPart(kit, "drums"), "kick");
  assert.equal(besidePart([], "kick", 1), "");
});

test("levels belong to the part by name", () => {
  const mix = changePart(kit, flatParts(12), "snare", { db: -6 });
  assert.equal(channelOf(kit, mix, "snare").db, -6);
  assert.equal(channelOf(kit, mix, "kick").db, 0);
  assert.equal(channelOf(six, [], "drums").mute, false);
});

test("no drums and drums only cover every drum part and keep the levels", () => {
  for (const parts of [six, kit]) {
    const set = changePart(parts, flatParts(parts.length), "bass", { db: -6 });
    assert.ok(!isFlat(set));
    const without = drumless(parts, set);
    assert.ok(isDrumless(parts, without) && !isDrumsOnly(parts, without));
    assert.equal(channelOf(parts, without, "bass").db, -6);
    const only = drumsOnly(parts, without);
    assert.ok(isDrumsOnly(parts, only) && !isDrumless(parts, only));
  }
  assert.equal(drumless(kit, flatParts(12)).filter((c) => c.mute).length, 7);
  assert.ok(isFlat(flatParts(3)) && !isDrumless([], []));
});
