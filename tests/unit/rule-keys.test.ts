import { test } from "node:test";
import assert from "node:assert/strict";
import { KEYMAP, chordOf } from "../../src/lib/keymap.ts";
import {
  eventFor,
  footswitchKey,
  highlightedBlocks,
  ruleKeyName,
  simulationLines,
  traceText,
  wantsKey,
} from "../../src/lib/rule-keys.ts";

test("every app shortcut can be pressed by a rule", () => {
  for (const command of KEYMAP) {
    for (const chord of command.keys) {
      assert.equal(chordOf(eventFor(chord)), chord, command.id + " " + chord);
    }
  }
});

test("footswitch keys outside the usual set are still named", () => {
  const press = (key: string, extra = {}) =>
    ruleKeyName({ key, code: key, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...extra }, chordOf);
  assert.equal(press("F13"), "F13");
  assert.equal(press("F15", { ctrlKey: true }), "Ctrl+F15");
  assert.equal(press("PageDown"), "PageDown");
  assert.equal(press("Shift", { shiftKey: true }), "");
  assert.equal(wantsKey(["Page Down", "F13"], "PageDown"), "Page Down");
  assert.equal(wantsKey(["F13"], "F14"), "");
  assert.ok(footswitchKey("F13") && footswitchKey("Ctrl+F24") && !footswitchKey("F1") && !footswitchKey("A"));
});

const trace = { id: "r", progress: 0, total: 3, reason: "", fired: 0, firedAt: 0, running: false, block: "" };

test("each rule says what it is doing", () => {
  assert.equal(traceText(undefined, 0), "Not saved yet");
  assert.equal(traceText(trace, 0), "Waiting");
  assert.equal(traceText({ ...trace, running: true }, 0), "Running now");
  assert.equal(
    traceText({ ...trace, progress: 2, fired: 1, firedAt: 1000, reason: "needs kick" }, 4000),
    "Heard step 2 of 3. Started 1 time, last 3 s ago. Last time: needs kick",
  );
});

test("blocks light up for the running step or the heard steps", () => {
  const order = [{ ruleId: "r", steps: ["a", "b", "c"] }];
  assert.deepEqual(highlightedBlocks([{ ...trace, progress: 2 }], order), ["a", "b"]);
  assert.deepEqual(highlightedBlocks([{ ...trace, progress: 3 }], order), []);
  assert.deepEqual(highlightedBlocks([{ ...trace, running: true, block: "w", progress: 2 }], order), ["w"]);
});

test("trying rules out reads as a list", () => {
  assert.deepEqual(
    simulationLines({
      actions: [{ atMs: 1530, rule: "Start", label: "play the song", when: "bar", args: {} }],
      rules: [
        { id: "a", name: "Start", fired: 1, reason: "" },
        { id: "b", name: "Other", fired: 0, reason: "needs kick before that" },
      ],
    }),
    ["1.5 s: Start would play the song on the next bar", "Other did not start: needs kick before that"],
  );
});
