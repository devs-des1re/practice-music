import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

function sources(folder: string): string[] {
  return readdirSync(folder, { withFileTypes: true }).flatMap((entry) => {
    const path = join(folder, entry.name);
    return entry.isDirectory() ? sources(path) : /\.tsx?$/.test(path) ? [path] : [];
  });
}

const settings = readFileSync("src/pages/settings.tsx", "utf8");
const sections = new Set([...settings.matchAll(/data-section="([a-z]+)"/g)].map((match) => match[1]));

test("every link into Settings names a section that exists", () => {
  let found = 0;
  for (const file of sources("src")) {
    const text = readFileSync(file, "utf8");
    for (const [, wanted] of text.matchAll(/openSettings\("([a-z]+)"\)/g)) {
      found++;
      assert.ok(sections.has(wanted), file + " links to " + wanted);
    }
    const shortcuts = text.match(/const SETTINGS_LINKS[^}]*\}/)?.[0] || "";
    for (const [, wanted] of shortcuts.matchAll(/: "([a-z]+)"/g)) {
      found++;
      assert.ok(sections.has(wanted), file + " links to " + wanted);
    }
  }
  assert.ok(found > 6);
});

test("every settings section has something to show", () => {
  assert.ok(sections.size >= 16);
  for (const name of sections) {
    const shown = settings.includes('showIf={section() === "' + name + '"}');
    const kept = settings.includes('data-hidden={section() === "' + name + '" ? "false" : "true"}');
    assert.ok(shown || kept, name);
  }
});

test("no page keeps a link to a page that moved into Settings", () => {
  for (const file of sources("src")) {
    assert.doesNotMatch(readFileSync(file, "utf8"), /href="\/(drums|latency|packages)"/, file);
  }
});
