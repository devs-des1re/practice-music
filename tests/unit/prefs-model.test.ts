import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { FALLBACK_PREFERENCES } from "../../src/lib/prefs-model.ts";

const go = readFileSync(new URL("../../api/settings/preferences.go", import.meta.url), "utf8");

test("the interface starts from the same defaults as the settings file", () => {
  const block = go.slice(go.indexOf("func DefaultPreferences()"), go.indexOf("func within["));
  const found: Record<string, unknown> = {};
  for (const match of block.matchAll(/^\t\t(\w+):\s+(.+),$/gm)) {
    const key = match[1].charAt(0).toLowerCase() + match[1].slice(1);
    found[key] = JSON.parse(match[2]);
  }
  assert.deepEqual(found, { ...FALLBACK_PREFERENCES });
});
