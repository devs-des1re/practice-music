import { test } from "node:test";
import assert from "node:assert/strict";
import { closeCrash, crashFrom, crashSummary, noteCrash, openCrash, subscribeCrash } from "../../src/lib/crash.ts";

test("a host error keeps its name, code, message and stack", () => {
  const thrown = Object.assign(new Error("internal_error: boom"), { name: "KrateError", code: "internal" });
  const crash = crashFrom("library action failed", thrown, "/");
  assert.equal(crash.name, "KrateError (internal)");
  assert.equal(crash.message, "internal_error: boom");
  assert.equal(crash.context, "library action failed");
  assert.ok(crash.stack.includes("boom"));
});

test("things that are not errors still make a readable report", () => {
  assert.equal(crashFrom("x", "plain words", "/").message, "plain words");
  assert.equal(crashFrom("x", { reason: 3 }, "/").message, '{"reason":3}');
  assert.equal(crashFrom("x", undefined, "/").message, "undefined");
  assert.equal(crashFrom("x", null, "/").name, "Error");
  assert.equal(crashFrom("x", { name: "Error", message: "" }, "/").message, "No message");
});

test("the popup shows one short first line", () => {
  assert.equal(crashSummary(crashFrom("x", new Error("first\nsecond"), "/")), "first");
  assert.equal(crashSummary(crashFrom("x", new Error("a".repeat(500)), "/")).length, 220);
});

test("each problem is offered once, one at a time", () => {
  const shown: string[] = [];
  const stop = subscribeCrash((crash) => shown.push(crash ? crash.message : "closed"));
  noteCrash("player", new Error("first"));
  noteCrash("player", new Error("while the popup is open"));
  assert.equal(openCrash()?.message, "first");
  closeCrash();
  closeCrash();
  noteCrash("player", new Error("first"));
  noteCrash("player", new Error("ResizeObserver loop completed with undelivered notifications."));
  assert.equal(openCrash(), null);
  noteCrash("player", new Error("while the popup is open"));
  assert.equal(openCrash()?.message, "while the popup is open");
  stop();
  assert.deepEqual(shown, ["closed", "first", "closed", "while the popup is open"]);
});
