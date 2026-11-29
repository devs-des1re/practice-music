import { createSignal, onMount, onCleanup } from "@krate/runtime";
import { TrainerSaveChart, TrainerGet } from "../../../api/trainer.go";
import { Select } from "../ui/select";
import { NumberInput } from "../ui/number-input";
import { LiveText } from "../ui/live-text";
import { askConfirm } from "../../lib/modal";
import { describeError } from "../../lib/errors";
import { logFailure } from "../../lib/service";
import {
  addBar,
  cellAt,
  cellState,
  cellsInBar,
  copyBar,
  gridChoices,
  gridLayout,
  moveCursor,
  noteInCell,
  offGrid,
  removeBar,
  setSignature,
  signatureChoices,
  toggleCell,
  type ChartData,
  type GridLayout,
} from "../../lib/chart-edit";
import { drawGrid, readColors, surfaceOf } from "../../lib/lane-draw";
import type { LaneInfo } from "../../lib/trainer-view";
import { toastLine } from "../../lib/toast";

interface Draft {
  chart: ChartData | null;
  saved: string;
  bar: number;
  perBeat: number;
  lanes: LaneInfo[];
  cursor: { row: number; cell: number };
  focused: boolean;
  layout: GridLayout | null;
}

export function ChartEditor() {
  const [draftName, setDraftName] = createSignal("");
  const [draftBpm, setDraftBpm] = createSignal(90);
  const [draftSignature, setDraftSignature] = createSignal("4/4");
  const [draftGrid, setDraftGrid] = createSignal("4");
  const [barLabel, setBarLabel] = createSignal("");
  const [offText, setOffText] = createSignal("");
  const setEditorError = (text: string) => toastLine("error", "Chart editor", "chart-error", text);
  const draft: Draft = {
    chart: null,
    saved: "",
    bar: 0,
    perBeat: 4,
    lanes: [],
    cursor: { row: 0, cell: 0 },
    focused: false,
    layout: null,
  };

  const gridCanvas = () => document.getElementById("pm-grid") as HTMLCanvasElement | null;

  function paint() {
    const canvas = gridCanvas();
    const chart = draft.chart;
    if (!canvas || !chart) return;
    const surface = surfaceOf(canvas);
    const bar = chart.bars[draft.bar];
    if (!surface || !bar) return;
    const cells = cellsInBar(bar, draft.perBeat);
    draft.layout = gridLayout(surface.width, surface.height, draft.lanes.length, cells);
    drawGrid(
      surface,
      {
        lanes: draft.lanes,
        layout: draft.layout,
        perBeat: draft.perBeat,
        state: (row, cell) => {
          const found = noteInCell(chart, draft.bar, draft.lanes[row].id, cell, draft.perBeat);
          return cellState(chart.notes[found]);
        },
        off: offGrid(chart, draft.bar, draft.perBeat).map((note) => ({
          lane: note.lane,
          at: (note.beat - bar.start) * draft.perBeat,
        })),
        cursor: draft.focused ? draft.cursor : null,
      },
      readColors(),
    );
  }

  function refresh() {
    const chart = draft.chart;
    if (!chart) return;
    draft.bar = Math.min(chart.bars.length - 1, Math.max(0, draft.bar));
    const bar = chart.bars[draft.bar];
    draft.cursor.cell = Math.min(draft.cursor.cell, cellsInBar(bar, draft.perBeat) - 1);
    setBarLabel("Bar " + (draft.bar + 1) + " of " + chart.bars.length);
    setDraftSignature(bar.signature);
    const loose = offGrid(chart, draft.bar, draft.perBeat).length;
    setOffText(
      loose ? loose + " notes here fall between these grid lines and show as rings. Try a finer or triplet grid." : "",
    );
    paint();
  }

  function change(next: ChartData) {
    draft.chart = next;
    refresh();
  }

  function press(row: number, cell: number) {
    if (!draft.chart) return;
    change(toggleCell(draft.chart, draft.bar, draft.lanes[row].id, cell, draft.perBeat));
  }

  function showBar(step: number) {
    draft.bar += step;
    refresh();
  }

  function chooseGrid(value: string) {
    setDraftGrid(value);
    draft.perBeat = Number(value);
    draft.cursor.cell = 0;
    refresh();
  }

  function barAction(kind: string) {
    const chart = draft.chart;
    if (!chart) return;
    if (kind === "add") {
      draft.bar += 1;
      change(addBar(chart, draft.bar - 1));
    } else if (kind === "copy") {
      draft.bar += 1;
      change(copyBar(chart, draft.bar - 1));
    } else if (kind === "remove") change(removeBar(chart, draft.bar));
    else {
      const bar = chart.bars[draft.bar];
      change({
        ...chart,
        notes: chart.notes.filter((n) => n.beat < bar.start - 0.001 || n.beat >= bar.start + bar.beats - 0.001),
      });
    }
  }

  function current(): ChartData | null {
    if (!draft.chart) return null;
    return { ...draft.chart, name: draftName().trim() || "Untitled chart", bpm: draftBpm() };
  }

  function close(savedId: string) {
    draft.chart = null;
    window.dispatchEvent(new CustomEvent("pm:chart-closed", { detail: savedId }));
  }

  async function cancel() {
    const edited = current();
    if (edited && JSON.stringify(edited) !== draft.saved) {
      const leave = await askConfirm({
        title: "Discard changes",
        message: "Close the editor without saving your changes to this chart?",
        confirmLabel: "Discard changes",
        danger: true,
      });
      if (!leave) return;
    }
    close("");
  }

  async function save() {
    const edited = current();
    if (!edited) return;
    try {
      const stored = await TrainerSaveChart(edited as never);
      setEditorError("");
      close(stored.id);
    } catch (e) {
      logFailure("the chart was not saved", e);
      setEditorError(describeError(e));
    }
  }

  function open(chart: ChartData) {
    draft.chart = chart;
    draft.bar = 0;
    draft.cursor = { row: 0, cell: 0 };
    setDraftName(chart.name);
    setDraftBpm(chart.bpm);
    setEditorError("");
    draft.saved = JSON.stringify(current());
    TrainerGet()
      .then((found) => {
        draft.lanes = found.lanes as LaneInfo[];
        refresh();
        gridCanvas()?.focus();
      })
      .catch((e) => logFailure("the editor did not open", e));
  }

  onMount(() => {
    const opened = (e: Event) => open((e as CustomEvent<ChartData>).detail);
    window.addEventListener("pm:chart-edit", opened);
    const canvas = gridCanvas();
    const watcher = new ResizeObserver(() => paint());
    if (canvas) watcher.observe(canvas);
    const point = (e: PointerEvent) => {
      if (!draft.layout || e.button !== 0) return;
      const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
      const hit = cellAt(draft.layout, e.clientX - box.left, e.clientY - box.top);
      if (!hit) return;
      draft.cursor = hit;
      press(hit.row, hit.cell);
    };
    const keys = (e: KeyboardEvent) => {
      if (!draft.chart || !draft.layout) return;
      const next = moveCursor(draft.cursor, e.key, draft.layout.rows, draft.layout.cells);
      if (next) draft.cursor = next;
      else if (e.key === " " || e.key === "Enter") press(draft.cursor.row, draft.cursor.cell);
      else if (e.key === "PageDown") showBar(1);
      else if (e.key === "PageUp") showBar(-1);
      else return;
      e.preventDefault();
      e.stopPropagation();
      paint();
    };
    const focus = () => {
      draft.focused = canvas?.matches(":focus-visible") ?? false;
      paint();
    };
    const blur = () => {
      draft.focused = false;
      paint();
    };
    canvas?.addEventListener("pointerdown", point);
    canvas?.addEventListener("keydown", keys);
    canvas?.addEventListener("focus", focus);
    canvas?.addEventListener("blur", blur);
    onCleanup(() => {
      watcher.disconnect();
      window.removeEventListener("pm:chart-edit", opened);
      canvas?.removeEventListener("pointerdown", point);
      canvas?.removeEventListener("keydown", keys);
      canvas?.removeEventListener("focus", focus);
      canvas?.removeEventListener("blur", blur);
    });
  });

  return (
    <div class="chart-editor">
      <div class="chart-editor-bar">
        <label class="chart-field chart-name">
          <span class="field-label">Name</span>
          <input
            class="krate-input"
            type="text"
            maxlength={120}
            value={draftName()}
            onChange={(e: Event) => setDraftName((e.target as HTMLInputElement).value)}
          />
        </label>
        <label class="chart-field">
          <span class="field-label">BPM</span>
          <NumberInput
            id="chart-bpm"
            class="krate-input chart-number"
            label="Chart tempo in BPM"
            value={draftBpm()}
            min={20}
            max={400}
            decimals={2}
            onCommit={setDraftBpm}
          />
        </label>
        <label class="chart-field">
          <span class="field-label">Time signature</span>
          <Select
            label="Time signature from this bar on"
            value={draftSignature()}
            options={signatureChoices().map((s) => ({ value: s, label: s }))}
            onChange={(value: string) => draft.chart && change(setSignature(draft.chart, draft.bar, value))}
          />
        </label>
        <label class="chart-field">
          <span class="field-label">Grid</span>
          <Select label="Grid spacing" value={draftGrid()} options={gridChoices()} onChange={chooseGrid} />
        </label>
        <span class="chart-space" />
        <button class="krate-button krate-button-ghost krate-button-sm" type="button" onClick={cancel}>
          <Icon name="lucide:x" />
          Cancel
        </button>
        <button class="krate-button krate-button-primary krate-button-sm" type="button" onClick={save}>
          <Icon name="lucide:save" />
          Save chart
        </button>
      </div>
      <div class="chart-editor-bar">
        <button
          class="krate-button krate-button-secondary krate-button-icon krate-button-sm"
          type="button"
          aria-label="Previous bar"
          data-tip="Previous bar (Page Up)"
          onClick={() => showBar(-1)}
        >
          <Icon name="lucide:chevron-left" />
        </button>
        <LiveText class="chart-bar-label" text={barLabel()} />
        <button
          class="krate-button krate-button-secondary krate-button-icon krate-button-sm"
          type="button"
          aria-label="Next bar"
          data-tip="Next bar (Page Down)"
          onClick={() => showBar(1)}
        >
          <Icon name="lucide:chevron-right" />
        </button>
        <button class="krate-button krate-button-ghost krate-button-sm" type="button" onClick={() => barAction("add")}>
          <Icon name="lucide:plus" />
          Add bar
        </button>
        <button class="krate-button krate-button-ghost krate-button-sm" type="button" onClick={() => barAction("copy")}>
          <Icon name="lucide:copy" />
          Copy bar
        </button>
        <button
          class="krate-button krate-button-ghost krate-button-sm"
          type="button"
          onClick={() => barAction("clear")}
        >
          <Icon name="lucide:circle-x" />
          Clear bar
        </button>
        <button
          class="krate-button krate-button-destructive krate-button-sm"
          type="button"
          onClick={() => barAction("remove")}
        >
          <Icon name="lucide:trash-2" />
          Remove bar
        </button>
      </div>
      <canvas
        id="pm-grid"
        class="chart-grid"
        tabindex={0}
        role="application"
        aria-label="Drum grid. Arrow keys move, Space adds or removes a note, Page Up and Page Down change bar."
      />
      <p class="field-hint">
        Click a square to add or remove a note. A second click on the hi-hat makes it open. With the keyboard, use the
        arrows and Space.
      </p>
      <LiveText class="field-warn" text={offText()} />
    </div>
  );
}
