import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { openFile } from "@krate/app/dialog";
import { AudioStream } from "../../../api/audio.go";
import {
  GetMetronome,
  SetMetronomeState,
  MetronomeStart,
  MetronomeStop,
  TapTempo,
  LoadMetronomeSound,
  ClearMetronomeSound,
  SessionEpoch,
  BeatStream,
} from "../../../api/session.go";
import { Field } from "../ui/field";
import { FoldButton } from "../ui/fold-button";
import { Select } from "../ui/select";
import { RunGlyph } from "../ui/glyphs";
import { Notice } from "../ui/notice";
import { LiveText } from "../ui/live-text";
import { NumberInput } from "../ui/number-input";
import { askConfirm, askForm } from "../../lib/modal";
import { clampNumber } from "../../lib/numbers";
import { DIVIDER, openContextMenu } from "../../lib/context-menu";
import { PlayerSetClick, PlayerStream } from "../../../api/player.go";
import { currentPrefs } from "../../lib/prefs";
import { SUBDIVISIONS, accentLabel, barCaption, cleanBpm, cycleAccent, polyLabel } from "../../lib/mixer";
import { pressedCommand } from "../../lib/keymap";
import { handleError, onRefresh, startAudioForUser, logFailure } from "../../lib/service";
import type { AudioState, MetronomeSetup } from "../../lib/types";

const emptyCfg: MetronomeSetup = {
  bpm: 120,
  volume: 0.5,
  beatsPerBar: 4,
  subdivision: 1,
  subLevel: 0.55,
  accents: [3, 2, 2, 2],
  polyBeats: 0,
  polyLevel: 0.8,
  playBars: 1,
  silentBars: 0,
  sound: "click",
  customSounds: {},
};

const emptyAudio = {
  running: false,
  streamLatencyMs: 0,
  periodMs: 0,
  error: "",
  metronome: { running: false },
} as unknown as AudioState;

const SOUNDS = [
  { value: "click", label: "Click" },
  { value: "wood", label: "Wood block" },
  { value: "beep", label: "Beep" },
  { value: "hat", label: "Hi-hat" },
  { value: "cowbell", label: "Cowbell" },
];

const BEATS = Array.from({ length: 16 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) }));

const POLYS = [
  { value: "0", label: "Off" },
  ...Array.from({ length: 11 }, (_, i) => ({ value: String(i + 2), label: String(i + 2) })),
];

const ROLES = [
  { role: "accent", label: "Accent" },
  { role: "beat", label: "Beat" },
  { role: "sub", label: "Subdivision" },
  { role: "poly", label: "Polyrhythm" },
];

const LARGE_KEY = "pm.metronome.large";

const AUDIO_PATTERNS = ["*.wav", "*.mp3", "*.flac", "*.ogg", "*.m4a", "*.opus"];

function baseName(path: string): string {
  const parts = path.split(/[\\/]/);
  return parts[parts.length - 1] || path;
}

export function MetronomeDeck() {
  const [cfg, setCfg] = createSignal<MetronomeSetup>(emptyCfg);
  const [audio, setAudio] = createSignal<AudioState>(emptyAudio);
  const [shown, setShown] = createSignal({ beat: -1, bar: 0, level: 2, silent: false });
  const [error, setError] = createSignal("");
  const [bpmText, setBpmText] = createSignal("120");
  const [volumeShown, setVolumeShown] = createSignal(50);
  const [subShown, setSubShown] = createSignal(55);
  const [polyShown, setPolyShown] = createSignal(80);
  const [captionText, setCaptionText] = createSignal("Stopped");
  const [songClick, setSongClick] = createSignal(false);
  const [songPlaying, setSongPlaying] = createSignal(false);
  const [songBpm, setSongBpm] = createSignal(0);
  const [songLoaded, setSongLoaded] = createSignal(false);
  const [view, setView] = createSignal("play");
  const [silentText, setSilentText] = createSignal("Off");
  const [large, setLarge] = createSignal(false);
  createEffect(() => {
    const next = AudioStream();
    if (next) setAudio(next);
  });

  createEffect(() => {
    const c = cfg();
    setBpmText(c.bpm.toFixed(c.bpm % 1 === 0 ? 0 : 1));
    setVolumeShown(Math.round(c.volume * 100));
    setSubShown(Math.round(c.subLevel * 100));
    setPolyShown(Math.round(c.polyLevel * 100));
    setSilentText(c.silentBars > 0 ? "Play " + c.playBars + ", then " + c.silentBars + " silent" : "Off");
  });

  createEffect(() => {
    SessionEpoch();
    GetMetronome()
      .then((next) => setCfg(next))
      .catch((e) => logFailure("metronome settings failed", e));
  });

  createEffect(() => {
    const p = PlayerStream();
    if (!p) return;
    setSongClick(p.click);
    setSongLoaded(p.loaded);
    setSongPlaying(p.loaded && p.click && p.playing);
    setSongBpm(p.loaded && p.grid.bpm > 0 ? p.grid.bpm * p.speed : 0);
  });

  const beatSeen = { seq: -1 };

  createEffect(() => {
    const frame = BeatStream();
    if (!frame) return;
    if (!(audio().metronome.running || songPlaying())) {
      beatSeen.seq = frame.seq;
      return;
    }
    if (frame.seq === beatSeen.seq) return;
    const lead = audio().streamLatencyMs > 0 ? audio().streamLatencyMs : audio().periodMs;
    const delay = Math.min(150, Math.max(0, lead || 0));
    const timer = setTimeout(
      () => setShown({ beat: frame.beat, bar: frame.bar, level: frame.level, silent: frame.silent }),
      delay,
    );
    onCleanup(() => clearTimeout(timer));
  });

  createEffect(() => {
    const b = shown();
    const idle =
      songClick() && songBpm() > 0 ? "Ready to click with the song at " + songBpm().toFixed(1) + " BPM" : "Stopped";
    const counted =
      b.beat >= 0 ? (b.silent ? "Silent bar. " : "") + barCaption(b.bar, b.beat, cfg().beatsPerBar) : idle;
    setCaptionText(songPlaying() ? "With the song at " + songBpm().toFixed(1) + " BPM" : counted);
  });

  createEffect(() => {
    if (!(audio().metronome.running || songPlaying())) setShown({ beat: -1, bar: 0, level: 2, silent: false });
  });

  async function guard(action: () => Promise<unknown>) {
    setError("");
    try {
      await action();
    } catch (e) {
      logFailure("metronome action failed", e);
      handleError(e, setError);
    }
  }

  function update(patch: Record<string, unknown>) {
    const next = { ...cfg(), ...patch } as MetronomeSetup;
    setCfg(next);
    guard(async () => {
      const saved = await SetMetronomeState(next);
      setCfg(saved);
    });
  }

  function setTempo(value: number) {
    update({ bpm: cleanBpm(value) });
  }

  function nudge(direction: number, large: boolean) {
    const step = large ? currentPrefs().tempoStepLarge : currentPrefs().tempoStep;
    setTempo(cfg().bpm + direction * step);
  }

  function metronomeMenu(e: MouseEvent) {
    if (e.target instanceof HTMLInputElement) return;
    openContextMenu(e, [
      {
        label: audio().metronome.running ? "Stop the click" : "Start the click",
        keys: "M",
        onSelect: () => toggleRun(),
      },
      { label: "Tap tempo", keys: "T", onSelect: () => tap() },
      {
        label: songClick() ? "Stop clicking with the song" : "Click with the song",
        keys: "K",
        disabled: !songLoaded(),
        onSelect: () => void guard(() => PlayerSetClick(!songClick())),
      },
      DIVIDER,
      { label: large() ? "Standard display" : "Large display", onSelect: () => toggleLarge() },
      { label: "Tempo view", disabled: view() === "play", onSelect: () => setView("play") },
      { label: "Beats and accents", disabled: view() === "time", onSelect: () => setView("time") },
      { label: "Options", disabled: view() === "setup", onSelect: () => setView("setup") },
    ]);
  }

  function toggleLarge() {
    const next = !large();
    setLarge(next);
    try {
      localStorage.setItem(LARGE_KEY, next ? "1" : "0");
    } catch {
      return;
    }
  }

  async function ensureAudio() {
    if (audio().running) return;
    await startAudioForUser();
  }

  function toggleRun() {
    guard(async () => {
      await ensureAudio();
      if (audio().metronome.running) await MetronomeStop();
      else await MetronomeStart();
    });
  }

  function tap() {
    guard(async () => {
      await ensureAudio();
      const res = await TapTempo();
      if (res.found) setCfg({ ...cfg(), bpm: res.bpm });
    });
  }

  function cycle(index: number) {
    const accents = cfg().accents.slice();
    accents[index] = cycleAccent(accents[index]);
    update({ accents });
  }

  function chooseSound(role: string) {
    guard(async () => {
      const files = await openFile({
        title: role === "all" ? "Choose a click sound" : "Choose a sound for " + role,
        filters: [{ name: "Audio", patterns: AUDIO_PATTERNS }],
      });
      if (!files || files.length === 0) return;
      await ensureAudio();
      setCfg(await LoadMetronomeSound(role, files[0]));
    });
  }

  async function resetSound(role: string) {
    const label = ROLES.find((r) => r.role === role)?.label;
    const yes = await askConfirm({
      title: label ? "Remove custom sound" : "Remove all custom sounds",
      message: label
        ? "Go back to the built-in sound for " + label.toLowerCase() + "?"
        : "Go back to the built-in sound for every beat?",
      confirmLabel: "Use built-in",
      danger: true,
    });
    if (!yes) return;
    guard(async () => {
      setCfg(await ClearMetronomeSound(role));
    });
  }

  async function editSilentBars() {
    const values = await askForm({
      title: "Silent bars",
      message:
        "The click plays for some bars, then goes quiet so you can hold the time yourself. Use 0 silent bars to turn this off.",
      confirmLabel: "Apply",
      fields: [
        {
          key: "play",
          label: "Bars with the click (1 to 64)",
          type: "decimal",
          value: String(cfg().playBars),
          required: true,
        },
        {
          key: "silent",
          label: "Silent bars (0 to 64)",
          type: "decimal",
          value: String(cfg().silentBars),
          required: true,
        },
      ],
    });
    if (!values) return;
    update({
      playBars: clampNumber(values.play, 1, 64, 0) ?? cfg().playBars,
      silentBars: clampNumber(values.silent, 0, 64, 0) ?? cfg().silentBars,
    });
  }

  function stepClickVolume(delta: number) {
    update({ volume: Math.min(1, Math.max(0, Math.round((cfg().volume + delta) * 100) / 100)) });
  }

  function stepBeats(delta: number) {
    update({ beatsPerBar: Math.min(BEATS.length, Math.max(1, cfg().beatsPerBar + delta)) });
  }

  function nextSubdivision() {
    const at = SUBDIVISIONS.findIndex((x) => x.value === String(cfg().subdivision));
    update({ subdivision: Number(SUBDIVISIONS[(at + 1) % SUBDIVISIONS.length].value) });
  }

  function runMetroKey(name: string, at: number) {
    const actions: Record<string, () => void> = {
      run: toggleRun,
      tap,
      faster: () => nudge(1, false),
      slower: () => nudge(-1, false),
      "faster-big": () => nudge(1, true),
      "slower-big": () => nudge(-1, true),
      quieter: () => stepClickVolume(-0.05),
      louder: () => stepClickVolume(0.05),
      fewer: () => stepBeats(-1),
      more: () => stepBeats(1),
      subdivision: nextSubdivision,
      accent: () => {
        if (at < cfg().accents.length) cycle(at);
      },
      large: toggleLarge,
      view: () => setView(view() === "play" ? "time" : view() === "time" ? "setup" : "play"),
      silent: () => void editSilentBars(),
    };
    actions[name]?.();
  }

  onMount(() => {
    setLarge(localStorage.getItem(LARGE_KEY) === "1");
    const off = onRefresh(() => {
      GetMetronome()
        .then((next) => setCfg(next))
        .catch((e) => handleError(e, setError));
    });
    onCleanup(off);
    const onKey = (e: KeyboardEvent) => {
      const hit = pressedCommand(e, "workspace", "metro");
      if (hit) runMetroKey(hit.id.split(".")[1], hit.at);
    };
    window.addEventListener("keydown", onKey);
    onCleanup(() => window.removeEventListener("keydown", onKey));
  });

  return (
    <section
      class="panel ws-panel metro-panel"
      data-panel="metronome"
      data-size={large() ? "large" : "standard"}
      aria-label="Metronome"
      onContextMenu={metronomeMenu}
    >
      <header class="panel-head" data-drag="true">
        <h2 class="panel-title">
          <Icon name="lucide:metronome" />
          Metronome
        </h2>
        <div class="metro-mini">
          <button
            class="tp-btn mini-run"
            type="button"
            aria-label="Start or stop the click"
            data-tip="Start or stop the click"
            data-command="metro.run"
            data-on={audio().metronome.running ? "true" : "false"}
            onClick={toggleRun}
          >
            <RunGlyph on={audio().metronome.running} />
          </button>
          <LiveText class="mini-bpm mono" text={bpmText() + " BPM"} />
          <div class="mini-leds" aria-hidden="true">
            {cfg().accents.map((level, i) => (
              <span
                class="mini-led"
                key={i}
                data-level={String(level)}
                data-on={shown().beat === i ? "true" : "false"}
              />
            ))}
          </div>
        </div>
        <div class="panel-tools">
          <div class="segmented metro-tabs">
            <button
              class="segment"
              type="button"
              data-active={view() === "play" ? "true" : "false"}
              onClick={() => setView("play")}
            >
              Tempo
            </button>
            <button
              class="segment"
              type="button"
              data-active={view() === "time" ? "true" : "false"}
              onClick={() => setView("time")}
            >
              Beats
            </button>
            <button
              class="segment"
              type="button"
              data-active={view() === "setup" ? "true" : "false"}
              onClick={() => setView("setup")}
            >
              Options
            </button>
          </div>
          <button
            class="krate-button krate-button-ghost krate-button-icon krate-button-sm size-button"
            type="button"
            aria-label="Large display"
            data-tip="Large display for playing along"
            data-command="metro.large"
            data-on={large() ? "true" : "false"}
            onClick={toggleLarge}
          >
            <Icon name="lucide:maximize-2" />
          </button>
          <FoldButton />
        </div>
      </header>

      <div class="panel-notices" showIf={!!error()}>
        <div>
          <Notice tone="bad" text={error()} />
        </div>
      </div>

      <div class="metro-body" showIf={view() === "play"}>
        <div class="metro-top">
          <label class="bpm-lcd" data-tip="Tempo. Up and Down keys nudge it.">
            <NumberInput
              id="metro-tempo"
              class="bpm-input"
              label="Tempo in beats per minute"
              value={cfg().bpm}
              min={20}
              max={400}
              decimals={1}
              onCommit={setTempo}
            />
            <span class="bpm-unit">BPM</span>
          </label>
          <div class="bpm-steps">
            <button
              class="tp-btn"
              type="button"
              aria-label="Faster"
              data-tip="Faster. Hold Shift for the larger step."
              data-command="metro.faster"
              onClick={(e: MouseEvent) => nudge(1, e.shiftKey)}
            >
              <Icon name="lucide:plus" />
            </button>
            <button
              class="tp-btn"
              type="button"
              aria-label="Slower"
              data-tip="Slower. Hold Shift for the larger step."
              data-command="metro.slower"
              onClick={(e: MouseEvent) => nudge(-1, e.shiftKey)}
            >
              <Icon name="lucide:minus" />
            </button>
          </div>
        </div>

        <div class="beat-leds" aria-label="Beat indicator" data-rows={cfg().beatsPerBar > 8 ? "2" : "1"}>
          {cfg().accents.map((level, i) => (
            <div
              class="beat-led"
              key={i}
              data-level={String(level)}
              data-on={shown().beat === i ? "true" : "false"}
              data-silent={shown().silent ? "true" : "false"}
            >
              {String(i + 1)}
            </div>
          ))}
        </div>
        <LiveText class="metro-caption" text={captionText()} />

        <div class="metro-actions">
          <button
            class="krate-button krate-button-primary"
            type="button"
            data-tip="Start or stop the click"
            data-command="metro.run"
            onClick={toggleRun}
          >
            <RunGlyph on={audio().metronome.running} offLabel="Start" onLabel="Stop" />
          </button>
          <button
            class="krate-button krate-button-secondary"
            type="button"
            data-tip="Tap the tempo"
            data-command="metro.tap"
            onClick={tap}
          >
            <Icon name="lucide:hand" />
            Tap
          </button>
          <button
            class="krate-button krate-button-secondary song-click"
            type="button"
            aria-pressed={songClick()}
            data-on={songClick() ? "true" : "false"}
            data-tip="Click in time with the loaded song, at its tempo"
            data-command="player.click"
            disabled={!songLoaded()}
            onClick={() => guard(() => PlayerSetClick(!songClick()))}
          >
            <Icon name="lucide:audio-waveform" />
            Click with song
          </button>
        </div>

        <div class="param param-wide metro-volume">
          <span class="param-label">Volume</span>
          <input
            class="range"
            type="range"
            min="0"
            max="100"
            step="1"
            aria-label="Metronome volume"
            data-tip="Click volume"
            value={String(volumeShown())}
            onInput={(e: Event) => setVolumeShown(Number((e.target as HTMLInputElement).value))}
            onChange={(e: Event) => update({ volume: Number((e.target as HTMLInputElement).value) / 100 })}
          />
          <NumberInput
            id="metro-volume-number"
            class="param-value level-input"
            label="Metronome volume in percent"
            tip="Click volume. Type a number and press Enter."
            unit="percent"
            value={volumeShown()}
            min={0}
            max={100}
            decimals={0}
            onCommit={(v) => {
              setVolumeShown(v);
              update({ volume: v / 100 });
            }}
          />
        </div>
      </div>

      <div class="metro-setup metro-time" showIf={view() === "time"}>
        <div class="setup-block">
          <span class="setup-title">Time</span>
          <div class="metro-fields">
            <div class="field">
              <label class="field-label" for="beats">
                Beats per bar
              </label>
              <Select
                id="beats"
                label="Beats per bar"
                value={String(cfg().beatsPerBar)}
                options={BEATS}
                onChange={(v) => update({ beatsPerBar: Number(v) })}
              />
            </div>
            <div class="field">
              <label class="field-label" for="subdivision">
                Subdivision
              </label>
              <Select
                id="subdivision"
                label="Subdivision"
                value={String(cfg().subdivision)}
                options={SUBDIVISIONS}
                onChange={(v) => update({ subdivision: Number(v) })}
              />
            </div>
          </div>
          <div class="ctrl-line">
            <span class="ctrl-label">Sub level</span>
            <input
              class="range"
              type="range"
              min="0"
              max="100"
              step="1"
              aria-label="Subdivision level"
              value={String(subShown())}
              onInput={(e: Event) => setSubShown(Number((e.target as HTMLInputElement).value))}
              onChange={(e: Event) => update({ subLevel: Number((e.target as HTMLInputElement).value) / 100 })}
            />
            <LiveText class="ctrl-value" text={subShown() + "%"} />
          </div>
        </div>

        <div class="setup-block">
          <span class="setup-title">Accents</span>
          <div class="accent-row" data-rows={cfg().beatsPerBar > 8 ? "2" : "1"}>
            {cfg().accents.map((level, i) => (
              <button
                class="accent-button"
                type="button"
                key={i}
                data-level={String(level)}
                aria-label={"Beat " + (i + 1) + ": " + accentLabel(level)}
                data-tip={accentLabel(level) + ". Click to change."}
                onClick={() => cycle(i)}
              >
                <span class="accent-bar" />
                <span class="accent-index">{String(i + 1)}</span>
              </button>
            ))}
          </div>
          <p class="field-hint">Click a beat to change its accent. A taller bar is louder.</p>
        </div>
      </div>

      <div class="metro-setup" showIf={view() === "setup"}>
        <div class="setup-block">
          <span class="setup-title">Polyrhythm</span>
          <div class="field-row compact">
            <Field label={polyLabel(cfg().polyBeats, cfg().beatsPerBar)} htmlFor="poly">
              <Select
                id="poly"
                label="Polyrhythm"
                value={String(cfg().polyBeats)}
                options={POLYS}
                onChange={(v) => update({ polyBeats: Number(v) })}
              />
            </Field>
            <Field label={"Level " + polyShown() + "%"} htmlFor="poly-level">
              <input
                id="poly-level"
                class="range"
                type="range"
                min="0"
                max="100"
                step="1"
                value={String(polyShown())}
                onInput={(e: Event) => setPolyShown(Number((e.target as HTMLInputElement).value))}
                onChange={(e: Event) => update({ polyLevel: Number((e.target as HTMLInputElement).value) / 100 })}
              />
            </Field>
          </div>
        </div>

        <div class="setup-block">
          <span class="setup-title">Silent bars</span>
          <div class="setup-row">
            <LiveText class="setup-summary" text={silentText()} />
            <button class="krate-button krate-button-secondary krate-button-sm" type="button" onClick={editSilentBars}>
              <Icon name="lucide:pencil" />
              Set silent bars
            </button>
          </div>
        </div>

        <div class="setup-block">
          <span class="setup-title">Sound</span>
          <Select
            id="sound"
            label="Built-in sound"
            value={cfg().sound}
            options={SOUNDS}
            onChange={(v) => update({ sound: v })}
          />
          <div class="sound-list">
            {ROLES.map((r) => (
              <div class="sound-row" key={r.role}>
                <span class="sound-role">{r.label}</span>
                <span class="sound-file mono" title={cfg().customSounds[r.role] || ""}>
                  {cfg().customSounds[r.role] ? baseName(cfg().customSounds[r.role]) : "Built-in"}
                </span>
                <button
                  class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
                  type="button"
                  aria-label={"Choose a file for " + r.label}
                  data-tip="Choose a file"
                  onClick={() => chooseSound(r.role)}
                >
                  <Icon name="lucide:folder-open" />
                </button>
                <button
                  class="krate-button krate-button-destructive krate-button-icon krate-button-sm"
                  type="button"
                  aria-label={"Reset " + r.label}
                  data-tip="Back to built-in"
                  disabled={!cfg().customSounds[r.role]}
                  onClick={() => resetSound(r.role)}
                >
                  <Icon name="lucide:rotate-ccw" />
                </button>
              </div>
            ))}
          </div>
          <div class="detail-actions">
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              onClick={() => chooseSound("all")}
            >
              Same sound for all
            </button>
            <button
              class="krate-button krate-button-destructive krate-button-sm"
              type="button"
              onClick={() => resetSound("all")}
            >
              Reset all sounds
            </button>
          </div>
        </div>
      </div>
    </section>
  );
}
