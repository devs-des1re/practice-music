import { test } from "node:test";
import assert from "node:assert/strict";
import { importNews, splitNews } from "../../src/lib/job-news.ts";
import { updateToast, type UpdateView } from "../../src/lib/update-model.ts";

test("a split is announced when it succeeds or fails, never when cancelled", () => {
  const quiet = { finished: 0, finishedTitle: "", problem: "", modelProblem: "", notice: "", notices: 0 };
  const first = splitNews(null, quiet);
  assert.deepEqual(first.news, []);
  assert.deepEqual(splitNews(first.seen, quiet).news, []);
  const ready = splitNews(first.seen, { ...quiet, finished: 1, finishedTitle: "Take Five" });
  assert.deepEqual(ready.news[0], {
    key: "split-done",
    tone: "success",
    title: "Instruments are ready",
    text: "Take Five",
  });
  const broken = splitNews(ready.seen, { ...quiet, finished: 1, problem: "Could not separate" });
  assert.equal(broken.news[0].tone, "error");
});

test("a move from the cloud to this computer is announced each time it happens", () => {
  const quiet = { finished: 0, finishedTitle: "", problem: "", modelProblem: "", notice: "", notices: 0 };
  const first = splitNews(null, { ...quiet, notice: "old", notices: 2 });
  assert.deepEqual(first.news, []);
  const moved = splitNews(first.seen, { ...quiet, notice: "Not using the cloud", notices: 3 });
  assert.deepEqual(moved.news[0], {
    key: "split-notice",
    tone: "warning",
    title: "Cloud separation",
    text: "Not using the cloud",
  });
  assert.deepEqual(splitNews(moved.seen, { ...quiet, notice: "Not using the cloud", notices: 3 }).news, []);
});

test("an import shows progress, then says how it ended", () => {
  const idle = { running: false, total: 0, done: 0, current: "", errors: [] };
  assert.equal(importNews(false, idle), null);
  assert.equal(
    importNews(true, { ...idle, running: true, total: 3, done: 1, current: "a.mp3" })?.text,
    "1 of 3: a.mp3",
  );
  assert.equal(importNews(true, idle)?.tone, "success");
  assert.equal(importNews(true, { ...idle, errors: ["b.txt"] })?.tone, "warning");
});

const found: UpdateView = {
  phase: "available",
  current: "1.0.0",
  latest: "1.1.0",
  size: 4 * 1048576,
  done: 0,
  canInstall: true,
  hidden: false,
  error: "",
};

test("the update toast warns after a failed try and counts while downloading", () => {
  assert.deepEqual([updateToast(found).tone, updateToast(found).percent], ["info", null]);
  assert.equal(updateToast({ ...found, error: "no space" }).tone, "warning");
  const busy = updateToast({ ...found, phase: "downloading", done: 1048576 });
  assert.deepEqual([busy.title, busy.percent], ["Downloading the update", 25]);
});

test("a failed update check shows a short warning asking to check the connection", () => {
  const card = updateToast({ ...found, phase: "failed", latest: "", error: "dial tcp: no such host" });
  assert.deepEqual(
    [card.shown, card.tone, card.sticky, card.offer, card.title, card.text],
    [
      true,
      "warning",
      false,
      false,
      "Failed checking new updates!",
      "Please check your internet connection and try again",
    ],
  );
  assert.equal(updateToast({ ...found, phase: "current" }).shown, false);
  assert.equal(updateToast(found).sticky, true);
});
