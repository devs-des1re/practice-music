import { copyFileSync, existsSync, mkdirSync, readdirSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";
import path from "node:path";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

function copyIfChanged(from, to) {
  const source = statSync(from);
  if (existsSync(to) && statSync(to).size === source.size && statSync(to).mtimeMs >= source.mtimeMs) return false;
  mkdirSync(path.dirname(to), { recursive: true });
  copyFileSync(from, to);
  return true;
}

export function vendorBlockly(base = root) {
  const source = path.join(base, "node_modules", "blockly");
  if (!existsSync(source)) throw new Error("Blockly is not installed, run npm install");
  const target = path.join(base, "public", "vendor", "blockly");
  const files = ["blockly_compressed.js", path.join("msg", "en.js"), "LICENSE"];
  for (const name of readdirSync(path.join(source, "media"))) {
    if (!name.endsWith(".mp3")) files.push(path.join("media", name));
  }
  return files.filter((name) => copyIfChanged(path.join(source, name), path.join(target, name))).length;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  console.log("copied " + vendorBlockly() + " files");
}
