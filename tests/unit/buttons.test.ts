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

function buttons(file: string): string[] {
  const text = readFileSync(file, "utf8");
  return [...text.matchAll(/<(button|Link)\b/g)].map((match) =>
    text.slice(match.index, text.indexOf("</" + match[1] + ">", match.index)),
  );
}

test("every button that shows only an icon has a spoken name and a tooltip", () => {
  let found = 0;
  for (const file of sources("src")) {
    for (const block of buttons(file)) {
      if (!block.includes("krate-button-icon")) continue;
      found++;
      assert.ok(block.includes("aria-label="), file + " has an icon button with no name:\n" + block);
      assert.ok(block.includes("data-tip="), file + " has an icon button with no tooltip:\n" + block);
    }
  }
  assert.ok(found > 20);
});

test("one icon never stands for several different kinds of clearing", () => {
  for (const file of sources("src")) {
    assert.ok(!readFileSync(file, "utf8").includes('name="eraser"'), file);
  }
});
