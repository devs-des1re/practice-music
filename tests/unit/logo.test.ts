import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const file = (path: string) => readFileSync(new URL("../../" + path, import.meta.url));
const text = (path: string) => file(path).toString("utf8").replace(/\r\n/g, "\n");

test("the logo the app shows is the logo in the repository", () => {
  assert.equal(text("public/logo.svg"), text("assets/logo.svg"));
});

test("the logo has no tile behind it, so it sits on the top bar", () => {
  assert.doesNotMatch(text("public/logo.svg"), /<rect/);
});

test("the app and installer icon is a large square PNG of that logo", () => {
  const icon = file("assets/icon.png");
  assert.equal(icon.subarray(1, 4).toString("ascii"), "PNG");
  assert.equal(icon.readUInt32BE(16), 1024);
  assert.equal(icon.readUInt32BE(20), 1024);
  assert.match(text("krate.config.ts"), /icons: "assets\/icon\.png"/);
});
