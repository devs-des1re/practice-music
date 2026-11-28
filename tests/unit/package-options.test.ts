import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  installerFormats,
  nativeVersion,
  setHostVersion,
  setInstallerVersion,
  setNativeVersion,
  setReportAddress,
  targetArch,
} from "../../scripts/package-options.mjs";

const read = (file: string) => readFileSync(new URL("../../" + file, import.meta.url), "utf8");
const written: string = JSON.parse(read("package.json")).version;

test("every place the version is written agrees and keeps its pre-release label", () => {
  assert.match(written, /^\d+\.\d+\.\d+(-(alpha|beta|rc)\.\d+)?$/);
  assert.equal(nativeVersion(read("krate.config.ts")), written);
  assert.ok(read("api/host.go").includes('const Version = "' + written + '"'));
  assert.ok(read("engine/Cargo.toml").includes('version = "' + written + '"'));
  const lock = JSON.parse(read("package-lock.json"));
  assert.deepEqual([lock.version, lock.packages[""].version], [written, written]);
});

test("the Windows installer is given the whole version, which Krate shortens", () => {
  const script = '!define APPNAME "PracticeMusic"\n!define VERSION "0.1.0"\nVIProductVersion "0.1.0.0"\n';
  const next = setInstallerVersion(script, "0.1.0-alpha.4");
  assert.equal(next, script.replace('VERSION "0.1.0"\n', 'VERSION "0.1.0-alpha.4"\n'));
  assert.ok(next.includes('VIProductVersion "0.1.0.0"'));
  assert.throws(() => setInstallerVersion("nothing here", "0.1.0"));
  assert.throws(() => setInstallerVersion(script, '1.0.0" !system "x'));
});

test("each system gets its own installer formats", () => {
  assert.equal(installerFormats("windows"), "nsis");
  assert.equal(installerFormats("darwin"), "dmg");
  assert.equal(installerFormats("linux"), "deb,rpm");
  assert.throws(() => installerFormats("plan9"));
});

test("the architecture defaults to this machine and universal is only for macOS", () => {
  assert.equal(targetArch("linux", undefined, "x64"), "amd64");
  assert.equal(targetArch("darwin", "", "arm64"), "arm64");
  assert.equal(targetArch("darwin", "universal", "arm64"), "universal");
  assert.throws(() => targetArch("windows", "universal", "x64"));
  assert.throws(() => targetArch("linux", "sparc", "x64"));
});

test("a release tag replaces the version in the real config, whichever quotes it uses", () => {
  const config = readFileSync(new URL("../../krate.config.ts", import.meta.url), "utf8");
  const next = setNativeVersion(config, "9.8.7-alpha.1");
  assert.match(next, /version: "9\.8\.7-alpha\.1"/);
  assert.equal(next.replace("9.8.7-alpha.1", written), config);
  assert.equal(setNativeVersion("native: { version: '1.0.0' }", "2.0.0"), "native: { version: '2.0.0' }");
  assert.throws(() => setNativeVersion("native: {}", "2.0.0"));
});

test("a release tag also reaches the version the app reports about itself", () => {
  const host = readFileSync(new URL("../../api/host.go", import.meta.url), "utf8");
  const next = setHostVersion(host, "9.8.7-alpha.1");
  assert.match(next, /const Version = "9\.8\.7-alpha\.1"/);
  assert.equal(next.replace("9.8.7-alpha.1", written), host);
  assert.throws(() => setHostVersion("package api", "2.0.0"));
});

test("a release build is given the report address, and refuses one that could break the source", () => {
  const source = readFileSync(new URL("../../api/reports.go", import.meta.url), "utf8");
  const next = setReportAddress(source, "https://abc123@errors.example.com/4");
  assert.ok(next.includes('const releaseDSN = "https://abc123@errors.example.com/4"'));
  assert.equal(next.replace('"https://abc123@errors.example.com/4"', '""'), source);
  assert.throws(() => setReportAddress(source, 'https://a@b/1" + os.Exit(1) + "'));
  assert.throws(() => setReportAddress(source, "errors.example.com"));
  assert.throws(() => setReportAddress("package api", "https://abc123@errors.example.com/4"));
});

test("no report address is committed", () => {
  assert.ok(readFileSync(new URL("../../api/reports.go", import.meta.url), "utf8").includes('const releaseDSN = ""'));
  assert.equal(readFileSync(new URL("../../.env.example", import.meta.url), "utf8").trim(), "RUSTRAK_DSN=");
});
