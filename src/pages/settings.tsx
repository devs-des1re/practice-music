import { createSignal, createEffect, createMemo, onMount, onCleanup } from "@krate/runtime";
import { openFile, openFolder, saveFile } from "@krate/app/dialog";
import { LowLatencyDevices } from "../../api/audio.go";
import { Engine, GetSettings, RestartEngine, SaveSettings } from "../../api/host.go";
import { ExportSettings, ImportSettings } from "../../api/transfer.go";
import { LogSummary, OpenLogFolder } from "../../api/logs.go";
import { Panel, PanelHead, PanelBody } from "../components/ui/panel";
import { Field } from "../components/ui/field";
import { Select } from "../components/ui/select";
import { Toggle } from "../components/ui/toggle";
import { Readout } from "../components/ui/readout";
import { StatusDot } from "../components/ui/status-dot";
import { LiveText } from "../components/ui/live-text";
import { Topbar } from "../components/blocks/topbar";
import { ShortcutsHost } from "../components/blocks/shortcuts-dialog";
import { UpdateCheck } from "../components/blocks/update-settings";
import { CheckForUpdate } from "../../api/updates.go";
import { chordOf, commandFor, pressedCommand } from "../lib/keymap";
import { applyScale } from "../lib/appearance";
import { applyPrefs } from "../lib/prefs";
import { DOWNLOAD_CHOICES, FALLBACK_PREFERENCES } from "../lib/prefs-model";
import { NumberInput } from "../components/ui/number-input";
import { emptyDevices, loadDevices } from "../lib/devices";
import { emptyEngine } from "../lib/engine";
import type { AppSettings, DeviceList, EngineStatus, Preferences } from "../lib/types";
import { bufferLatencyMs, formatRate, formatRates, stateLabel, stateTone } from "../lib/format";
import { logger } from "../lib/logger";
import { logFailure } from "../lib/service";
import { askConfirm } from "../lib/modal";
import { ModalHost } from "../components/blocks/modal-host";
import { CrashHost } from "../components/blocks/crash-host";
import { ToastHost } from "../components/blocks/toast-host";
import { ContextHost } from "../components/blocks/context-host";
import { TooltipHost } from "../components/ui/tooltip";
import { closeToast, toastLine, toastState } from "../lib/toast";
import { AiSettings } from "../components/blocks/ai-settings";
import { ClickSounds } from "../components/blocks/click-sounds";
import { DrumSetup } from "../components/blocks/drum-setup";
import { InputRouting } from "../components/blocks/input-routing";
import { InstrumentSettings } from "../components/blocks/instrument-settings";
import { LatencyTools } from "../components/blocks/latency-tools";
import { PackageSettings } from "../components/blocks/package-settings";
import { TrainerSettings } from "../components/blocks/trainer-settings";
import { followSettings } from "../lib/go";

interface LowDevice {
  id: string;
  name: string;
  shared: { minFrames: number; minMs: number } | null;
  exclusive: { supported: boolean; format: string | null; minMs: number | null };
}

const MODE_HINTS: Record<string, string> = {
  shared: "Standard system mixer. Works everywhere but adds about 30 ms on Windows.",
  lowlatency: "Windows shared mode with the smallest buffer the driver allows. Other applications keep playing.",
  exclusive: "Windows exclusive mode. Lowest delay, but other applications are silent while PracticeMusic runs.",
};

const BUFFER_CHOICES = [32, 64, 128, 256, 512, 1024, 2048];
const SCALE_CHOICES = [80, 90, 100, 110, 125, 150];

const GLASS_CHOICES = [
  { value: "full", label: "Full" },
  { value: "subtle", label: "Subtle" },
  { value: "off", label: "Off, solid surfaces" },
];

const SECTION_CHOICES = [
  { value: "appearance", label: "General: Appearance" },
  { value: "updates", label: "General: Updates" },
  { value: "audio", label: "Sound: Audio" },
  { value: "drums", label: "Sound: Drums" },
  { value: "metronome", label: "Sound: Metronome" },
  { value: "mixer", label: "Sound: Mixer" },
  { value: "player", label: "Practice: Player" },
  { value: "trainer", label: "Practice: Trainer" },
  { value: "instruments", label: "Practice: Instruments" },
  { value: "library", label: "Library: Library" },
  { value: "downloads", label: "Library: Downloads" },
  { value: "packages", label: "Add-ons: Packages" },
  { value: "ai", label: "Add-ons: AI models" },
  { value: "backup", label: "System: Backup" },
  { value: "logs", label: "System: Logs" },
  { value: "engine", label: "System: Audio engine" },
  { value: "reset", label: "System: Reset" },
];

const TOOLTIP_DELAYS = [
  { value: "200", label: "Short" },
  { value: "450", label: "Normal" },
  { value: "800", label: "Long" },
  { value: "1200", label: "Very long" },
];

const PEAK_HOLDS = [
  { value: "0", label: "No peak mark" },
  { value: "600", label: "0.6 seconds" },
  { value: "1200", label: "1.2 seconds" },
  { value: "2500", label: "2.5 seconds" },
  { value: "5000", label: "5 seconds" },
];

const FADER_STEPS = [
  { value: "0.1", label: "0.1 dB, fine" },
  { value: "0.5", label: "0.5 dB" },
  { value: "1", label: "1 dB" },
];

const SNAP_CHOICES = [
  { value: "beat", label: "Snap to beats" },
  { value: "bar", label: "Snap to bars" },
  { value: "off", label: "No snapping" },
];

const SORT_CHOICES = [
  { value: "added", label: "Newest first" },
  { value: "title", label: "Title" },
  { value: "artist", label: "Artist" },
  { value: "duration", label: "Length" },
];

const DOWNLOAD_DEFAULTS = [{ value: "last", label: "The one used last" }].concat(DOWNLOAD_CHOICES);
const FALLBACK_RATES = [44100, 48000, 96000];

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value));
}

function describe(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export default function SettingsPage() {
  const [engine, setEngine] = createSignal<EngineStatus>(emptyEngine);
  const [deviceList, setDeviceList] = createSignal<DeviceList>(emptyDevices);
  const [devicesLoaded, setDevicesLoaded] = createSignal(false);
  const setDevicesError = (text: string) => toastLine("warning", "Device list unavailable", "settings-devices", text);
  const [devicesLoading, setDevicesLoading] = createSignal(false);
  createEffect(() => {
    const next = Engine();
    if (next) setEngine(next);
  });
  const rescan = () =>
    loadDevices({
      setList: setDeviceList,
      setLoaded: setDevicesLoaded,
      setError: setDevicesError,
      setLoading: setDevicesLoading,
    });
  createEffect(() => {
    if (engine().state === "running") {
      rescan();
      LowLatencyDevices()
        .then((list) => setLowDevices(list as unknown as LowDevice[]))
        .catch((e) => logFailure("low-latency probe failed", e));
    }
  });
  const [lowDevices, setLowDevices] = createSignal<LowDevice[]>([]);
  const [draft, setDraft] = createSignal<AppSettings | null>(null);
  const setNotice = (text: string) => toastLine("warning", "Settings were reset", "settings-reset", text);
  const [error, setError] = createSignal("");
  const [section, setSection] = createSignal("audio");
  const [stateText, setStateText] = createSignal("Connecting");
  createEffect(() => {
    setStateText(stateLabel(engine().state));
  });
  const setTransferInfo = (text: string) => toastLine("success", "Backup", "backup-result", text);
  const setTransferNotes = (text: string) => toastLine("warning", "Check these", "backup-notes", text);
  const [savedLog, setSavedLog] = createSignal("");
  const [savedLogAbout, setSavedLogAbout] = createSignal("");
  const [savedLogStatus, setSavedLogStatus] = createSignal("");
  createEffect(() => {
    if (section() === "logs") void refreshLog();
  });

  async function refreshLog() {
    try {
      const info = await LogSummary();
      setSavedLog(info.lines.join("\n"));
      setSavedLogAbout(
        info.error ||
          "Saved in " + info.folder + ", using " + Math.ceil(info.bytes / 1024) + " KB. Old lines are dropped.",
      );
      requestAnimationFrame(() => {
        const view = document.querySelector(".log-view");
        if (view) view.scrollTop = view.scrollHeight;
      });
    } catch (e) {
      logFailure("could not read the log", e);
      setSavedLogStatus(describe(e));
    }
  }

  async function openLogs() {
    setSavedLogStatus("");
    try {
      await OpenLogFolder();
    } catch (e) {
      logFailure("could not open the log folder", e);
      setSavedLogStatus(describe(e));
    }
  }

  async function copyLog() {
    try {
      await navigator.clipboard.writeText(savedLog());
      setSavedLogStatus("Copied the lines shown here.");
    } catch {
      setSavedLogStatus("Could not copy. Select the text and copy it.");
    }
  }

  const saving = { running: false, again: false };

  function show(next: AppSettings) {
    setDraft(clone(next));
    applyScale(next.appearance.uiScale);
    applyPrefs(next.preferences);
  }

  async function reload() {
    const doc = await GetSettings();
    show(doc.settings);
    setNotice(doc.notice);
  }

  createEffect(() => {
    const wanted = section();
    const picker = document.getElementById("settings-picker") as HTMLSelectElement | null;
    if (picker) picker.value = wanted;
  });
  createEffect(() => {
    toastLine("error", "Settings", "settings-error", error());
  });
  createEffect(() => {
    const stopped = !!draft() && engine().state !== "running";
    toastState(
      "settings-engine",
      "warning",
      "The audio engine is not running",
      stopped ? "Device lists fill in once it is up, and saved choices are kept." : "",
    );
  });
  onCleanup(() => closeToast("settings-engine"));

  onMount(() => {
    reload().catch((e) => {
      logFailure("could not read settings", e);
      setError(describe(e));
    });
    onCleanup(followSettings((wanted) => setSection(wanted)));
    const onKey = (e: KeyboardEvent) => {
      if (takenBySection(e)) return;
      const hit = pressedCommand(e, "settings", "settings");
      if (hit) runSettingsKey(hit.id.split(".")[1], hit.at);
    };
    window.addEventListener("keydown", onKey);
    onCleanup(() => window.removeEventListener("keydown", onKey));
  });

  function stepSection(delta: number) {
    const items = Array.from(document.querySelectorAll<HTMLElement>("[data-section]"));
    const here = items.findIndex((item) => item.dataset.section === section());
    const next = items[(here + delta + items.length) % items.length];
    if (next) setSection(next.dataset.section || "audio");
  }

  function takenBySection(e: KeyboardEvent): boolean {
    const own: Record<string, string> = { audio: "latency", drums: "drums", trainer: "calibration" };
    const scope = own[section()];
    if (!scope) return false;
    const hit = commandFor(chordOf(e), scope);
    return !!hit && !hit.id.startsWith("app.");
  }

  function runSettingsKey(name: string, at: number) {
    const groups = ["appearance", "audio", "player", "library", "packages", "backup"];
    const actions: Record<string, () => void> = {
      group: () => setSection(groups[at]),
      previous: () => stepSection(-1),
      next: () => stepSection(1),
      devices: () => {
        if (!devicesLoading()) rescan();
      },
      engine: () => void RestartEngine(),
      folder: () => void addFolder(),
      export: () => void exportAll(),
      import: () => void importAll(),
      reset: () => void resetPreferences(),
      updates: () => void CheckForUpdate().catch((e) => logger.warn("update check failed", e)),
      logs: () => void openLogs(),
    };
    actions[name]?.();
  }

  async function persist() {
    if (saving.running) {
      saving.again = true;
      return;
    }
    saving.running = true;
    setError("");
    try {
      do {
        saving.again = false;
        const doc = await SaveSettings(draft() as AppSettings);
        setNotice("");
        if (!saving.again) show(doc.settings);
      } while (saving.again);
    } catch (e) {
      logFailure("settings were not saved", e);
      setError("That change was not saved. " + describe(e));
      await reload().catch((again) => logFailure("could not read settings", again));
    } finally {
      saving.running = false;
    }
  }

  function edit(change: (s: AppSettings) => void) {
    if (!draft()) return;
    const next = clone(draft() as AppSettings);
    change(next);
    setDraft(next);
    void persist();
  }

  function prefer(change: (p: Preferences) => void) {
    edit((s) => change(s.preferences));
  }

  async function resetPreferences() {
    const yes = await askConfirm({
      title: "Reset preferences",
      message:
        "Put appearance, mixer, player, metronome, library and download preferences back to their defaults? Audio devices and library folders are not changed.",
      confirmLabel: "Reset preferences",
      danger: true,
    });
    if (!yes) return;
    edit((s) => {
      s.preferences = { ...(FALLBACK_PREFERENCES as Preferences) };
      s.appearance.uiScale = 100;
    });
  }

  function pick(direction: string, selected: string, emptyLabel = "System default") {
    const host = draft()?.audio.host || "";
    const all = deviceList().devices.filter((d) => d.direction === direction && (host === "" || d.host === host));
    const options = [{ value: "", label: emptyLabel }].concat(
      all.map((d) => ({ value: d.id, label: d.name + (d.isDefault ? " (default)" : "") })),
    );
    if (selected && !all.some((d) => d.id === selected)) {
      options.push({ value: selected, label: "Not connected: " + selected });
    }
    return options;
  }

  function missing(direction: string, selected: string) {
    if (!selected || !devicesLoaded()) return "";
    const found = deviceList().devices.some((d) => d.id === selected && d.direction === direction);
    return found ? "" : "This device is not connected right now. The saved choice is kept until you change it.";
  }

  const hostOptions = createMemo(() =>
    [{ value: "", label: "Automatic" }].concat(
      deviceList()
        .hosts.filter((h) => h.available)
        .map((h) => ({ value: h.id, label: h.name })),
    ),
  );
  const outputOptions = createMemo(() => pick("output", draft()?.audio.outputDevice || ""));
  const monitorOptions = createMemo(() => pick("output", draft()?.audio.monitorDevice || "", "Same as amp output"));
  const inputOptions = createMemo(() => pick("input", draft()?.audio.inputDevice || "", "None, no input channels"));

  const activeOutput = createMemo(() => {
    const id = draft()?.audio.outputDevice || "";
    const host = draft()?.audio.host || "";
    const all = deviceList().devices.filter((d) => d.direction === "output" && (host === "" || d.host === host));
    return all.find((d) => d.id === id) || all.find((d) => d.isDefault) || null;
  });

  const rateOptions = createMemo(() => {
    const dev = activeOutput();
    const rates = (dev && dev.sampleRates.length > 0 ? dev.sampleRates : FALLBACK_RATES).slice();
    const current = draft()?.audio.sampleRate || 0;
    if (current && !rates.includes(current)) rates.push(current);
    rates.sort((a, b) => a - b);
    return [{ value: "0", label: "Device default" }].concat(
      rates.map((r) => ({ value: String(r), label: formatRate(r) })),
    );
  });

  const bufferOptions = createMemo(() => {
    const range = draft()?.audio.mode === "shared" ? activeOutput()?.bufferFrames || null : null;
    let choices = BUFFER_CHOICES.slice();
    if (range) choices = choices.filter((f) => f >= range.min && f <= range.max);
    const current = draft()?.audio.bufferFrames || 0;
    if (current && !choices.includes(current)) choices.push(current);
    choices.sort((a, b) => a - b);
    return [{ value: "0", label: "Device default" }].concat(
      choices.map((f) => ({ value: String(f), label: f + " frames" })),
    );
  });

  const lowDevice = createMemo(() => {
    const id = activeOutput()?.id || "";
    return lowDevices().find((d) => d.id === id) || null;
  });

  const modeHint = createMemo(() => {
    const mode = draft()?.audio.mode || "shared";
    const dev = lowDevice();
    let text = MODE_HINTS[mode] || "";
    if (dev && mode === "lowlatency" && dev.shared)
      text += " This device allows down to " + dev.shared.minMs.toFixed(1) + " ms.";
    if (dev && mode === "exclusive")
      text += dev.exclusive.supported
        ? " This device allows down to " + (dev.exclusive.minMs ?? 0).toFixed(1) + " ms (" + dev.exclusive.format + ")."
        : " This device does not accept exclusive mode.";
    return text;
  });

  const bufferHint = createMemo(() => {
    const dev = activeOutput();
    if (draft()?.audio.mode !== "shared")
      return "Leave on device default for the smallest stable buffer. A larger value trades delay for safety.";
    if (!dev || !dev.bufferFrames) return "The driver does not report its buffer range.";
    const rate = draft()?.audio.sampleRate || dev.defaultSampleRate || 48000;
    const { min, max } = dev.bufferFrames;
    if (min === max) {
      return (
        "This driver uses a fixed buffer of " +
        min +
        " frames (" +
        bufferLatencyMs(min, rate) +
        " at " +
        formatRate(rate) +
        "). An ASIO or JACK device allows smaller buffers."
      );
    }
    return (
      "Supported: " +
      min +
      " to " +
      max +
      " frames (" +
      bufferLatencyMs(min, rate) +
      " to " +
      bufferLatencyMs(max, rate) +
      ")."
    );
  });

  async function removeFolder(folder: string, index: number) {
    const yes = await askConfirm({
      title: "Remove library folder",
      message: "Stop watching " + folder + "? The files stay on disk.",
      confirmLabel: "Remove folder",
      danger: true,
    });
    if (yes) edit((s) => s.library.folders.splice(index, 1));
  }

  async function addFolder() {
    try {
      const chosen = await openFolder({ title: "Choose a library folder" });
      if (chosen && chosen.length > 0) edit((s) => s.library.folders.push(chosen[0]));
    } catch (e) {
      logFailure("folder dialog failed", e);
      setError(describe(e));
    }
  }

  function backupContents(scenes: number, hasDrums: boolean, sounds: number) {
    const parts = ["settings", "mixer", "metronome", scenes + (scenes === 1 ? " scene" : " scenes")];
    if (hasDrums) parts.push("drum settings");
    if (sounds > 0) parts.push(sounds + (sounds === 1 ? " drum sound" : " drum sounds"));
    return parts.slice(0, -1).join(", ") + " and " + parts[parts.length - 1];
  }

  async function exportAll() {
    setError("");
    setTransferInfo("");
    setTransferNotes("");
    try {
      const target = await saveFile({
        title: "Export backup",
        name: "practicemusic-backup.zip",
        filters: [{ name: "PracticeMusic backup", patterns: ["*.zip"] }],
      });
      if (!target) return;
      const res = await ExportSettings(target);
      setTransferInfo("Saved " + backupContents(res.scenes, res.drums, res.sounds) + " to " + res.path + ".");
      setTransferNotes(res.notes.join(" "));
    } catch (e) {
      logFailure("export failed", e);
      setError(describe(e));
    }
  }

  async function importAll() {
    setError("");
    setTransferInfo("");
    setTransferNotes("");
    try {
      const files = await openFile({
        title: "Import backup",
        filters: [{ name: "PracticeMusic backup or older export", patterns: ["*.zip", "*.json"] }],
      });
      if (!files || files.length === 0) return;
      const res = await ImportSettings(files[0]);
      await reload();
      setTransferInfo("Restored " + backupContents(res.scenes, res.drums, res.sounds) + ".");
      setTransferNotes(res.notes.join(" "));
    } catch (e) {
      logFailure("import failed", e);
      setError(describe(e));
    }
  }

  return (
    <div class="screen">
      <ModalHost />
      <CrashHost />
      <ToastHost />
      <ContextHost />
      <TooltipHost />
      <ShortcutsHost scope="settings" />
      <Topbar />
      <div class="viewport">
        <main class="page settings-page">
          <header class="page-head">
            <h1 class="page-title">
              <Icon name="lucide:settings" />
              Settings
            </h1>
            <div class="actions section-picker">
              <select
                id="settings-picker"
                class="krate-native-select"
                aria-label="Settings section"
                onChange={(e: Event) => setSection((e.target as HTMLSelectElement).value)}
              >
                {SECTION_CHOICES.map((choice) => (
                  <option key={choice.value} value={choice.value}>
                    {choice.label}
                  </option>
                ))}
              </select>
            </div>
          </header>

          <p class="empty" showIf={!draft() && !error()}>
            Loading settings
          </p>

          <div class="fill settings-ws" showIf={!!draft()}>
            <aside class="rail" data-hue="mixer" aria-label="Settings sections">
              <span class="rail-title">General</span>
              <button
                class="rail-item"
                type="button"
                data-section="appearance"
                data-active={section() === "appearance" ? "true" : "false"}
                onClick={() => setSection("appearance")}
              >
                <span class="rail-label">
                  <Icon name="lucide:palette" />
                  Appearance
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="updates"
                data-active={section() === "updates" ? "true" : "false"}
                onClick={() => setSection("updates")}
              >
                <span class="rail-label">
                  <Icon name="lucide:circle-arrow-up" />
                  Updates
                </span>
              </button>
              <span class="rail-title">Sound</span>
              <button
                class="rail-item"
                type="button"
                data-section="audio"
                data-active={section() === "audio" ? "true" : "false"}
                onClick={() => setSection("audio")}
              >
                <span class="rail-label">
                  <Icon name="lucide:monitor-speaker" />
                  Audio
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="drums"
                data-active={section() === "drums" ? "true" : "false"}
                onClick={() => setSection("drums")}
              >
                <span class="rail-label">
                  <Icon name="lucide:drum" />
                  Drums
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="metronome"
                data-active={section() === "metronome" ? "true" : "false"}
                onClick={() => setSection("metronome")}
              >
                <span class="rail-label">
                  <Icon name="lucide:metronome" />
                  Metronome
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="mixer"
                data-active={section() === "mixer" ? "true" : "false"}
                onClick={() => setSection("mixer")}
              >
                <span class="rail-label">
                  <Icon name="lucide:sliders-vertical" />
                  Mixer
                </span>
              </button>
              <span class="rail-title">Practice</span>
              <button
                class="rail-item"
                type="button"
                data-section="player"
                data-active={section() === "player" ? "true" : "false"}
                onClick={() => setSection("player")}
              >
                <span class="rail-label">
                  <Icon name="lucide:audio-waveform" />
                  Player
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="trainer"
                data-active={section() === "trainer" ? "true" : "false"}
                onClick={() => setSection("trainer")}
              >
                <span class="rail-label">
                  <Icon name="lucide:target" />
                  Trainer
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="instruments"
                data-active={section() === "instruments" ? "true" : "false"}
                onClick={() => setSection("instruments")}
              >
                <span class="rail-label">
                  <Icon name="lucide:split" />
                  Instruments
                </span>
              </button>
              <span class="rail-title">Library</span>
              <button
                class="rail-item"
                type="button"
                data-section="library"
                data-active={section() === "library" ? "true" : "false"}
                onClick={() => setSection("library")}
              >
                <span class="rail-label">
                  <Icon name="lucide:folder" />
                  Library
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="downloads"
                data-active={section() === "downloads" ? "true" : "false"}
                onClick={() => setSection("downloads")}
              >
                <span class="rail-label">
                  <Icon name="lucide:download" />
                  Downloads
                </span>
              </button>
              <span class="rail-title">Add-ons</span>
              <button
                class="rail-item"
                type="button"
                data-section="packages"
                data-active={section() === "packages" ? "true" : "false"}
                onClick={() => setSection("packages")}
              >
                <span class="rail-label">
                  <Icon name="lucide:package" />
                  Packages
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="ai"
                data-active={section() === "ai" ? "true" : "false"}
                onClick={() => setSection("ai")}
              >
                <span class="rail-label">
                  <Icon name="lucide:sparkles" />
                  AI models
                </span>
              </button>
              <span class="rail-title">System</span>
              <button
                class="rail-item"
                type="button"
                data-section="backup"
                data-active={section() === "backup" ? "true" : "false"}
                onClick={() => setSection("backup")}
              >
                <span class="rail-label">
                  <Icon name="lucide:archive-restore" />
                  Backup
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="logs"
                data-active={section() === "logs" ? "true" : "false"}
                onClick={() => setSection("logs")}
              >
                <span class="rail-label">
                  <Icon name="lucide:scroll-text" />
                  Logs
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="engine"
                data-active={section() === "engine" ? "true" : "false"}
                onClick={() => setSection("engine")}
              >
                <span class="rail-label">
                  <Icon name="lucide:cpu" />
                  Audio engine
                </span>
              </button>
              <button
                class="rail-item"
                type="button"
                data-section="reset"
                data-active={section() === "reset" ? "true" : "false"}
                onClick={() => setSection("reset")}
              >
                <span class="rail-label">
                  <Icon name="lucide:rotate-ccw" />
                  Reset
                </span>
              </button>
            </aside>
            <div class="col">
              <div class="pane" showIf={section() === "audio"}>
                <Panel hue="mixer">
                  <PanelHead title="Audio">
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      disabled={devicesLoading()}
                      onClick={rescan}
                    >
                      <Icon name="lucide:refresh-cw" />
                      Rescan
                    </button>
                  </PanelHead>
                  <div class="panel-body form-grid">
                    <Field
                      label="Driver"
                      htmlFor="audio-host"
                      hint="Choose ASIO, JACK or PipeWire for the lowest latency."
                    >
                      <Select
                        id="audio-host"
                        value={draft()?.audio.host || ""}
                        options={hostOptions()}
                        onChange={(v) => edit((s) => (s.audio.host = v))}
                      />
                    </Field>
                    <Field label="Output mode" htmlFor="audio-mode" hint={modeHint()}>
                      <Select
                        id="audio-mode"
                        value={draft()?.audio.mode || "shared"}
                        options={[
                          { value: "shared", label: "Shared, standard" },
                          { value: "lowlatency", label: "Low-latency shared (Windows)" },
                          { value: "exclusive", label: "Exclusive (Windows)" },
                        ]}
                        onChange={(v) => edit((s) => (s.audio.mode = v))}
                      />
                    </Field>
                    <Field
                      label="Amp output"
                      htmlFor="audio-output"
                      warning={missing("output", draft()?.audio.outputDevice || "")}
                    >
                      <Select
                        id="audio-output"
                        value={draft()?.audio.outputDevice || ""}
                        options={outputOptions()}
                        onChange={(v) => edit((s) => (s.audio.outputDevice = v))}
                      />
                    </Field>
                    <Field
                      label="Monitor output"
                      htmlFor="audio-monitor"
                      hint="Headphones or a second output for the monitor mix."
                      warning={missing("output", draft()?.audio.monitorDevice || "")}
                    >
                      <Select
                        id="audio-monitor"
                        value={draft()?.audio.monitorDevice || ""}
                        options={monitorOptions()}
                        onChange={(v) => edit((s) => (s.audio.monitorDevice = v))}
                      />
                    </Field>
                    <Field
                      label="Input"
                      htmlFor="audio-input"
                      hint="Your kit or audio interface. It feeds the mixer input strips."
                      warning={missing("input", draft()?.audio.inputDevice || "")}
                    >
                      <Select
                        id="audio-input"
                        value={draft()?.audio.inputDevice || ""}
                        options={inputOptions()}
                        onChange={(v) => edit((s) => (s.audio.inputDevice = v))}
                      />
                    </Field>
                    <div class="field-row span-2">
                      <Field label="Sample rate" htmlFor="audio-rate">
                        <Select
                          id="audio-rate"
                          value={String(draft()?.audio.sampleRate || 0)}
                          options={rateOptions()}
                          onChange={(v) => edit((s) => (s.audio.sampleRate = Number(v)))}
                        />
                      </Field>
                      <Field label="Buffer size" htmlFor="audio-buffer">
                        <Select
                          id="audio-buffer"
                          value={String(draft()?.audio.bufferFrames || 0)}
                          options={bufferOptions()}
                          onChange={(v) => edit((s) => (s.audio.bufferFrames = Number(v)))}
                        />
                      </Field>
                    </div>
                    <p class="field-hint span-2">{bufferHint()}</p>
                  </div>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "engine"}>
                <Panel>
                  <PanelHead title="Audio engine">
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      onClick={() => RestartEngine()}
                    >
                      <Icon name="lucide:rotate-cw" />
                      Restart
                    </button>
                  </PanelHead>
                  <div class="panel-body fixed">
                    <div class="status-line">
                      <StatusDot tone={stateTone(engine().state)} label={stateText()} />
                      <LiveText class="state-text" text={stateText()} />
                    </div>
                    <div class="readout-grid">
                      <Readout label="Version" value={engine().engineVersion || "-"} />
                      <Readout label="Protocol" value={engine().protocol ? "v" + engine().protocol : "-"} />
                      <Readout label="Process" value={engine().pid ? String(engine().pid) : "-"} />
                      <Readout label="Restarts" value={String(engine().restarts || 0)} />
                    </div>
                    <div class="engine-problem" data-hidden={engine().lastError ? "false" : "true"}>
                      <LiveText class="field-warn" text={"Last engine error: " + (engine().lastError || "")} />
                    </div>
                  </div>
                  <div class="scroll" showIf={devicesLoaded() && deviceList().devices.length > 0}>
                    <table class="device-table">
                      <thead>
                        <tr>
                          <th>Device</th>
                          <th>Driver</th>
                          <th>Direction</th>
                          <th>Channels</th>
                          <th>Sample rates</th>
                        </tr>
                      </thead>
                      <tbody>
                        {deviceList().devices.map((d) => (
                          <tr key={d.id + d.direction}>
                            <td>
                              <div class="device-name">
                                <span>{d.name}</span>
                                <span class="device-id">{d.id}</span>
                              </div>
                            </td>
                            <td class="num">{d.host}</td>
                            <td>
                              <span class="tag">{d.direction}</span>
                              {d.isDefault && (
                                <span class="tag" data-tone="accent">
                                  default
                                </span>
                              )}
                            </td>
                            <td class="num">{d.maxChannels}</td>
                            <td class="num rates">{formatRates(d.sampleRates)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "library"}>
                <Panel hue="library">
                  <PanelHead title="Library">
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      onClick={addFolder}
                    >
                      <Icon name="lucide:folder-plus" />
                      Add folder
                    </button>
                  </PanelHead>
                  <PanelBody>
                    <div class="folder-list" showIf={(draft()?.library.folders.length ?? 0) > 0}>
                      {(draft()?.library.folders || []).map((f, i) => (
                        <div class="folder-row" key={f}>
                          <span class="folder-path" title={f}>
                            {f}
                          </span>
                          <button
                            class="krate-button krate-button-destructive krate-button-icon krate-button-sm"
                            type="button"
                            aria-label={"Remove " + f}
                            data-tip="Stop watching this folder"
                            onClick={() => removeFolder(f, i)}
                          >
                            <Icon name="lucide:x" />
                          </button>
                        </div>
                      ))}
                    </div>
                    <p class="empty" showIf={(draft()?.library.folders.length ?? 1) === 0}>
                      No library folder yet.
                    </p>
                    <Toggle
                      id="library-normalize"
                      label="Normalise loudness on import"
                      hint="Applies as songs are added."
                      checked={!!draft()?.library.normalizeOnImport}
                      onChange={(v) => edit((s) => (s.library.normalizeOnImport = v))}
                    />
                    <Field label="Sort songs by" htmlFor="pref-sort" hint="The order the library opens in.">
                      <Select
                        id="pref-sort"
                        value={draft()?.preferences.librarySort ?? FALLBACK_PREFERENCES.librarySort}
                        options={SORT_CHOICES}
                        onChange={(v) => prefer((p) => (p.librarySort = v))}
                      />
                    </Field>
                    <Toggle
                      id="pref-artwork"
                      label="Show artwork"
                      hint="Thumbnails beside song titles."
                      checked={draft()?.preferences.artwork ?? FALLBACK_PREFERENCES.artwork}
                      onChange={(v) => prefer((p) => (p.artwork = v))}
                    />
                    <Toggle
                      id="pref-play-on-load"
                      label="Play a song when it loads"
                      hint="Starts playback after you load a song from the library."
                      checked={draft()?.preferences.playOnLoad ?? FALLBACK_PREFERENCES.playOnLoad}
                      onChange={(v) => prefer((p) => (p.playOnLoad = v))}
                    />
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "appearance"}>
                <Panel hue="player">
                  <PanelHead title="Appearance" />
                  <PanelBody>
                    <Field label="Interface size" htmlFor="ui-scale">
                      <Select
                        id="ui-scale"
                        value={String(draft()?.appearance.uiScale || 100)}
                        options={SCALE_CHOICES.map((p) => ({ value: String(p), label: p + "%" }))}
                        onChange={(v) => edit((s) => (s.appearance.uiScale = Number(v)))}
                      />
                    </Field>
                    <Field
                      label="Glass effect"
                      htmlFor="pref-glass"
                      hint="Translucent surfaces with a soft sheen. Off can help on slower computers."
                    >
                      <Select
                        id="pref-glass"
                        value={draft()?.preferences.glass ?? FALLBACK_PREFERENCES.glass}
                        options={GLASS_CHOICES}
                        onChange={(v) => prefer((p) => (p.glass = v))}
                      />
                    </Field>
                    <Toggle
                      id="pref-tooltips"
                      label="Show tooltips"
                      hint="Short help when the pointer rests on a control."
                      checked={draft()?.preferences.tooltips ?? FALLBACK_PREFERENCES.tooltips}
                      onChange={(v) => prefer((p) => (p.tooltips = v))}
                    />
                    <Field label="Tooltip delay" htmlFor="pref-tooltip-delay">
                      <Select
                        id="pref-tooltip-delay"
                        value={String(draft()?.preferences.tooltipDelayMs ?? FALLBACK_PREFERENCES.tooltipDelayMs)}
                        options={TOOLTIP_DELAYS}
                        onChange={(v) => prefer((p) => (p.tooltipDelayMs = Number(v)))}
                      />
                    </Field>
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "mixer"}>
                <Panel>
                  <PanelHead title="Mixer" />
                  <PanelBody>
                    <Field
                      label="Peak mark hold"
                      htmlFor="pref-peak-hold"
                      hint="How long the highest level stays marked on each channel."
                    >
                      <Select
                        id="pref-peak-hold"
                        value={String(draft()?.preferences.peakHoldMs ?? FALLBACK_PREFERENCES.peakHoldMs)}
                        options={PEAK_HOLDS}
                        onChange={(v) => prefer((p) => (p.peakHoldMs = Number(v)))}
                      />
                    </Field>
                    <Field
                      label="Fader step"
                      htmlFor="pref-fader-step"
                      hint="The smallest change when you drag a fader or use the arrow keys on it."
                    >
                      <Select
                        id="pref-fader-step"
                        value={String(draft()?.preferences.faderStepDb ?? FALLBACK_PREFERENCES.faderStepDb)}
                        options={FADER_STEPS}
                        onChange={(v) => prefer((p) => (p.faderStepDb = Number(v)))}
                      />
                    </Field>
                    <Toggle
                      id="pref-reduction"
                      label="Show compressor and limiter reduction"
                      hint="A thin yellow bar appears beside a channel while its level is being reduced."
                      checked={draft()?.preferences.reductionBars ?? FALLBACK_PREFERENCES.reductionBars}
                      onChange={(v) => prefer((p) => (p.reductionBars = v))}
                    />
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "player"}>
                <Panel>
                  <PanelHead title="Player" />
                  <PanelBody>
                    <Field
                      label="Default snapping"
                      htmlFor="pref-snap"
                      hint="How loop points snap when you drag on the timeline."
                    >
                      <Select
                        id="pref-snap"
                        value={draft()?.preferences.defaultSnap ?? FALLBACK_PREFERENCES.defaultSnap}
                        options={SNAP_CHOICES}
                        onChange={(v) => prefer((p) => (p.defaultSnap = v))}
                      />
                    </Field>
                    <Toggle
                      id="pref-grid"
                      label="Show the beat grid"
                      hint="Beat and bar lines on the waveform. Snapping still works when hidden."
                      checked={draft()?.preferences.beatGrid ?? FALLBACK_PREFERENCES.beatGrid}
                      onChange={(v) => prefer((p) => (p.beatGrid = v))}
                    />
                    <Field label="Skip with arrow keys (seconds)" htmlFor="pref-seek" hint="1 to 60.">
                      <NumberInput
                        id="pref-seek"
                        class="krate-input"
                        label="Skip with arrow keys (seconds)"
                        value={draft()?.preferences.seekSeconds ?? FALLBACK_PREFERENCES.seekSeconds}
                        min={1}
                        max={60}
                        decimals={0}
                        onCommit={(v) => prefer((p) => (p.seekSeconds = v))}
                      />
                    </Field>
                    <Field label="Skip with Shift and arrow keys (seconds)" htmlFor="pref-seek-large" hint="1 to 300.">
                      <NumberInput
                        id="pref-seek-large"
                        class="krate-input"
                        label="Skip with Shift and arrow keys (seconds)"
                        value={draft()?.preferences.seekLargeSeconds ?? FALLBACK_PREFERENCES.seekLargeSeconds}
                        min={1}
                        max={300}
                        decimals={0}
                        onCommit={(v) => prefer((p) => (p.seekLargeSeconds = v))}
                      />
                    </Field>
                    <Field
                      label="Speed step (percent)"
                      htmlFor="pref-speed-step"
                      hint="Used by the minus and equals keys. 1 to 25."
                    >
                      <NumberInput
                        id="pref-speed-step"
                        class="krate-input"
                        label="Speed step (percent)"
                        value={draft()?.preferences.speedStep ?? FALLBACK_PREFERENCES.speedStep}
                        min={1}
                        max={25}
                        decimals={0}
                        onCommit={(v) => prefer((p) => (p.speedStep = v))}
                      />
                    </Field>
                    <Field
                      label="Previous restarts the song after (seconds)"
                      htmlFor="pref-restart"
                      hint="Before this point, Previous goes to the song before. 0 to 30."
                    >
                      <NumberInput
                        id="pref-restart"
                        class="krate-input"
                        label="Previous restarts the song after (seconds)"
                        value={draft()?.preferences.restartAfterSeconds ?? FALLBACK_PREFERENCES.restartAfterSeconds}
                        min={0}
                        max={30}
                        decimals={0}
                        onCommit={(v) => prefer((p) => (p.restartAfterSeconds = v))}
                      />
                    </Field>
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "metronome"}>
                <Panel>
                  <PanelHead title="Metronome" />
                  <PanelBody>
                    <Field
                      label="Tempo step (BPM)"
                      htmlFor="pref-tempo-step"
                      hint="Used by the plus and minus buttons and the Up and Down keys. 0.1 to 10."
                    >
                      <NumberInput
                        id="pref-tempo-step"
                        class="krate-input"
                        label="Tempo step (BPM)"
                        value={draft()?.preferences.tempoStep ?? FALLBACK_PREFERENCES.tempoStep}
                        min={0.1}
                        max={10}
                        decimals={1}
                        onCommit={(v) => prefer((p) => (p.tempoStep = v))}
                      />
                    </Field>
                    <Field label="Larger tempo step with Shift (BPM)" htmlFor="pref-tempo-large" hint="0.1 to 50.">
                      <NumberInput
                        id="pref-tempo-large"
                        class="krate-input"
                        label="Larger tempo step with Shift (BPM)"
                        value={draft()?.preferences.tempoStepLarge ?? FALLBACK_PREFERENCES.tempoStepLarge}
                        min={0.1}
                        max={50}
                        decimals={1}
                        onCommit={(v) => prefer((p) => (p.tempoStepLarge = v))}
                      />
                    </Field>
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "downloads"}>
                <Panel>
                  <PanelHead title="Downloads" />
                  <PanelBody>
                    <Field
                      label="Default format and quality"
                      htmlFor="pref-download"
                      hint="What a new download starts with."
                    >
                      <Select
                        id="pref-download"
                        value={draft()?.preferences.downloadChoice ?? FALLBACK_PREFERENCES.downloadChoice}
                        options={DOWNLOAD_DEFAULTS}
                        onChange={(v) => prefer((p) => (p.downloadChoice = v))}
                      />
                    </Field>
                    <Toggle
                      id="library-tool-updates"
                      label="Update yt-dlp automatically"
                      hint="Only for the copy PracticeMusic manages."
                      checked={!draft()?.library.disableToolUpdates}
                      onChange={(v) => edit((s) => (s.library.disableToolUpdates = !v))}
                    />
                    <LiveText
                      class="field-hint"
                      text={"New downloads are saved in " + (draft()?.library.folders[0] || "the library folder") + "."}
                    />
                    <div class="actions">
                      <button
                        class="krate-button krate-button-secondary krate-button-sm"
                        type="button"
                        onClick={() => setSection("packages")}
                      >
                        <Icon name="lucide:package" />
                        yt-dlp, ffmpeg and Deno in Packages
                      </button>
                    </div>
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "updates"}>
                <Panel>
                  <PanelHead title="Updates" />
                  <div class="panel-body">
                    <Toggle
                      id="pref-check-updates"
                      label="Check for updates when the app starts"
                      hint="Asks GitHub for the newest release, pre-releases included. Nothing is downloaded until you agree."
                      checked={!!draft()?.preferences.checkUpdates}
                      onChange={(v) => prefer((p) => (p.checkUpdates = v))}
                    />
                    <UpdateCheck />
                  </div>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "logs"}>
                <Panel>
                  <PanelHead title="Logs">
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      onClick={refreshLog}
                    >
                      <Icon name="lucide:refresh-cw" />
                      Refresh
                    </button>
                  </PanelHead>
                  <PanelBody>
                    <LiveText class="field-hint" text={savedLogAbout()} />
                    <div class="detail-actions">
                      <button class="krate-button krate-button-secondary" type="button" onClick={openLogs}>
                        <Icon name="lucide:folder-open" />
                        Open log folder
                      </button>
                      <button class="krate-button krate-button-secondary" type="button" onClick={copyLog}>
                        <Icon name="lucide:copy" />
                        Copy lines
                      </button>
                    </div>
                    <div role="status" showIf={!!savedLogStatus()}>
                      <LiveText class="field-hint" text={savedLogStatus()} />
                    </div>
                    <LiveText class="log-view" text={savedLog()} />
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" showIf={section() === "backup"}>
                <Panel hue="browser">
                  <PanelHead title="Backup" />
                  <PanelBody>
                    <p class="field-hint">
                      A backup holds your settings, mixer, metronome, scenes, drum settings, your own drum sound files
                      and your hands-free rules. It does not hold songs. Older settings exports can still be imported.
                    </p>
                    <div class="detail-actions">
                      <button class="krate-button krate-button-secondary" type="button" onClick={exportAll}>
                        <Icon name="lucide:download" />
                        Export backup
                      </button>
                      <button class="krate-button krate-button-secondary" type="button" onClick={importAll}>
                        <Icon name="lucide:upload" />
                        Import backup
                      </button>
                    </div>
                  </PanelBody>
                </Panel>
              </div>

              <div class="pane" data-hidden={section() === "audio" ? "false" : "true"}>
                <InputRouting shown={section() === "audio"} />
                <LatencyTools shown={section() === "audio"} />
              </div>

              <div class="pane" data-hidden={section() === "drums" ? "false" : "true"}>
                <DrumSetup shown={section() === "drums"} />
              </div>

              <div class="pane" data-hidden={section() === "metronome" ? "false" : "true"}>
                <ClickSounds shown={section() === "metronome"} />
              </div>

              <div class="pane" data-hidden={section() === "trainer" ? "false" : "true"}>
                <TrainerSettings shown={section() === "trainer"} />
              </div>

              <div class="pane" data-hidden={section() === "instruments" ? "false" : "true"}>
                <InstrumentSettings shown={section() === "instruments"} />
              </div>

              <div class="pane" data-hidden={section() === "packages" ? "false" : "true"}>
                <PackageSettings shown={section() === "packages"} />
              </div>

              <div class="pane" data-hidden={section() === "ai" ? "false" : "true"}>
                <AiSettings shown={section() === "ai"} />
              </div>

              <div class="pane" showIf={section() === "reset"}>
                <Panel>
                  <PanelHead title="Reset" />
                  <PanelBody>
                    <p class="field-hint">
                      Puts appearance, mixer, player, metronome, library and download preferences back to their
                      defaults. Audio devices, library folders, songs and rules are not changed.
                    </p>
                    <div class="detail-actions">
                      <button class="krate-button krate-button-destructive" type="button" onClick={resetPreferences}>
                        <Icon name="lucide:rotate-ccw" />
                        Reset preferences
                      </button>
                    </div>
                  </PanelBody>
                </Panel>
              </div>
            </div>
          </div>
        </main>
      </div>
    </div>
  );
}
