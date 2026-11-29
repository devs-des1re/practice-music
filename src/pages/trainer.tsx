import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { openFile } from "@krate/app/dialog";
import {
  TrainerCalibrate,
  TrainerChart,
  TrainerCharts,
  TrainerClearHistory,
  TrainerDeleteChart,
  TrainerGet,
  TrainerHistory,
  TrainerImportChart,
  TrainerSetOffset,
  TrainerSetSetup,
  TrainerStart,
  TrainerStop,
  TrainerStream,
  TrainerTestHit,
} from "../../api/trainer.go";
import { TrainerCancelSheet, TrainerReadSheet } from "../../api/sheet.go";
import { Topbar } from "../components/blocks/topbar";
import { ShortcutsHost } from "../components/blocks/shortcuts-dialog";
import { UpdateNotice } from "../components/blocks/update-notice";
import { ModalHost } from "../components/blocks/modal-host";
import { CrashHost } from "../components/blocks/crash-host";
import { ContextHost } from "../components/blocks/context-host";
import { ChartEditor } from "../components/blocks/chart-editor";
import { TooltipHost } from "../components/ui/tooltip";
import { LiveText } from "../components/ui/live-text";
import { Select } from "../components/ui/select";
import { NumberInput } from "../components/ui/number-input";
import { Toggle } from "../components/ui/toggle";
import { Notice } from "../components/ui/notice";
import { askConfirm } from "../lib/modal";
import { describeError } from "../lib/errors";
import { logFailure } from "../lib/service";
import { pressedCommand } from "../lib/keymap";
import { binName } from "../lib/selection";
import { newChart, type ChartData } from "../lib/chart-edit";
import { drawHistogram, drawOffsets, drawScroll, readColors, surfaceOf } from "../lib/lane-draw";
import {
  beatMarks,
  beatNow,
  countsText,
  historyText,
  laneRows,
  lanesForChart,
  lastHitText,
  phaseIsActive,
  regionOfBars,
  resultMap,
  tendencyText,
  visibleNotes,
  type JudgementShape,
  type LaneInfo,
  type LaneRow,
  type RecordShape,
  type TotalShape,
} from "../lib/trainer-view";

interface Setup {
  mode: string;
  chartId: string;
  source: string;
  subdivision: number;
  level: string;
  speedPercent: number;
  fromBar: number;
  toBar: number;
  songBar: number;
  loop: boolean;
  speedUp: boolean;
  speedStep: number;
  speedTarget: number;
  speedNeed: number;
  skipLanes: string[];
}

interface Live {
  phase: string;
  mode: string;
  status: string;
  problem: string;
  chartId: string;
  playBeat: number;
  msPerBeat: number;
  start: number;
  length: number;
  loop: boolean;
  pass: number;
  lastPass: number;
  speedPercent: number;
  goodMs: number;
  matchMs: number;
  stats: { total: TotalShape; lanes: TotalShape[] | null; histogram: number[] | null };
  recent: JudgementShape[] | null;
  collected: number;
  needed: number;
  offsetMs: number;
  revision: number;
}

interface View {
  live: Live | null;
  receivedAt: number;
  chart: ChartData | null;
  wanted: string;
  lanes: LaneInfo[];
  frame: number;
  revision: number;
}

interface SkipRow {
  id: string;
  label: string;
  skipped: boolean;
}

const firstSetup: Setup = {
  mode: "timing",
  chartId: "",
  source: "metronome",
  subdivision: 2,
  level: "normal",
  speedPercent: 100,
  fromBar: 0,
  toBar: 0,
  songBar: 1,
  loop: true,
  speedUp: false,
  speedStep: 5,
  speedTarget: 100,
  speedNeed: 90,
  skipLanes: [],
};

export default function TrainerPage() {
  const [trainerForm, setTrainerForm] = createSignal<Setup>(firstSetup);
  const [chartChoices, setChartChoices] = createSignal<{ value: string; label: string }[]>([]);
  const [skipRows, setSkipRows] = createSignal<SkipRow[]>([]);
  const [testLanes, setTestLanes] = createSignal<LaneInfo[]>([]);
  const [trainerActive, setTrainerActive] = createSignal(false);
  const [stageText, setStageText] = createSignal("Choose what to practise, then press Start.");
  const [accuracyText, setAccuracyText] = createSignal("-");
  const [countLine, setCountLine] = createSignal("");
  const [tendencyLine, setTendencyLine] = createSignal("");
  const [lastHitLine, setLastHitLine] = createSignal("");
  const [passLine, setPassLine] = createSignal("");
  const [laneTable, setLaneTable] = createSignal<LaneRow[]>([]);
  const [historyRows, setHistoryRows] = createSignal<{ key: string; text: string }[]>([]);
  const [offsetNow, setOffsetNow] = createSignal(0);
  const [calibrationText, setCalibrationText] = createSignal("");
  const [trainerError, setTrainerError] = createSignal("");
  const [chartWarning, setChartWarning] = createSignal("");
  const [chartSummary, setChartSummary] = createSignal("");
  const [editingChart, setEditingChart] = createSignal(false);
  const [readingSheet, setReadingSheet] = createSignal(false);
  const [sheetStatus, setSheetStatus] = createSignal("");
  const view: View = { live: null, receivedAt: 0, chart: null, wanted: "", lanes: [], frame: 0, revision: -1 };

  function fail(context: string, e: unknown) {
    logFailure(context, e);
    setTrainerError(describeError(e));
  }

  function showSkips(setup: Setup) {
    setSkipRows(
      view.lanes.map((lane) => ({ id: lane.id, label: lane.label, skipped: setup.skipLanes.includes(lane.id) })),
    );
  }

  function showSetup(setup: Setup) {
    setTrainerForm(setup);
    showSkips(setup);
  }

  async function loadChart(id: string) {
    view.wanted = id;
    if (!id) {
      view.chart = null;
      setChartWarning("");
      setChartSummary("");
      return;
    }
    try {
      const chart = (await TrainerChart(id)) as unknown as ChartData;
      if (view.wanted !== id) return;
      view.chart = chart;
      setChartWarning((chart.warnings || []).join(" "));
      setChartSummary(chart.bars.length + " bars, " + chart.notes.length + " notes, " + chart.bpm + " BPM");
    } catch (e) {
      view.chart = null;
      setChartSummary("");
      fail("the chart could not be opened", e);
    }
  }

  function update(change: Partial<Setup>) {
    const next = { ...trainerForm(), ...change };
    showSetup(next);
    TrainerSetSetup(next as never)
      .then((clean) => showSetup(clean as unknown as Setup))
      .catch((e) => fail("the practice settings were not saved", e));
    if (change.chartId !== undefined) void loadChart(change.chartId);
  }

  function showHistory(records: RecordShape[]) {
    setHistoryRows(
      records
        .slice(-8)
        .reverse()
        .map((record) => ({
          key: String(record.at),
          text: new Date(record.at).toLocaleDateString() + "  " + historyText(record),
        })),
    );
  }

  function showCharts(charts: { id: string; name: string }[]) {
    setChartChoices(
      [{ value: "", label: "Choose a chart" }].concat(charts.map((c) => ({ value: c.id, label: c.name }))),
    );
  }

  function refreshLists() {
    TrainerCharts()
      .then((charts) => showCharts(charts || []))
      .catch((e) => logFailure("could not list the charts", e));
    TrainerHistory()
      .then((records) => showHistory((records || []) as unknown as RecordShape[]))
      .catch((e) => logFailure("could not read the practice history", e));
  }

  function showLive(live: Live) {
    const active = phaseIsActive(live.phase);
    const total = live.stats.total;
    const judged = total.hits + total.missed;
    setTrainerActive(active);
    setOffsetNow(live.offsetMs);
    if (live.phase !== "idle") {
      const waiting = live.phase === "paused" ? "Paused. Nothing is counted until it plays again." : "";
      setStageText(live.problem || waiting || live.status);
    }
    setAccuracyText(judged > 0 ? Math.round(total.accuracy) + "%" : "-");
    setCountLine(judged > 0 ? countsText(total, live.mode === "chart") : "");
    setTendencyLine(tendencyText(total));
    setLastHitLine(lastHitText(live.recent || [], view.lanes));
    setLaneTable(laneRows(live.stats.lanes || [], view.lanes));
    const looping = live.mode === "chart" && live.loop && active;
    const earlier = live.pass > 0 ? " Last pass " + Math.round(live.lastPass) + "% on time." : "";
    setPassLine(looping ? "Pass " + (live.pass + 1) + ". Speed " + Math.round(live.speedPercent) + "%." + earlier : "");
    setCalibrationText(live.phase === "calibrating" ? live.collected + " of " + live.needed + " clicks heard" : "");
    if (active && live.chartId && live.chartId !== view.wanted) void loadChart(live.chartId);
  }

  function paint() {
    const stage = document.getElementById("pm-lanes") as HTMLCanvasElement | null;
    if (!stage) return;
    const surface = surfaceOf(stage);
    if (!surface) return;
    const colors = readColors();
    const live = view.live;
    const form = trainerForm();
    const active = !!live && phaseIsActive(live.phase);
    const mode = active ? live.mode : form.mode;
    const recent = live?.recent || [];
    const bars = document.getElementById("pm-histogram") as HTMLCanvasElement | null;
    const small = bars ? surfaceOf(bars) : null;
    if (small) drawHistogram(small, live?.stats.histogram || [], colors);
    if (mode !== "chart") {
      const matchMs = live?.matchMs || 120;
      drawOffsets(surface, { lanes: view.lanes, hits: recent, matchMs, goodMs: live?.goodMs || 30 }, colors);
      return;
    }
    if (!view.chart) return;
    const ran = !!live && live.mode === "chart" && live.phase !== "idle" && live.chartId === view.chart.id;
    const region = ran
      ? { start: live.start, length: live.length, loop: live.loop }
      : regionOfBars(view.chart, form.fromBar, form.toBar, form.loop);
    const beat = ran ? beatNow(live.playBeat, live.msPerBeat, live.phase, view.receivedAt, performance.now()) : 0;
    const narrow = surface.width < 620;
    const behind = narrow ? 1 : 2;
    const ahead = narrow ? 4 : 7;
    drawScroll(
      surface,
      {
        lanes: lanesForChart(view.chart, view.lanes),
        notes: visibleNotes(view.chart, region, beat - behind, beat + ahead, resultMap(ran ? recent : [])),
        marks: beatMarks(view.chart, region, beat - behind, beat + ahead),
        extras: ran ? recent.filter((item) => item.result === "extra") : [],
        beat,
        behind,
        ahead,
      },
      colors,
    );
  }

  function toggleRun() {
    if (editingChart()) return;
    setTrainerError("");
    if (trainerActive()) {
      TrainerStop().catch((e) => fail("practice did not stop", e));
      return;
    }
    TrainerStart(trainerForm() as never).catch((e) => fail("practice did not start", e));
  }

  function calibrate() {
    if (editingChart()) return;
    setTrainerError("");
    TrainerCalibrate().catch((e) => fail("calibration did not start", e));
  }

  async function importChart() {
    try {
      const files = await openFile({
        title: "Import a drum chart",
        filters: [{ name: "MIDI and MusicXML", patterns: ["*.mid", "*.midi", "*.musicxml", "*.xml", "*.mxl"] }],
      });
      if (!files || files.length === 0) return;
      setTrainerError("");
      const chart = await TrainerImportChart(files[0]);
      refreshLists();
      update({ mode: "chart", chartId: chart.id });
    } catch (e) {
      fail("the chart was not imported", e);
    }
  }

  async function readSheet() {
    if (readingSheet()) {
      TrainerCancelSheet().catch((e) => fail("reading could not be cancelled", e));
      return;
    }
    try {
      const found = await TrainerGet();
      if (!found.sheetReader) {
        setTrainerError("Install the sheet music reader on the Packages page first.");
        return;
      }
      const files = await openFile({
        title: "Read a picture of drum music",
        filters: [
          { name: "Pictures and PDF", patterns: ["*.png", "*.jpg", "*.jpeg", "*.tif", "*.tiff", "*.bmp", "*.pdf"] },
        ],
      });
      if (!files || files.length === 0) return;
      setTrainerError("");
      setReadingSheet(true);
      setSheetStatus("Reading the picture. This can take a few minutes.");
      const chart = await TrainerReadSheet(files[0]);
      refreshLists();
      update({ mode: "chart", chartId: chart.id });
      setSheetStatus("");
      setReadingSheet(false);
      edit(chart as unknown as ChartData);
    } catch (e) {
      setSheetStatus("");
      setReadingSheet(false);
      fail("the picture was not read", e);
    }
  }

  function edit(chart: ChartData) {
    setEditingChart(true);
    window.dispatchEvent(new CustomEvent("pm:chart-edit", { detail: JSON.parse(JSON.stringify(chart)) }));
  }

  function editChosen() {
    if (view.chart && view.chart.id === trainerForm().chartId) edit(view.chart);
    else setTrainerError("Choose a chart to edit first.");
  }

  async function deleteChart() {
    const chart = view.chart;
    if (!chart) {
      setTrainerError("Choose a chart to delete first.");
      return;
    }
    const bin = binName(navigator.userAgent);
    const sure = await askConfirm({
      title: "Move chart to " + bin,
      message: "Move the chart " + chart.name + " to the " + bin + "?",
      confirmLabel: "Move to " + bin,
      danger: true,
    });
    if (!sure) return;
    try {
      await TrainerDeleteChart(chart.id);
      refreshLists();
      update({ chartId: "" });
    } catch (e) {
      fail("the chart was not deleted", e);
    }
  }

  async function clearHistory() {
    const sure = await askConfirm({
      title: "Clear practice history",
      message: "Remove every saved practice result? This cannot be undone.",
      confirmLabel: "Clear history",
      danger: true,
    });
    if (sure) TrainerClearHistory().catch((e) => fail("the history was not cleared", e));
  }

  function skipLane(id: string, skipped: boolean) {
    const rest = trainerForm().skipLanes.filter((lane) => lane !== id);
    update({ skipLanes: skipped ? rest.concat([id]) : rest });
  }

  createEffect(() => {
    const state = TrainerStream();
    if (!state) return;
    const live = state as unknown as Live;
    if (!live.stats || !live.stats.total) return;
    view.live = live;
    view.receivedAt = performance.now();
    showLive(live);
    if (live.revision !== view.revision) {
      view.revision = live.revision;
      refreshLists();
    }
  });

  onMount(() => {
    TrainerGet()
      .then((found) => {
        view.lanes = found.lanes as LaneInfo[];
        setTestLanes(view.lanes);
        showCharts(found.charts || []);
        showHistory((found.history || []) as unknown as RecordShape[]);
        showSetup(found.setup as unknown as Setup);
        setOffsetNow(found.offsetMs);
        if (view.live) showLive(view.live);
        void loadChart(found.setup.chartId);
      })
      .catch((e) => fail("the trainer did not open", e));
    const loop = () => {
      paint();
      view.frame = window.requestAnimationFrame(loop);
    };
    view.frame = window.requestAnimationFrame(loop);
    const keys = (e: KeyboardEvent) => {
      const hit = pressedCommand(e, "trainer", "trainer");
      if (!hit) return;
      if (hit.id === "trainer.toggle") toggleRun();
      else if (hit.id === "trainer.calibrate") calibrate();
    };
    const closed = (e: Event) => {
      setEditingChart(false);
      const saved = (e as CustomEvent<string>).detail;
      if (!saved) return;
      refreshLists();
      view.wanted = "";
      update({ mode: "chart", chartId: saved });
    };
    window.addEventListener("keydown", keys);
    window.addEventListener("pm:chart-closed", closed);
    onCleanup(() => {
      window.cancelAnimationFrame(view.frame);
      window.removeEventListener("keydown", keys);
      window.removeEventListener("pm:chart-closed", closed);
    });
  });

  return (
    <div class="screen">
      <ModalHost />
      <CrashHost />
      <ContextHost />
      <TooltipHost />
      <ShortcutsHost scope="trainer" />
      <Topbar />
      <UpdateNotice />
      <div class="viewport">
        <main class="page trainer-page">
          <header class="rules-bar">
            <h1 class="page-title">
              <Icon name="lucide:target" />
              Trainer
            </h1>
            <LiveText class="rules-saved" text={stageText()} />
            <span class="rules-space" />
            <button
              class="krate-button krate-button-primary trainer-run"
              type="button"
              data-command="trainer.toggle"
              data-tip="Start or stop practice"
              data-hidden={editingChart() ? "true" : "false"}
              data-on={trainerActive() ? "true" : "false"}
              onClick={toggleRun}
            >
              <span class="trainer-run-start">
                <Icon name="lucide:play" />
                Start
              </span>
              <span class="trainer-run-stop">
                <Icon name="lucide:square" />
                Stop
              </span>
            </button>
          </header>

          <div class="rules-notices" data-hidden={trainerError() ? "false" : "true"}>
            <div showIf={!!trainerError()}>
              <Notice tone="bad" text={trainerError()} />
            </div>
          </div>

          <div class="trainer-body" data-editing={editingChart() ? "true" : "false"}>
            <aside class="trainer-setup" aria-label="What to practise">
              <section class="rules-section">
                <h2 class="setup-title">Practise</h2>
                <div class="trainer-modes" role="group" aria-label="Kind of practice">
                  <button
                    class="krate-button krate-button-secondary krate-button-sm"
                    type="button"
                    aria-pressed={trainerForm().mode === "timing" ? "true" : "false"}
                    onClick={() => update({ mode: "timing" })}
                  >
                    My timing
                  </button>
                  <button
                    class="krate-button krate-button-secondary krate-button-sm"
                    type="button"
                    aria-pressed={trainerForm().mode === "chart" ? "true" : "false"}
                    onClick={() => update({ mode: "chart" })}
                  >
                    A chart
                  </button>
                </div>
              </section>

              <section class="rules-section" data-hidden={trainerForm().mode === "timing" ? "false" : "true"}>
                <p class="field-hint">Play anything to the click, or along to a song that has a beat grid.</p>
                <label class="field-label">Measure against</label>
                <Select
                  label="Measure against"
                  value={String(trainerForm().subdivision)}
                  options={[
                    { value: "1", label: "Every beat" },
                    { value: "2", label: "8th notes" },
                    { value: "3", label: "Triplets" },
                    { value: "4", label: "16th notes" },
                  ]}
                  onChange={(value: string) => update({ subdivision: Number(value) })}
                />
              </section>

              <section class="rules-section" data-hidden={trainerForm().mode === "chart" ? "false" : "true"}>
                <label class="field-label">Chart</label>
                <Select
                  label="Chart"
                  value={trainerForm().chartId}
                  options={chartChoices()}
                  onChange={(value: string) => update({ chartId: value })}
                />
                <LiveText class="field-hint" text={chartSummary()} />
                <LiveText class="field-warn" text={chartWarning()} />
                <div class="trainer-chart-tools">
                  <button
                    class="krate-button krate-button-secondary krate-button-sm"
                    type="button"
                    onClick={importChart}
                  >
                    <Icon name="lucide:upload" />
                    Import
                  </button>
                  <button
                    class="krate-button krate-button-secondary krate-button-sm"
                    type="button"
                    onClick={() => edit(newChart())}
                  >
                    <Icon name="lucide:plus" />
                    New
                  </button>
                  <button class="krate-button krate-button-ghost krate-button-sm" type="button" onClick={editChosen}>
                    <Icon name="lucide:pencil" />
                    Edit
                  </button>
                  <button
                    class="krate-button krate-button-destructive krate-button-sm"
                    type="button"
                    onClick={deleteChart}
                  >
                    <Icon name="lucide:trash-2" />
                    Delete
                  </button>
                </div>
                <button
                  class="krate-button krate-button-ghost krate-button-sm trainer-sheet"
                  type="button"
                  data-tip="Experimental: turn a picture of printed drum music into a chart"
                  onClick={readSheet}
                >
                  <Icon name="lucide:image" />
                  <LiveText
                    class="trainer-sheet-label"
                    text={readingSheet() ? "Cancel reading" : "Read a picture (experimental)"}
                  />
                </button>
                <LiveText class="field-hint" text={sheetStatus()} />
                <label class="field-label">Play with</label>
                <Select
                  label="Play with"
                  value={trainerForm().source}
                  options={[
                    { value: "metronome", label: "The metronome" },
                    { value: "song", label: "The loaded song" },
                  ]}
                  onChange={(value: string) => update({ source: value })}
                />
                <div class="trainer-fields">
                  <label class="field-label" for="trainer-speed">
                    Speed
                  </label>
                  <NumberInput
                    id="trainer-speed"
                    class="krate-input"
                    label="Practice speed in percent"
                    value={trainerForm().speedPercent}
                    min={25}
                    max={200}
                    decimals={0}
                    unit="percent"
                    onCommit={(v: number) => update({ speedPercent: v })}
                  />
                  <label class="field-label" for="trainer-from">
                    From bar
                  </label>
                  <NumberInput
                    id="trainer-from"
                    class="krate-input"
                    label="First bar to play, 0 for the start"
                    value={trainerForm().fromBar}
                    min={0}
                    max={2000}
                    decimals={0}
                    onCommit={(v: number) => update({ fromBar: v })}
                  />
                  <label class="field-label" for="trainer-to">
                    To bar
                  </label>
                  <NumberInput
                    id="trainer-to"
                    class="krate-input"
                    label="Last bar to play, 0 for the end"
                    value={trainerForm().toBar}
                    min={0}
                    max={2000}
                    decimals={0}
                    onCommit={(v: number) => update({ toBar: v })}
                  />
                </div>
                <p class="field-hint">0 means the start or the end of the chart.</p>
                <div class="rules-section" data-hidden={trainerForm().source === "song" ? "false" : "true"}>
                  <div class="trainer-fields">
                    <label class="field-label" for="trainer-song-bar">
                      Song bar
                    </label>
                    <NumberInput
                      id="trainer-song-bar"
                      class="krate-input"
                      label="The song bar where chart bar 1 starts"
                      value={trainerForm().songBar}
                      min={-1000}
                      max={100000}
                      decimals={0}
                      onCommit={(v: number) => update({ songBar: v })}
                    />
                  </div>
                  <p class="field-hint">The bar of the song where bar 1 of the chart starts.</p>
                </div>
                <Toggle
                  id="trainer-loop"
                  label="Repeat these bars"
                  checked={trainerForm().loop}
                  onChange={(on: boolean) => update({ loop: on })}
                />
                <Toggle
                  id="trainer-speed-up"
                  label="Speed up as I improve"
                  checked={trainerForm().speedUp}
                  onChange={(on: boolean) => update({ speedUp: on })}
                />
                <div class="trainer-fields" data-hidden={trainerForm().speedUp ? "false" : "true"}>
                  <label class="field-label" for="trainer-need">
                    When on time
                  </label>
                  <NumberInput
                    id="trainer-need"
                    class="krate-input"
                    label="Share of notes on time needed to speed up"
                    value={trainerForm().speedNeed}
                    min={1}
                    max={100}
                    decimals={0}
                    unit="percent"
                    onCommit={(v: number) => update({ speedNeed: v })}
                  />
                  <label class="field-label" for="trainer-step">
                    Add speed
                  </label>
                  <NumberInput
                    id="trainer-step"
                    class="krate-input"
                    label="Speed added after a good pass"
                    value={trainerForm().speedStep}
                    min={1}
                    max={25}
                    decimals={0}
                    unit="percent"
                    onCommit={(v: number) => update({ speedStep: v })}
                  />
                  <label class="field-label" for="trainer-target">
                    Up to
                  </label>
                  <NumberInput
                    id="trainer-target"
                    class="krate-input"
                    label="Fastest speed to reach"
                    value={trainerForm().speedTarget}
                    min={25}
                    max={200}
                    decimals={0}
                    unit="percent"
                    onCommit={(v: number) => update({ speedTarget: v })}
                  />
                </div>
                <h2 class="setup-title">Leave these drums out</h2>
                <div class="trainer-skips">
                  {skipRows().map((row) => (
                    <label class="trainer-skip" key={row.id}>
                      <input
                        type="checkbox"
                        checked={row.skipped}
                        onChange={(e: Event) => skipLane(row.id, (e.target as HTMLInputElement).checked)}
                      />
                      {row.label}
                    </label>
                  ))}
                </div>
              </section>

              <section class="rules-section">
                <h2 class="setup-title">How strict</h2>
                <Select
                  label="How strict"
                  value={trainerForm().level}
                  options={[
                    { value: "relaxed", label: "Relaxed, on time within 45 ms" },
                    { value: "normal", label: "Normal, on time within 30 ms" },
                    { value: "strict", label: "Strict, on time within 18 ms" },
                  ]}
                  onChange={(value: string) => update({ level: value })}
                />
                <p class="field-hint">Changes apply the next time you press Start.</p>
              </section>
            </aside>

            <section class="trainer-stage" aria-label="Practice view">
              <div class="trainer-play" data-hidden={editingChart() ? "true" : "false"}>
                <canvas id="pm-lanes" class="trainer-lanes" role="img" aria-label="Notes and hits for each drum" />
                <div class="trainer-caption" aria-live="polite">
                  <LiveText class="trainer-last" text={lastHitLine()} />
                  <LiveText class="trainer-pass" text={passLine()} />
                </div>
              </div>
              <div class="trainer-editor" data-hidden={editingChart() ? "false" : "true"}>
                <ChartEditor />
              </div>
            </section>

            <aside class="trainer-results" aria-label="Results">
              <section class="rules-section">
                <h2 class="setup-title">On time</h2>
                <LiveText class="trainer-accuracy" text={accuracyText()} />
                <LiveText class="trainer-counts" text={countLine()} />
                <LiveText class="field-hint" text={tendencyLine()} />
                <canvas id="pm-histogram" class="trainer-histogram" role="img" aria-label="Spread of early and late" />
                <ul class="rule-list">
                  {laneTable().map((row) => (
                    <li key={row.id}>
                      <span class="rule-name">
                        {row.label}: {row.accuracy}
                      </span>
                      <span class="rule-state">{row.timing}</span>
                      <span class="rule-state">{row.counts}</span>
                    </li>
                  ))}
                </ul>
              </section>
              <section class="rules-section">
                <h2 class="setup-title">Calibration</h2>
                <p class="field-hint">
                  Do this once for your kit and headphones. Relax and hit one pad with each click. It removes the delay
                  of your kit and headphones, and also your own habit of playing early or late during the test.
                </p>
                <div class="trainer-fields">
                  <label class="field-label" for="trainer-offset">
                    Correction (ms)
                  </label>
                  <NumberInput
                    id="trainer-offset"
                    class="krate-input"
                    label="Milliseconds taken off every hit"
                    value={offsetNow()}
                    min={-300}
                    max={300}
                    decimals={0}
                    onCommit={(v: number) =>
                      TrainerSetOffset(v)
                        .then(setOffsetNow)
                        .catch((e) => fail("the correction was not saved", e))
                    }
                  />
                </div>
                <button
                  class="krate-button krate-button-secondary krate-button-sm"
                  type="button"
                  data-command="trainer.calibrate"
                  onClick={calibrate}
                >
                  <Icon name="lucide:crosshair" />
                  Calibrate
                </button>
                <LiveText class="field-hint" text={calibrationText()} />
              </section>
              <section class="rules-section">
                <h2 class="setup-title">Test without your kit</h2>
                <div class="trainer-pads">
                  {testLanes().map((lane) => (
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      key={lane.id}
                      onClick={() => TrainerTestHit(lane.pad).catch((e) => fail("could not send a test hit", e))}
                    >
                      {lane.label}
                    </button>
                  ))}
                </div>
                <p class="field-hint">Clicks on screen are timed like pad hits, but a mouse is slower than a stick.</p>
              </section>
              <section class="rules-section">
                <div class="rules-log-head">
                  <h2 class="setup-title">Earlier practice</h2>
                  <button
                    class="krate-button krate-button-destructive krate-button-sm"
                    type="button"
                    onClick={clearHistory}
                  >
                    Clear
                  </button>
                </div>
                <ul class="trainer-history">
                  {historyRows().map((row) => (
                    <li key={row.key}>{row.text}</li>
                  ))}
                </ul>
              </section>
            </aside>
          </div>
        </main>
      </div>
    </div>
  );
}
