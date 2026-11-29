import { test } from "node:test";
import assert from "node:assert/strict";
import {
  TOAST_LIMIT,
  closeToast,
  dismissToast,
  holdToast,
  releaseToast,
  resetToasts,
  runToastAction,
  say,
  showToast,
  toastDuration,
  toastLine,
  toastList,
  toastState,
} from "../../src/lib/toast.ts";

const titles = () => toastList().map((item) => item.title);

test("information and success leave quickly, warnings later, errors stay", () => {
  assert.equal(toastDuration("info", {}), 5000);
  assert.equal(toastDuration("success", {}), 5000);
  assert.equal(toastDuration("warning", {}), 8000);
  assert.equal(toastDuration("error", {}), 0);
});

test("a toast with buttons, progress or marked sticky waits for the user", () => {
  assert.equal(toastDuration("info", { actions: [{}] }), 0);
  assert.equal(toastDuration("info", { progress: 0 }), 0);
  assert.equal(toastDuration("success", { sticky: true }), 0);
});

test("toasts leave on time and wait while the pointer rests on them", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"] });
  resetToasts();
  say("success", "Saved");
  const id = say("info", "Held");
  holdToast(id, "pointer");
  t.mock.timers.tick(5000);
  assert.deepEqual(titles(), ["Held"]);
  t.mock.timers.tick(60000);
  assert.deepEqual(titles(), ["Held"]);
  releaseToast(id, "pointer");
  t.mock.timers.tick(5000);
  assert.deepEqual(titles(), []);
});

test("the same words are shown once and a key is updated in place", () => {
  resetToasts();
  say("error", "Broken", "again");
  say("error", "Broken", "again");
  assert.equal(toastList().length, 1);
  const first = showToast({ key: "job", title: "Working", text: "1 of 3", progress: 33 });
  const second = showToast({ key: "job", title: "Working", text: "2 of 3", progress: 66 });
  assert.equal(first, second);
  assert.equal(toastList().length, 2);
  assert.equal(toastList()[1].progress, 66);
});

test("a dismissed state stays away until it changes or clears", () => {
  resetToasts();
  toastState("silent", "warning", "Silent", "No kit chosen");
  dismissToast(toastList()[0].id);
  toastState("silent", "warning", "Silent", "No kit chosen");
  assert.deepEqual(titles(), []);
  toastState("silent", "warning", "Silent", "Drum sounds are off");
  assert.deepEqual(titles(), ["Silent"]);
  dismissToast(toastList()[0].id);
  toastState("silent", "warning", "Silent", "");
  toastState("silent", "warning", "Silent", "Drum sounds are off");
  assert.deepEqual(titles(), ["Silent"]);
});

test("a new event is shown even if the same one was dismissed before", () => {
  resetToasts();
  toastLine("success", "Mixer", "mixer-note", "Scene saved.");
  dismissToast(toastList()[0].id);
  toastLine("success", "Mixer", "mixer-note", "Scene saved.");
  assert.deepEqual(titles(), ["Mixer"]);
  toastLine("success", "Mixer", "mixer-note", "");
  assert.deepEqual(titles(), []);
});

test("buttons run once and close the toast unless it should stay", () => {
  resetToasts();
  let kept = 0;
  let closed = 0;
  const id = showToast({
    key: "update",
    title: "Update",
    actions: [
      { id: "notes", label: "Notes", keepOpen: true, run: () => kept++ },
      { id: "off", label: "Off", disabled: true, run: () => closed++ },
      { id: "go", label: "Go", run: () => closed++ },
    ],
  });
  runToastAction(id, "notes");
  runToastAction(id, "off");
  assert.deepEqual([kept, closed, toastList().length], [1, 0, 1]);
  runToastAction(id, "go");
  runToastAction(id, "go");
  assert.deepEqual([kept, closed, toastList().length], [1, 1, 0]);
});

test("closing from the app does not count as the user dismissing it", () => {
  resetToasts();
  let dismissed = 0;
  showToast({ key: "a", title: "A", onDismiss: () => dismissed++ });
  closeToast("a");
  assert.equal(dismissed, 0);
  showToast({ key: "a", title: "A", onDismiss: () => dismissed++ });
  dismissToast(toastList()[0].id);
  assert.equal(dismissed, 1);
});

test("the stack stays short and drops passing toasts before lasting ones", () => {
  resetToasts();
  say("error", "keep me");
  for (let i = 0; i < TOAST_LIMIT + 2; i++) say("info", "passing " + i);
  assert.equal(toastList().length, TOAST_LIMIT);
  assert.equal(titles()[0], "keep me");
  resetToasts();
});
