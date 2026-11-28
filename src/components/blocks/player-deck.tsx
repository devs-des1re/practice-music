import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import {
  PlayerCurrent,
  PlayerOpen,
  PlayerPlay,
  PlayerPause,
  PlayerSeek,
  PlayerSetSpeed,
  PlayerSetPitch,
  PlayerSetVolume,
  PlayerSetLoop,
  PlayerSetCountIn,
  PlayerSetClick,
  PlayerSetGrid,
  PlayerDetectGrid,
  PlayerSections,
  PlayerSaveSection,
  PlayerRenameSection,
  PlayerDeleteSection,
  PlayerStream,
} from "../../../api/player.go";
import { Waveform } from "./waveform";
import { FoldButton } from "../ui/fold-button";
import { Select } from "../ui/select";
import { Notice } from "../ui/notice";
import { LiveText } from "../ui/live-text";
import { NumberInput } from "../ui/number-input";
import { askConfirm, askForm, askText } from "../../lib/modal";
import { DIVIDER, openContextMenu } from "../../lib/context-menu";
import { clampNumber } from "../../lib/numbers";
import { currentPrefs, subscribePrefs } from "../../lib/prefs";
import { PlayGlyph } from "../ui/glyphs";
import { barAndBeat, formatClock, type SnapMode } from "../../lib/waveform";
import { emptyPlayer } from "../../lib/player";
import { neighbour } from "../../lib/queue";
import { pressedCommand } from "../../lib/keymap";
import { handleError, logFailure } from "../../lib/service";
import type { PlayerState, Section } from "../../lib/types";

const SNAPS = [
  { value: "beat", label: "Snap to beats" },
  { value: "bar", label: "Snap to bars" },
  { value: "off", label: "No snapping" },
];

const COUNT_INS = [
  { value: "0", label: "No count-in" },
  { value: "1", label: "1 beat count-in" },
  { value: "2", label: "2 beat count-in" },
  { value: "4", label: "4 beat count-in" },
];

const PRESETS = [50, 60, 70, 80, 90, 100];
const SECTION_NAMES = ["Intro", "Verse", "Pre-chorus", "Chorus", "Bridge", "Fill", "Solo", "Outro"];

export interface PlayerDeckProps {
  onShowLibrary: () => void;
}

export function PlayerDeck(props: PlayerDeckProps) {
  const [st, setSt] = createSignal<PlayerState>(emptyPlayer);
  const [peaks, setPeaks] = createSignal<number[]>([]);
  const [error, setError] = createSignal("");
  const [info, setInfo] = createSignal("");
  const [snap, setSnap] = createSignal<SnapMode>("beat");
  const [gridText, setGridText] = createSignal("No beat grid yet");
  const [showGrid, setShowGrid] = createSignal(true);
  const [selecting, setSelecting] = createSignal(false);
  const [sections, setSections] = createSignal<Section[]>([]);
  const [speedShown, setSpeedShown] = createSignal(100);
  const [pitchShown, setPitchShown] = createSignal(0);
  const [volumeShown, setVolumeShown] = createSignal(90);
  const [side, setSide] = createSignal("sections");
  const [reading, setReading] = createSignal(false);
  const [titleText, setTitleText] = createSignal("");
  const [subText, setSubText] = createSignal("");
  const [timeText, setTimeText] = createSignal("0:00.0");
  const [barText, setBarText] = createSignal("-");
  const [tempoText, setTempoText] = createSignal("-");
  const [loopText, setLoopText] = createSignal("Off");
  const [speedText, setSpeedText] = createSignal("100%");
  const [pitchText, setPitchText] = createSignal("0 st");
  let shownSong = -1;

  createEffect(() => {
    const next = PlayerStream();
    if (next) setSt(next);
  });

  createEffect(() => {
    const s = st();
    setSpeedShown(Math.round(s.speed * 100));
    setPitchShown(s.pitch);
    setVolumeShown(Math.round(s.volume * 100));
    setTitleText(s.loaded ? s.title || "Untitled" : "");
    setSubText(s.loaded ? s.artist || "Unknown artist" : "");
  });

  createEffect(() => {
    const s = st();
    const bb = barAndBeat(s.positionMs, s.grid);
    setTimeText(formatClock(s.positionMs));
    setBarText(s.loaded && s.grid.bpm > 0 ? bb.bar + "." + bb.beat : "-");
    setTempoText(s.loaded && s.grid.bpm > 0 ? (s.grid.bpm * s.speed).toFixed(1) : "-");
    setLoopText(s.loop.enabled ? "On " + s.loops : "Off");
  });

  createEffect(() => {
    const s = st();
    setGridText(
      s.loaded && s.grid.bpm > 0
        ? s.grid.bpm.toFixed(1) +
            " BPM, " +
            (s.grid.beatsPerBar || 4) +
            " beats per bar, beat one at " +
            Math.round(s.grid.offsetMs) +
            " ms"
        : "No beat grid yet",
    );
  });

  createEffect(() => {
    const p = pitchShown();
    setSpeedText(speedShown() + "%");
    setPitchText((p > 0 ? "+" : "") + p + " st");
  });

  createEffect(() => {
    const s = st();
    const id = s.loaded ? s.songId : 0;
    if (id === shownSong) return;
    shownSong = id;
    if (!id) {
      setPeaks([]);
      setSections([]);
      return;
    }
    setReading(true);
    PlayerCurrent()
      .then(async (restored) => {
        setPeaks(restored.peaks);
        setInfo("");
        await loadSections();
      })
      .catch((e) => {
        logFailure("could not read the loaded song", e);
        handleError(e, setError);
      })
      .finally(() => setReading(false));
  });

  async function guard(action: () => Promise<unknown>) {
    setError("");
    try {
      await action();
    } catch (e) {
      logFailure("player action failed", e);
      handleError(e, setError);
    }
  }

  async function loadSections() {
    try {
      setSections(await PlayerSections());
    } catch (e) {
      logFailure("sections failed", e);
    }
  }

  function startOfPlay(): number {
    return st().loop.enabled ? st().loop.startMs : 0;
  }

  function togglePlay() {
    if (!st().loaded) return;
    guard(() => (st().playing ? PlayerPause() : PlayerPlay()));
  }

  function stop() {
    if (!st().loaded) return;
    guard(async () => {
      await PlayerPause();
      await PlayerSeek(startOfPlay());
    });
  }

  function seekBy(delta: number) {
    if (!st().loaded) return;
    const to = Math.min(st().durationMs, Math.max(0, st().positionMs + delta));
    guard(() => PlayerSeek(to));
  }

  function previous() {
    if (!st().loaded) return;
    if (st().positionMs > currentPrefs().restartAfterSeconds * 1000) {
      guard(() => PlayerSeek(startOfPlay()));
      return;
    }
    const id = neighbour(st().songId, -1);
    if (!id) {
      guard(() => PlayerSeek(startOfPlay()));
      return;
    }
    guard(() => PlayerOpen(id));
  }

  function next() {
    if (!st().loaded) return;
    const id = neighbour(st().songId, 1);
    if (!id) {
      setInfo("That is the last song in the list.");
      return;
    }
    setInfo("");
    guard(() => PlayerOpen(id));
  }

  function stepSpeed(delta: number) {
    if (!st().loaded) return;
    const pct = Math.min(200, Math.max(25, speedShown() + delta));
    setSpeedShown(pct);
    guard(() => PlayerSetSpeed(pct / 100));
  }

  function resetTempo() {
    guard(async () => {
      await PlayerSetSpeed(1);
      await PlayerSetPitch(0);
    });
  }

  function timelineMenu(e: MouseEvent) {
    const loaded = st().loaded;
    if (!loaded) {
      openContextMenu(e, [{ label: "Show library", onSelect: () => props.onShowLibrary?.() }]);
      return;
    }
    const canvas = document.getElementById("waveform");
    const box = canvas ? canvas.getBoundingClientRect() : null;
    const at =
      box && box.width > 0
        ? Math.min(1, Math.max(0, (e.clientX - box.left) / box.width)) * st().durationMs
        : st().positionMs;
    const loop = st().loop;
    const hasLoop = loop.endMs > loop.startMs;
    openContextMenu(e, [
      { label: st().playing ? "Pause" : "Play", keys: "Space", onSelect: () => togglePlay() },
      {
        label: "Play from " + formatClock(at),
        onSelect: () =>
          guard(async () => {
            await PlayerSeek(at);
            await PlayerPlay();
          }),
      },
      { label: "Move the playhead here", onSelect: () => guard(() => PlayerSeek(at)) },
      DIVIDER,
      {
        label: selecting() ? "Cancel loop selection" : "Select a loop",
        keys: "S",
        onSelect: () => setSelecting(!selecting()),
      },
      {
        label: loop.enabled ? "Turn the loop off" : "Turn the loop on",
        keys: "L",
        disabled: !hasLoop,
        onSelect: () => toggleLoop(),
      },
      { label: "Save loop", disabled: !loop.enabled, onSelect: () => void saveSection() },
      { label: "Clear loop", disabled: !hasLoop, onSelect: () => guard(() => PlayerSetLoop(0, 0, false)) },
      DIVIDER,
      {
        label: st().click ? "Stop the metronome with the song" : "Metronome with the song",
        keys: "K",
        onSelect: () => toggleClick(),
      },
      { label: "Edit beat grid", onSelect: () => void editGrid() },
    ]);
  }

  function toggleClick() {
    if (!st().loaded) return;
    guard(() => PlayerSetClick(!st().click));
  }

  function toggleLoop() {
    const l = st().loop;
    if (l.endMs <= l.startMs) {
      setError("Press Select loop and drag on the timeline first.");
      return;
    }
    guard(() => PlayerSetLoop(l.startMs, l.endMs, !l.enabled));
  }

  function seekStep(direction: number, large: boolean) {
    const seconds = large ? currentPrefs().seekLargeSeconds : currentPrefs().seekSeconds;
    seekBy(direction * 1000 * seconds);
  }

  function stepPitch(delta: number) {
    const to = Math.min(12, Math.max(-12, Math.round(pitchShown()) + delta));
    setPitchShown(to);
    guard(() => PlayerSetPitch(to));
  }

  function stepVolume(delta: number) {
    const to = Math.min(120, Math.max(0, volumeShown() + delta));
    setVolumeShown(to);
    guard(() => PlayerSetVolume(to / 100));
  }

  function nextChoice(list: { value: string }[], value: string): string {
    const at = list.findIndex((x) => x.value === value);
    return list[(at + 1) % list.length].value;
  }

  function runPlayerKey(name: string, at: number) {
    const actions: Record<string, () => void> = {
      play: togglePlay,
      stop,
      previous,
      next,
      click: toggleClick,
      reset: resetTempo,
      back: () => seekStep(-1, false),
      forward: () => seekStep(1, false),
      "back-big": () => seekStep(-1, true),
      "forward-big": () => seekStep(1, true),
      slower: () => stepSpeed(-currentPrefs().speedStep),
      faster: () => stepSpeed(currentPrefs().speedStep),
      snap: () => setSnap(nextChoice(SNAPS, snap()) as SnapMode),
      "count-in": () => guard(() => PlayerSetCountIn(Number(nextChoice(COUNT_INS, String(st().countIn))))),
      tab: () => setSide(side() === "sections" ? "grid" : side() === "grid" ? "practice" : "sections"),
    };
    const needsSong: Record<string, () => void> = {
      start: () => void guard(() => PlayerSeek(startOfPlay())),
      select: () => setSelecting(!selecting()),
      loop: toggleLoop,
      "save-loop": () => void saveSection(),
      "clear-loop": () => void guard(() => PlayerSetLoop(0, 0, false)),
      section: () => {
        const target = sections()[at];
        if (target) applySection(target);
      },
      "pitch-down": () => stepPitch(-1),
      "pitch-up": () => stepPitch(1),
      quieter: () => stepVolume(-5),
      louder: () => stepVolume(5),
      detect: detectGrid,
      "beat-one": markBeatOne,
      grid: () => void editGrid(),
    };
    if (actions[name]) actions[name]();
    else if (st().loaded && needsSong[name]) needsSong[name]();
  }

  onMount(() => {
    let appliedSnap = "";
    onCleanup(
      subscribePrefs((p) => {
        setShowGrid(p.beatGrid);
        if (p.defaultSnap !== appliedSnap) {
          appliedSnap = p.defaultSnap;
          setSnap(p.defaultSnap as SnapMode);
        }
      }),
    );
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && selecting()) {
        setSelecting(false);
        return;
      }
      const hit = pressedCommand(e, "workspace", "player");
      if (hit) runPlayerKey(hit.id.split(".")[1], hit.at);
    };
    window.addEventListener("keydown", onKey);
    onCleanup(() => window.removeEventListener("keydown", onKey));
  });

  function applySection(s: Section) {
    guard(async () => {
      await PlayerSetLoop(s.startMs, s.endMs, true);
      await PlayerSeek(s.startMs);
    });
  }

  async function saveSection() {
    const l = st().loop;
    if (l.endMs <= l.startMs) {
      setError("Choose a loop first, then save it as a section.");
      return;
    }
    const name = await askText({
      title: "Save loop",
      message: formatClock(l.startMs) + " to " + formatClock(l.endMs),
      label: "Section name",
      confirmLabel: "Save loop",
      placeholder: "Chorus",
      suggestions: SECTION_NAMES,
      maxLength: 40,
    });
    if (!name) return;
    await guard(async () => {
      await PlayerSaveSection(name, l.startMs, l.endMs);
      await loadSections();
    });
  }

  async function renameSection(section: Section) {
    const name = await askText({
      title: "Rename section",
      label: "Section name",
      confirmLabel: "Rename",
      value: section.name,
      suggestions: SECTION_NAMES,
      maxLength: 40,
    });
    if (!name || name === section.name) return;
    await guard(async () => {
      await PlayerRenameSection(section.id, name);
      await loadSections();
    });
  }

  async function deleteSection(section: Section) {
    const yes = await askConfirm({
      title: "Delete section",
      message: "Delete the section " + section.name + "? The song is not changed.",
      confirmLabel: "Delete section",
      danger: true,
    });
    if (!yes) return;
    await guard(async () => {
      await PlayerDeleteSection(section.id);
      await loadSections();
    });
  }

  async function editGrid() {
    if (!st().loaded) return;
    const g = st().grid;
    const values = await askForm({
      title: "Edit beat grid",
      confirmLabel: "Apply",
      fields: [
        {
          key: "bpm",
          label: "Tempo in BPM (20 to 400)",
          type: "decimal",
          value: g.bpm > 0 ? String(Math.round(g.bpm * 100) / 100) : "120",
          required: true,
        },
        {
          key: "offset",
          label: "Beat one position in milliseconds",
          type: "decimal",
          value: String(Math.round(g.offsetMs)),
        },
        { key: "beats", label: "Beats per bar (1 to 32)", type: "decimal", value: String(g.beatsPerBar || 4) },
        { key: "downbeat", label: "Downbeat", type: "decimal", value: String(g.downbeat || 0) },
      ],
    });
    if (!values) return;
    const bpm = clampNumber(values.bpm, 20, 400, 2);
    if (bpm === null) {
      setError("Enter the tempo as a number.");
      return;
    }
    const beats = clampNumber(values.beats, 1, 32, 0) ?? 4;
    const offset = clampNumber(values.offset, 0, 3600000, 0) ?? 0;
    const downbeat = clampNumber(values.downbeat, 0, beats - 1, 0) ?? 0;
    guard(async () => {
      await PlayerSetGrid(bpm, offset, beats, downbeat);
      setInfo("Beat grid saved.");
    });
  }

  function detectGrid() {
    guard(async () => {
      const g = await PlayerDetectGrid();
      setInfo("Tempo detected: " + g.bpm.toFixed(1) + " BPM.");
    });
  }

  function markBeatOne() {
    const g = st().grid;
    if (g.bpm <= 0) {
      setError("Set or detect the tempo first.");
      return;
    }
    const offset = Math.round(st().positionMs % (60000 / g.bpm));
    guard(async () => {
      await PlayerSetGrid(g.bpm, offset, g.beatsPerBar || 4, g.downbeat || 0);
      setInfo("Beat one moved to the playhead.");
    });
  }

  return (
    <section class="panel ws-panel player-panel" data-panel="player" aria-label="Player">
      <header class="transport" data-drag="true">
        <div class="tp-group">
          <button
            class="tp-btn"
            type="button"
            aria-label="Previous"
            data-tip="Restart or previous song"
            data-command="player.previous"
            disabled={!st().loaded}
            onClick={previous}
          >
            <Icon name="lucide:skip-back" />
          </button>
          <button
            class="tp-btn"
            type="button"
            aria-label="Stop"
            data-tip="Stop and return"
            data-command="player.stop"
            disabled={!st().loaded}
            onClick={stop}
          >
            <Icon name="lucide:square" />
          </button>
          <button
            class="tp-btn tp-play"
            type="button"
            aria-label="Play or pause"
            data-tip="Play or pause"
            data-command="player.play"
            data-on={st().playing ? "true" : "false"}
            disabled={!st().loaded}
            onClick={togglePlay}
          >
            <PlayGlyph on={st().playing} />
          </button>
          <button
            class="tp-btn"
            type="button"
            aria-label="Next"
            data-tip="Next song"
            data-command="player.next"
            disabled={!st().loaded}
            onClick={next}
          >
            <Icon name="lucide:skip-forward" />
          </button>
          <span class="tp-gap" />
          <button
            class="tp-btn tp-select tp-click"
            type="button"
            aria-label="Click with the song"
            aria-pressed={st().click}
            data-tip="Play the metronome in time with this song"
            data-command="player.click"
            data-on={st().click ? "true" : "false"}
            disabled={!st().loaded}
            onClick={toggleClick}
          >
            <Icon name="lucide:metronome" />
            Click with song
          </button>
          <button
            class="tp-btn tp-select"
            type="button"
            aria-label="Select a loop"
            aria-pressed={selecting()}
            data-tip="Select a loop, then drag on the timeline. Esc cancels."
            data-command="player.select"
            data-on={selecting() ? "true" : "false"}
            disabled={!st().loaded}
            onClick={() => setSelecting(!selecting())}
          >
            <Icon name="lucide:square-dashed-mouse-pointer" />
            Select loop
          </button>
          <button
            class="tp-btn"
            type="button"
            aria-label="Loop on or off"
            data-tip="Loop on or off"
            data-command="player.loop"
            data-on={st().loop.enabled ? "true" : "false"}
            disabled={!st().loaded}
            onClick={toggleLoop}
          >
            <Icon name="lucide:repeat" />
          </button>
          <button
            class="tp-btn"
            type="button"
            aria-label="Clear the loop"
            data-tip="Clear the loop"
            data-command="player.clear-loop"
            disabled={!st().loaded || st().loop.endMs <= st().loop.startMs}
            onClick={() => guard(() => PlayerSetLoop(0, 0, false))}
          >
            <Icon name="lucide:circle-x" />
          </button>
        </div>

        <div class="lcd" aria-label="Position">
          <div class="lcd-cell">
            <span class="lcd-label">Time</span>
            <LiveText class="lcd-value" text={timeText()} />
          </div>
          <div class="lcd-cell">
            <span class="lcd-label">Bar</span>
            <LiveText class="lcd-value" text={barText()} />
          </div>
          <div class="lcd-cell">
            <span class="lcd-label">Tempo</span>
            <LiveText class="lcd-value" text={tempoText()} />
          </div>
          <div class="lcd-cell">
            <span class="lcd-label">Loop</span>
            <LiveText class="lcd-value" text={loopText()} />
          </div>
        </div>

        <div class="tp-params">
          <div class="param">
            <span class="param-label">Speed</span>
            <input
              id="speed"
              class="range"
              type="range"
              min="25"
              max="200"
              step="1"
              aria-label="Speed"
              data-tip="Playback speed. Double-click to reset."
              disabled={!st().loaded}
              value={String(speedShown())}
              onInput={(e: Event) => setSpeedShown(Number((e.target as HTMLInputElement).value))}
              onChange={(e: Event) => guard(() => PlayerSetSpeed(Number((e.target as HTMLInputElement).value) / 100))}
              onDoubleClick={() => guard(() => PlayerSetSpeed(1))}
            />
            <LiveText class="param-value" text={speedText()} />
          </div>
          <div class="param">
            <span class="param-label">Pitch</span>
            <input
              id="pitch"
              class="range"
              type="range"
              min="-12"
              max="12"
              step="1"
              aria-label="Pitch in semitones"
              data-tip="Pitch in semitones. Double-click to reset."
              disabled={!st().loaded}
              value={String(pitchShown())}
              onInput={(e: Event) => setPitchShown(Number((e.target as HTMLInputElement).value))}
              onChange={(e: Event) => guard(() => PlayerSetPitch(Number((e.target as HTMLInputElement).value)))}
              onDoubleClick={() => guard(() => PlayerSetPitch(0))}
            />
            <LiveText class="param-value" text={pitchText()} />
          </div>
          <div class="param">
            <span class="param-label">Volume</span>
            <input
              id="volume"
              class="range"
              type="range"
              min="0"
              max="120"
              step="1"
              aria-label="Song volume"
              data-tip="Song volume. Double-click to reset."
              disabled={!st().loaded}
              value={String(volumeShown())}
              onInput={(e: Event) => setVolumeShown(Number((e.target as HTMLInputElement).value))}
              onChange={(e: Event) => guard(() => PlayerSetVolume(Number((e.target as HTMLInputElement).value) / 100))}
              onDoubleClick={() => guard(() => PlayerSetVolume(0.9))}
            />
            <NumberInput
              id="volume-number"
              class="param-value level-input"
              label="Song volume in percent"
              tip="Song volume. Type a number and press Enter."
              unit="percent"
              value={volumeShown()}
              min={0}
              max={120}
              decimals={0}
              disabled={!st().loaded}
              onCommit={(v) => {
                setVolumeShown(v);
                guard(() => PlayerSetVolume(v / 100));
              }}
            />
          </div>
        </div>
        <FoldButton />
      </header>

      <div class="panel-notices" showIf={!!error() || !!info()}>
        <div showIf={!!error()}>
          <Notice tone="bad" text={error()} />
        </div>
        <div showIf={!!info() && !error()}>
          <Notice tone="ok" text={info()} />
        </div>
      </div>

      <div class="timeline-bar">
        <div class="tp-song">
          <LiveText class="tp-title" text={titleText()} />
          <LiveText class="tp-artist" text={subText()} />
        </div>
        <div class="timeline-options">
          <Select
            id="count-in"
            label="Count-in"
            value={String(st().countIn)}
            options={COUNT_INS}
            onChange={(v) => guard(() => PlayerSetCountIn(Number(v)))}
          />
          <Select id="snap" label="Snapping" value={snap()} options={SNAPS} onChange={(v) => setSnap(v as SnapMode)} />
        </div>
      </div>

      <div class="timeline" onContextMenu={timelineMenu}>
        <div class="timeline-empty" data-on={!st().loaded ? "true" : "false"}>
          <span class="timeline-title">
            <Icon name="lucide:audio-waveform" />
            No song loaded
          </span>
          <span class="timeline-hint">Double-click a song in the library to load it.</span>
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            onClick={props.onShowLibrary}
          >
            <Icon name="lucide:library-big" />
            Show library
          </button>
        </div>
        <div class="timeline-empty" data-on={st().loaded && reading() ? "true" : "false"}>
          <span class="timeline-title">
            <Icon name="lucide:loader" />
            Reading the waveform
          </span>
        </div>
        <div class="timeline-inner" showIf={st().loaded}>
          <Waveform
            peaks={peaks()}
            durationMs={st().durationMs}
            positionMs={st().positionMs}
            loopStart={st().loop.startMs}
            loopEnd={st().loop.endMs}
            loopOn={st().loop.enabled}
            gridBpm={st().grid.bpm}
            gridOffset={st().grid.offsetMs}
            gridBeats={st().grid.beatsPerBar}
            gridDownbeat={st().grid.downbeat}
            snap={snap()}
            showGrid={showGrid()}
            selecting={selecting()}
            onSelected={() => setSelecting(false)}
            markers={sections().map((s) => ({ name: s.name, startMs: s.startMs, endMs: s.endMs }))}
            onSeek={(ms) => guard(() => PlayerSeek(ms))}
            onLoop={(s, e) => guard(() => PlayerSetLoop(s, e, true))}
            onMarker={(i) => {
              const target = sections()[i];
              if (target) applySection(target);
            }}
          />
        </div>
      </div>

      <footer class="deck-foot">
        <div class="foot-tabs tabs">
          <button
            class="tab"
            type="button"
            data-active={side() === "sections" ? "true" : "false"}
            onClick={() => setSide("sections")}
          >
            Sections
          </button>
          <button
            class="tab"
            type="button"
            data-active={side() === "grid" ? "true" : "false"}
            onClick={() => setSide("grid")}
          >
            Beat grid
          </button>
          <button
            class="tab"
            type="button"
            data-active={side() === "practice" ? "true" : "false"}
            onClick={() => setSide("practice")}
          >
            Speed
          </button>
        </div>

        <div class="foot-body" showIf={side() === "sections"}>
          <div class="section-chips">
            <span class="field-hint" showIf={sections().length === 0}>
              Press Select loop, drag on the timeline, then save it here.
            </span>
            {sections().map((s) => (
              <span class="section-chip" key={s.id}>
                <button
                  class="section-chip-main"
                  type="button"
                  data-tip={formatClock(s.startMs) + " to " + formatClock(s.endMs)}
                  onClick={() => applySection(s)}
                >
                  {s.name}
                </button>
                <button
                  class="section-chip-x"
                  type="button"
                  aria-label={"Rename " + s.name}
                  data-tip="Rename this section"
                  onClick={() => renameSection(s)}
                >
                  <Icon name="lucide:pencil" />
                </button>
                <button
                  class="section-chip-x"
                  type="button"
                  aria-label={"Delete " + s.name}
                  data-tip="Delete this section"
                  onClick={() => deleteSection(s)}
                >
                  <Icon name="lucide:trash-2" />
                </button>
              </span>
            ))}
          </div>
          <button
            class="krate-button krate-button-secondary krate-button-sm foot-action"
            type="button"
            disabled={!st().loop.enabled}
            data-tip="Save the current loop as a section"
            data-command="player.save-loop"
            onClick={saveSection}
          >
            <Icon name="lucide:bookmark-plus" />
            Save loop
          </button>
        </div>

        <div class="foot-body" showIf={side() === "grid"}>
          <LiveText class="grid-summary mono" text={gridText()} />
          <div class="grid-actions">
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              disabled={!st().loaded}
              data-tip="Find the tempo from the audio"
              data-command="player.detect"
              onClick={detectGrid}
            >
              <Icon name="lucide:scan-search" />
              Detect
            </button>
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              disabled={!st().loaded}
              data-tip="Move beat one to the playhead"
              data-command="player.beat-one"
              onClick={markBeatOne}
            >
              <Icon name="lucide:flag" />
              Beat one here
            </button>
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              disabled={!st().loaded}
              onClick={editGrid}
            >
              <Icon name="lucide:pencil" />
              Edit grid
            </button>
          </div>
        </div>

        <div class="foot-body" showIf={side() === "practice"}>
          <span class="field-hint">Play at</span>
          <div class="segmented">
            {PRESETS.map((p) => (
              <button
                class="segment"
                type="button"
                key={p}
                data-active={speedShown() === p ? "true" : "false"}
                data-tip={"Play at " + p + " percent"}
                onClick={() => guard(() => PlayerSetSpeed(p / 100))}
              >
                {p + "%"}
              </button>
            ))}
          </div>
          <button
            class="krate-button krate-button-secondary"
            type="button"
            data-tip="Reset speed and pitch"
            data-command="player.reset"
            onClick={resetTempo}
          >
            <Icon name="lucide:rotate-ccw" />
            Reset
          </button>
        </div>
      </footer>
    </section>
  );
}
