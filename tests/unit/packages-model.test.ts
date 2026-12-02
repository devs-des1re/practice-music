import { test } from "node:test";
import assert from "node:assert/strict";
import {
  featureRows,
  installMessage,
  packageCards,
  progressPercent,
  progressText,
  sizeText,
  structureKey,
  type FeatureShape,
  type PackageShape,
} from "../../src/lib/packages-model.ts";

function pack(over: Partial<PackageShape>): PackageShape {
  return {
    id: "ffmpeg",
    name: "ffmpeg",
    installed: false,
    from: "",
    outdated: false,
    downloadBytes: 119_467_219,
    diskBytes: 0,
    downloads: "ffmpeg.zip from github.com",
    warning: "",
    canInstall: true,
    phase: "",
    done: 0,
    total: 0,
    ...over,
  };
}

const downloading: FeatureShape = {
  id: "download",
  name: "Read song details",
  needs: ["ffmpeg", "model-six"],
  missing: ["ffmpeg", "model-six"],
  bytes: 0,
  ready: false,
  note: "",
};

test("sizes read in megabytes or gigabytes", () => {
  assert.equal(sizeText(0), "");
  assert.equal(sizeText(12_477_416), "12.5 MB");
  assert.equal(sizeText(119_467_219), "119 MB");
  assert.equal(sizeText(1_300_000_000), "1.3 GB");
});

test("a card says where it came from and what uses it", () => {
  const [card] = packageCards([pack({ installed: true, from: "system", diskBytes: 5_000_000 })], [downloading]);
  assert.equal(card.state, "ready");
  assert.equal(card.fromText, "Found on this computer");
  assert.equal(card.sizeText, "119 MB download, 5.0 MB on disk");
  assert.equal(card.usedBy, "Read song details");
  assert.equal(packageCards([pack({ installed: true, outdated: true })], [])[0].installText, "Update (119 MB)");
  assert.equal(packageCards([pack({ phase: "downloading" })], [])[0].state, "busy");
});

test("progress shows how far a download has got", () => {
  const item = pack({ phase: "downloading", done: 59_733_609, total: 119_467_219 });
  assert.equal(progressText(item), "Downloading 59.7 MB of 119 MB");
  assert.equal(Math.round(progressPercent(item)), 50);
  assert.equal(progressText(pack({ phase: "checking" })), "Checking");
  assert.equal(progressPercent(pack({})), 0);
});

test("a feature offers to install only what it can", () => {
  const items = [pack({}), pack({ id: "model-six", name: "Six model", downloadBytes: 42_917_472 })];
  const [row] = featureRows([downloading], items);
  assert.deepEqual(row.install, ["ffmpeg", "model-six"]);
  assert.equal(row.button, "Install what it needs (162 MB)");
  assert.equal(row.text, "Needs ffmpeg and Six model");
  const blocked = featureRows(
    [{ ...downloading, note: "ffmpeg: use your package manager" }],
    [pack({ canInstall: false }), items[1]],
  )[0];
  assert.deepEqual(blocked.install, ["model-six"]);
  assert.match(blocked.text, /package manager/);
  const busy = featureRows([downloading], [pack({ phase: "downloading" }), items[1]])[0];
  assert.deepEqual(busy.install, []);
  assert.equal(featureRows([{ ...downloading, ready: true, missing: [] }], items)[0].text, "Ready");
});

test("asking to install names every file, size and warning", () => {
  const text = installMessage([pack({ warning: "No licence is stated." })]);
  assert.match(text, /ffmpeg: ffmpeg\.zip from github\.com \(119 MB\)\./);
  assert.match(text, /No licence is stated\./);
});

test("progress alone does not redraw the list", () => {
  const before = structureKey([pack({ phase: "downloading", done: 1, total: 10 })], []);
  assert.equal(before, structureKey([pack({ phase: "unpacking", done: 9, total: 10 })], []));
  assert.notEqual(before, structureKey([pack({ installed: true })], []));
});
