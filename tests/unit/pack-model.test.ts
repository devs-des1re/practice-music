import { test } from "node:test";
import assert from "node:assert/strict";
import { packDefaultName, packText, type PackShape } from "../../src/lib/pack-model.ts";

const idle: PackShape = {
  running: false,
  mode: "",
  done: 0,
  total: 0,
  title: "",
  message: "",
  error: "",
  notes: [],
};

test("progress says what is happening and never claims to be finished early", () => {
  const busy = { ...idle, running: true, mode: "export", done: 50, total: 100, title: "Tom Sawyer" };
  assert.equal(packText(busy), "Making the song pack, 50%: Tom Sawyer");
  assert.equal(packText({ ...busy, mode: "import", done: 200, title: "" }), "Opening the song pack, 99%");
});

test("the result shows any notes after it", () => {
  assert.equal(packText(idle), "");
  assert.equal(
    packText({ ...idle, message: "Added 2 songs.", notes: ["One tag was skipped."] }),
    "Added 2 songs. One tag was skipped.",
  );
  assert.equal(packText({ ...idle, error: "that file is damaged", notes: null }), "That file is damaged.");
});

test("a single song names the pack", () => {
  assert.equal(packDefaultName(['Back in "Black" / live?']), "Back in  Black    live.pmsong");
  assert.equal(packDefaultName(["a", "b"]), "Practice songs.pmsong");
  assert.equal(packDefaultName(["***"]), "Practice songs.pmsong");
});
