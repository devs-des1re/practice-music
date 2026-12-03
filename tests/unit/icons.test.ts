import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

function sources(folder: string): string[] {
  return readdirSync(folder, { withFileTypes: true }).flatMap((entry) => {
    const path = join(folder, entry.name);
    return entry.isDirectory() ? sources(path) : path.endsWith(".tsx") ? [path] : [];
  });
}

function usedIcons(): Set<string> {
  const names = new Set<string>();
  for (const file of sources("src")) {
    for (const match of readFileSync(file, "utf8").matchAll(/<Icon\s+name="([^"]+)"/g)) names.add(match[1]);
  }
  return names;
}

function iconFiles(): Set<string> {
  return new Set(
    readdirSync("icons")
      .filter((name) => name.endsWith(".svg"))
      .map((name) => name.slice(0, -4)),
  );
}

test("every icon the app uses is a file in the icons folder", () => {
  const files = iconFiles();
  const used = usedIcons();
  assert.ok(used.size > 20);
  for (const name of used) assert.ok(files.has(name), "icons/" + name + ".svg is missing");
});

test("every file in the icons folder is used", () => {
  const used = usedIcons();
  for (const name of iconFiles()) assert.ok(used.has(name), "icons/" + name + ".svg is not used");
});

test("icons are plain svg files", () => {
  for (const name of iconFiles()) {
    const text = readFileSync(join("icons", name + ".svg"), "utf8");
    assert.match(text, /^<svg\b[\s\S]*<\/svg>\s*$/, name);
  }
});
