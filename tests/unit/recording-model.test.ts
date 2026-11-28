import { test } from "node:test";
import assert from "node:assert/strict";
import { finishedNote, noTake, takeClock, takeLabel } from "../../src/lib/recording-model.ts";

test("the clock reads like a stopwatch", () => {
  assert.equal(takeClock(0), "0:00");
  assert.equal(takeClock(9.9), "0:09");
  assert.equal(takeClock(75), "1:15");
  assert.equal(takeClock(3661), "1:01:01");
  assert.equal(takeClock(-3), "0:00");
});

test("the button says what pressing it will do", () => {
  assert.equal(takeLabel(noTake()), "Record");
  assert.equal(takeLabel({ ...noTake(), active: true, seconds: 12 }), "Stop 0:12");
});

test("a message appears once for each recording that ends while the page is open", () => {
  const done = { ...noTake(), finish: 2, saved: "Recording one" };
  assert.deepEqual(finishedNote(1, done), {
    text: 'Saved "Recording one" to your library, tagged recording.',
    bad: false,
  });
  assert.equal(finishedNote(2, done), null);
  assert.equal(finishedNote(-1, done), null);
});

test("a lost or cut short recording says why", () => {
  const lost = { ...noTake(), finish: 1, problem: "nothing was recorded" };
  assert.deepEqual(finishedNote(0, lost), { text: "The recording was not saved: nothing was recorded", bad: true });
  const cut = { ...noTake(), finish: 1, saved: "Take", problem: "the audio engine stopped during the recording" };
  assert.equal(finishedNote(0, cut)?.bad, true);
  assert.match(finishedNote(0, cut)?.text || "", /^Saved "Take".*ended early: the audio engine stopped/);
});
