import { test } from "node:test";
import assert from "node:assert/strict";
import { downloadNews, importNews, splitNews } from "../../src/lib/job-news.ts";
import { updateToast, type UpdateView } from "../../src/lib/update-model.ts";

const job = (id: number, state: string, error = "") => ({ id, state, title: "Song " + id, url: "u", error });

test("downloads that finished before the app looked are not announced", () => {
  const first = downloadNews(null, [job(1, "done"), job(2, "failed")]);
  assert.deepEqual(first.news, []);
  assert.deepEqual(downloadNews(first.states, [job(1, "done"), job(2, "failed")]).news, []);
});

test("a download is announced once when it finishes or fails", () => {
  const first = downloadNews(null, [job(1, "running"), job(2, "queued")]);
  const next = downloadNews(first.states, [job(1, "done"), job(2, "failed", "no network"), job(3, "cancelled")]);
  assert.deepEqual(
    next.news.map((n) => [n.tone, n.title, n.text]),
    [
      ["success", "Download finished", "Song 1"],
      ["error", "Download failed", "Song 2: no network"],
    ],
  );
});

test("a split is announced when it succeeds or fails, never when cancelled", () => {
  const quiet = { finished: 0, finishedTitle: "", problem: "", modelProblem: "" };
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
