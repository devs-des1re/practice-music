import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { openFile, saveFile } from "@krate/app/dialog";
import {
  HandsFreeClearLog,
  HandsFreeExport,
  HandsFreeGet,
  HandsFreeImport,
  HandsFreeRecord,
  HandsFreeSave,
  HandsFreeSimulate,
  HandsFreeStream,
  HandsFreeTestHit,
} from "../../api/rules.go";
import { Topbar } from "../components/blocks/topbar";
import { ShortcutsHost } from "../components/blocks/shortcuts-dialog";
import { ModalHost } from "../components/blocks/modal-host";
import { CrashHost } from "../components/blocks/crash-host";
import { ToastHost } from "../components/blocks/toast-host";
import { ContextHost } from "../components/blocks/context-host";
import { TooltipHost } from "../components/ui/tooltip";
import { LiveText } from "../components/ui/live-text";
import { RuleWriter } from "../components/blocks/rule-writer";
import { Select } from "../components/ui/select";
import { KEYMAP } from "../lib/keymap";
import { describeError } from "../lib/errors";
import { logFailure } from "../lib/service";
import { blockDefinitions, categories, safeShortcut, type CatalogShape, type Category } from "../lib/rule-blocks";
import { placements, type Proposal, type Snapshot } from "../lib/rule-merge";
import { createWorkspace, loadBlockly, registerBlocks } from "../lib/blockly-setup";
import { compileWorkspace, type Compiled, type WorkspaceState } from "../lib/rule-compile";
import { exampleRule, recordedRule } from "../lib/rule-build";
import { highlightedBlocks, simulationLines, traceText, type TraceShape } from "../lib/rule-keys";
import { say, toastLine, toastState } from "../lib/toast";
import { Toggle } from "../components/ui/toggle";

const SAVE_DELAY_MS = 600;

interface RuleRow {
  id: string;
  name: string;
  text: string;
  running: boolean;
}

interface Editor {
  api: BlocklyApi | null;
  workspace: ReturnType<BlocklyApi["inject"]> | null;
  catalog: CatalogShape | null;
  compiled: Compiled | null;
  saved: string;
  timer: number;
  lit: string[];
  warned: string[];
  take: unknown[];
  traces: TraceShape[];
  closed: boolean;
  armed: boolean;
}

const emptyCatalog: CatalogShape = {
  actions: [],
  reads: [],
  events: [],
  channels: [],
  parts: [],
  pads: [],
  playlists: [],
  songPath: "",
  songTitle: "",
};

export default function HandsFreePage() {
  const [categoryList, setCategoryList] = createSignal<Category[]>([]);
  const [chosenCategory, setChosenCategory] = createSignal("rules");
  const [ruleRows, setRuleRows] = createSignal<RuleRow[]>([]);
  const [logText, setLogText] = createSignal("");
  const [saveText, setSaveText] = createSignal("Loading the editor");
  const setProblemText = (text: string) => toastState("rules-problems", "warning", "Fix these", text);
  const setPageError = (text: string) => toastLine("error", "Hands-free", "rules-error", text);
  const [recordingNow, setRecordingNow] = createSignal(false);
  const [recordText, setRecordText] = createSignal("");
  const [armedHere, setArmedHere] = createSignal(false);
  const [tryText, setTryText] = createSignal("");
  const [testPad, setTestPad] = createSignal("kick");
  const [testPads, setTestPads] = createSignal<{ value: string; label: string }[]>([]);
  const [writerOpen, setWriterOpen] = createSignal(false);
  const editor: Editor = {
    api: null,
    workspace: null,
    catalog: null,
    compiled: null,
    saved: "",
    timer: 0,
    lit: [],
    warned: [],
    take: [],
    traces: [],
    closed: false,
    armed: false,
  };

  const commands = KEYMAP.map((command) => ({ id: command.id, label: command.group + ": " + command.label }));

  function fail(context: string, e: unknown) {
    logFailure(context, e);
    setPageError(describeError(e));
  }

  function newId(): string {
    return editor.api!.utils.idGenerator.genUid();
  }

  function toolboxFor(id: string): unknown {
    const category = categoryList().find((c) => c.id === id) ?? categoryList()[0];
    return { kind: "flyoutToolbox", contents: category?.blocks ?? [] };
  }

  function chooseCategory(id: string) {
    setChosenCategory(id);
    editor.workspace?.updateToolbox(toolboxFor(id) as never);
    editor.workspace?.getFlyout()?.scrollToStart();
  }

  function currentState(): WorkspaceState {
    return editor.api!.serialization.workspaces.save(editor.workspace!) as WorkspaceState;
  }

  function markProblems(compiled: Compiled) {
    const workspace = editor.workspace;
    if (!workspace) return;
    for (const id of editor.warned) workspace.getBlockById(id)?.setWarningText(null);
    editor.warned = [];
    for (const problem of compiled.problems) {
      const block = workspace.getBlockById(problem.id);
      if (!block) continue;
      block.setWarningText(problem.text);
      editor.warned.push(problem.id);
    }
    setProblemText(compiled.problems.map((p) => p.text).join(" "));
  }

  async function saveNow() {
    if (!editor.workspace || editor.closed) return;
    const state = currentState();
    const serial = JSON.stringify(state);
    const compiled = compileWorkspace(state);
    markProblems(compiled);
    editor.compiled = compiled;
    showRules();
    if (serial === editor.saved) {
      setSaveText(savedMessage(compiled));
      return;
    }
    try {
      await HandsFreeSave(JSON.stringify(compiled.program), serial);
      editor.saved = serial;
      setPageError("");
      setSaveText(savedMessage(compiled));
    } catch (e) {
      setSaveText("Not saved");
      fail("the rules were not saved", e);
    }
  }

  function savedMessage(compiled: Compiled): string {
    return compiled.problems.length > 0
      ? "Saved. Rules with a warning are left out until you fix them."
      : "All rules saved";
  }

  function scheduleSave() {
    window.clearTimeout(editor.timer);
    setSaveText("Saving");
    editor.timer = window.setTimeout(() => void saveNow(), SAVE_DELAY_MS);
  }

  function showWorkspace(text: string) {
    const workspace = editor.workspace!;
    workspace.clear();
    if (!text) return;
    try {
      editor.api!.serialization.workspaces.load(JSON.parse(text), workspace);
    } catch (e) {
      fail("the saved blocks could not be shown", e);
    }
  }

  async function openEditor() {
    const document_ = await HandsFreeGet();
    const catalog = document_.catalog as unknown as CatalogShape;
    editor.catalog = catalog;
    if (document_.notice) setPageError(document_.notice);
    const pads = (catalog.pads ?? []).map((pad) => ({ value: pad.id, label: pad.label }));
    setTestPads(pads);
    const api = await loadBlockly();
    if (editor.closed) return;
    editor.api = api;
    registerBlocks(api, blockDefinitions(catalog, commands), () => editor.catalog ?? emptyCatalog);
    const list = categories(catalog);
    setCategoryList(list);
    const host = document.getElementById("pm-blocks");
    if (!host) return;
    host.replaceChildren();
    editor.workspace = createWorkspace(api, host, list[0].blocks);
    showWorkspace(document_.workspace);
    editor.saved = JSON.stringify(currentState());
    editor.compiled = compileWorkspace(currentState());
    markProblems(editor.compiled);
    showRules();
    editor.workspace.addChangeListener((event: { isUiEvent?: boolean }) => {
      if (!event.isUiEvent) scheduleSave();
    });
    setSaveText("All rules saved");
    api.svgResize(editor.workspace);
  }

  function nextFreeY(): number {
    const boxes = editor.workspace!.getTopBlocks(false).map((b) => b.getBoundingRectangle().bottom);
    return boxes.length ? Math.max(...boxes) + 30 : 20;
  }

  function append(block: unknown) {
    const added = editor.api!.serialization.blocks.append(block as never, editor.workspace!);
    editor.workspace!.centerOnBlock(added.id);
  }

  function addExample() {
    if (!editor.workspace) return;
    const block = exampleRule(newId);
    block.y = nextFreeY();
    append(block);
  }

  function askHandsFree(wanted: string) {
    window.dispatchEvent(new CustomEvent("pm:handsfree", { detail: wanted }));
  }

  async function toggleRecording() {
    if (!editor.workspace) return;
    try {
      if (!recordingNow()) {
        await HandsFreeRecord(true);
        setRecordingNow(true);
        setRecordText("Play the pattern on your kit, then press Stop recording.");
        return;
      }
      const take = await HandsFreeRecord(false);
      setRecordingNow(false);
      if (!take.pattern) {
        setRecordText("");
        say("warning", "Hands-free", "No hits were heard, so nothing was added.", "rules-record");
        return;
      }
      editor.take = take.hits;
      const count = editor.workspace.getBlocksByType("rule", false).length + 1;
      append(recordedRule(JSON.parse(take.pattern), count, nextFreeY(), newId));
      setRecordText("");
      const added = "Added a rule from " + take.hits.length + " hits. ";
      say("success", "Hands-free", added + "Loosen or tighten each step, then choose what it does.", "rules-record");
    } catch (e) {
      fail("recording a pattern failed", e);
    }
  }

  async function tryRules() {
    if (!editor.compiled) return;
    try {
      const raw = await HandsFreeSimulate(JSON.stringify(editor.compiled.program), editor.take as never, false);
      const lines = simulationLines(JSON.parse(raw));
      setTryText(lines.join("\n") || "No rule did anything with that playing.");
    } catch (e) {
      setTryText(describeError(e));
    }
  }

  function toggleWriter() {
    setWriterOpen(!writerOpen());
    if (writerOpen()) window.dispatchEvent(new CustomEvent("pm:writer-open"));
  }

  function snapshotFor(): Snapshot | null {
    if (!editor.workspace || !editor.catalog) return null;
    return {
      catalog: editor.catalog,
      shortcuts: commands.filter((c) => safeShortcut(c.id)),
      state: currentState(),
      newId,
      armed: editor.armed,
    };
  }

  function applyProposal(proposal: Proposal): boolean {
    const workspace = editor.workspace;
    const api = editor.api;
    if (!workspace || !api) return false;
    const existing = currentState().blocks?.blocks ?? [];
    const placed = placements(existing, proposal.draft, proposal.built);
    let added = "";
    api.Events.setGroup(true);
    try {
      for (const place of placed) {
        const old = place.replaces ? workspace.getBlockById(place.replaces) : null;
        const spot = old?.getRelativeToSurfaceXY();
        old?.dispose(false);
        place.block.x = spot ? spot.x : 20;
        place.block.y = spot ? spot.y : nextFreeY();
        const block = api.serialization.blocks.append(place.block as never, workspace, { recordUndo: true });
        added = added || block.id;
      }
    } catch (e) {
      fail("the written blocks could not be added", e);
      return false;
    } finally {
      api.Events.setGroup(false);
    }
    if (added) workspace.centerOnBlock(added);
    return true;
  }

  function hitPad() {
    HandsFreeTestHit(testPad(), 100).catch((e) => fail("could not send a test hit", e));
  }

  async function exportRules() {
    try {
      await saveNow();
      const target = await saveFile({
        title: "Export hands-free rules",
        name: "practicemusic-rules.json",
        filters: [{ name: "PracticeMusic rules", patterns: ["*.json"] }],
      });
      if (target) {
        await HandsFreeExport(target);
        setSaveText("Rules exported");
      }
    } catch (e) {
      fail("the rules were not exported", e);
    }
  }

  async function importRules() {
    try {
      const files = await openFile({
        title: "Import hands-free rules",
        filters: [{ name: "PracticeMusic rules", patterns: ["*.json"] }],
      });
      if (!files || files.length === 0 || !editor.workspace) return;
      window.clearTimeout(editor.timer);
      await HandsFreeImport(files[0]);
      const next = await HandsFreeGet();
      showWorkspace(next.workspace);
      editor.saved = JSON.stringify(currentState());
      editor.compiled = compileWorkspace(currentState());
      markProblems(editor.compiled);
      showRules();
      setSaveText("Rules imported, replacing the ones that were here");
    } catch (e) {
      fail("the rules were not imported", e);
    }
  }

  function light(wanted: string[]) {
    const workspace = editor.workspace;
    if (!workspace) return;
    for (const id of editor.lit) {
      if (!wanted.includes(id)) workspace.highlightBlock(id, false);
    }
    for (const id of wanted) workspace.highlightBlock(id, true);
    editor.lit = wanted;
  }

  function showRules() {
    const now = Date.now();
    const names = editor.compiled?.program.rules ?? [];
    setRuleRows(
      names.map((rule) => {
        const trace = editor.traces.find((t) => t.id === rule.id);
        return { id: rule.id, name: rule.name, text: traceText(trace, now), running: !!trace?.running };
      }),
    );
    light(highlightedBlocks(editor.traces, editor.compiled?.order ?? []));
  }

  createEffect(() => {
    const state = HandsFreeStream();
    if (!state) return;
    editor.traces = (state.rules || []) as TraceShape[];
    editor.armed = !!state.armed;
    setArmedHere(!!state.armed);
    showRules();
    setLogText(
      (state.log || [])
        .slice(-40)
        .map((line) => new Date(line.at).toLocaleTimeString() + "  " + line.text)
        .reverse()
        .join("\n"),
    );
    if (state.recording) setRecordText("Heard " + (state.recorded || []).length + " hits. Press Stop recording.");
  });

  onMount(() => {
    openEditor().catch((e) => {
      setSaveText("The editor did not start");
      fail("the rule editor did not start", e);
    });
    const snapshotAsked = (e: Event) => {
      (e as CustomEvent<{ found: Snapshot | null }>).detail.found = snapshotFor();
    };
    const applyAsked = (e: Event) => {
      const detail = (e as CustomEvent<{ proposal: Proposal; done: boolean }>).detail;
      detail.done = applyProposal(detail.proposal);
    };
    window.addEventListener("pm:rules-snapshot", snapshotAsked);
    window.addEventListener("pm:rules-apply", applyAsked);
    const resize = () => {
      if (editor.api && editor.workspace) editor.api.svgResize(editor.workspace);
    };
    const watcher = new ResizeObserver(resize);
    const area = document.getElementById("pm-blocks");
    if (area) watcher.observe(area);
    onCleanup(() => {
      window.removeEventListener("pm:rules-snapshot", snapshotAsked);
      window.removeEventListener("pm:rules-apply", applyAsked);
      watcher.disconnect();
      if (editor.workspace) {
        window.clearTimeout(editor.timer);
        void saveNow();
        editor.workspace.dispose();
      }
      editor.closed = true;
      editor.workspace = null;
      if (recordingNow()) void HandsFreeRecord(false).catch(() => undefined);
    });
  });

  return (
    <div class="screen">
      <ModalHost />
      <CrashHost />
      <ToastHost />
      <ContextHost />
      <TooltipHost />
      <ShortcutsHost scope="handsfree" />
      <Topbar />
      <div class="viewport">
        <main class="page rules-page">
          <header class="page-head">
            <div class="page-lead">
              <h1 class="page-title">
                <Icon name="lucide:hand" />
                Hands-free
              </h1>
              <LiveText class="page-note" text={saveText()} />
            </div>
            <div class="actions">
              <div class="arm-switch" data-tip="Rules react to your playing while armed" data-command="app.arm">
                <Toggle id="rules-armed" label="Armed" checked={armedHere()} onChange={() => askHandsFree("arm")} />
              </div>
              <button
                class="krate-button krate-button-secondary krate-button-sm"
                type="button"
                data-tip="Stop every rule that is running"
                data-command="app.panic"
                onClick={() => askHandsFree("panic")}
              >
                <Icon name="lucide:octagon-x" />
                Stop all
              </button>
              <button
                class="krate-button krate-button-secondary krate-button-sm writer-toggle"
                type="button"
                aria-pressed={writerOpen() ? "true" : "false"}
                data-tip="Describe a rule and let your own AI model write the blocks"
                onClick={toggleWriter}
              >
                <Icon name="lucide:bot" />
                Write with AI
              </button>
              <button class="krate-button krate-button-secondary krate-button-sm" type="button" onClick={addExample}>
                <Icon name="lucide:sparkles" />
                Add example
              </button>
              <button
                class="krate-button krate-button-secondary krate-button-sm"
                type="button"
                data-on={recordingNow() ? "true" : "false"}
                onClick={toggleRecording}
              >
                <Icon name="lucide:circle-dot" />
                <LiveText class="button-text" text={recordingNow() ? "Stop recording" : "Record a pattern"} />
              </button>
              <button class="krate-button krate-button-secondary krate-button-sm" type="button" onClick={tryRules}>
                <Icon name="lucide:flask-conical" />
                Try on that playing
              </button>
              <button class="krate-button krate-button-ghost krate-button-sm" type="button" onClick={importRules}>
                <Icon name="lucide:upload" />
                Import
              </button>
              <button class="krate-button krate-button-ghost krate-button-sm" type="button" onClick={exportRules}>
                <Icon name="lucide:download" />
                Export
              </button>
            </div>
          </header>

          <div class="rules-recording" data-hidden={recordText() ? "false" : "true"} role="status">
            <LiveText class="field-hint" text={recordText()} />
          </div>

          <nav class="segmented block-categories" aria-label="Kinds of block">
            {categoryList().map((category) => (
              <button
                class="segment block-category"
                type="button"
                key={category.id}
                data-active={chosenCategory() === category.id ? "true" : "false"}
                onClick={() => chooseCategory(category.id)}
              >
                {category.label}
              </button>
            ))}
          </nav>

          <div class="rules-body" data-writer={writerOpen() ? "true" : "false"}>
            <div id="pm-blocks" class="blocks-area" aria-label="Rule blocks" />
            <aside class="rules-side" aria-label="Write with AI" data-hidden={writerOpen() ? "false" : "true"}>
              <RuleWriter />
            </aside>
            <aside
              class="rules-side"
              aria-label="What the rules are doing"
              data-hidden={writerOpen() ? "true" : "false"}
            >
              <section class="rules-section">
                <h2 class="setup-title">Rules</h2>
                <p class="field-hint" showIf={ruleRows().length === 0}>
                  Drag a rule block in, or press Add example.
                </p>
                <ul class="rule-list">
                  {ruleRows().map((row) => (
                    <li key={row.id} data-running={row.running ? "true" : "false"}>
                      <span class="rule-name">{row.name}</span>
                      <span class="rule-state">{row.text}</span>
                    </li>
                  ))}
                </ul>
              </section>
              <section class="rules-section">
                <h2 class="setup-title">Test without your kit</h2>
                <div class="test-pad">
                  <Select label="Pad to hit" value={testPad()} options={testPads()} onChange={setTestPad} />
                  <button class="krate-button krate-button-secondary krate-button-sm" type="button" onClick={hitPad}>
                    <Icon name="lucide:drum" />
                    Hit it
                  </button>
                </div>
              </section>
              <section class="rules-section" data-hidden={tryText() ? "false" : "true"}>
                <h2 class="setup-title">Tried on your playing</h2>
                <LiveText class="rules-log" text={tryText()} />
              </section>
              <section class="rules-section">
                <div class="rules-log-head">
                  <h2 class="setup-title">What happened</h2>
                  <button
                    class="krate-button krate-button-ghost krate-button-sm"
                    type="button"
                    onClick={() => HandsFreeClearLog().catch((e) => fail("could not clear", e))}
                  >
                    <Icon name="lucide:list-x" />
                    Clear
                  </button>
                </div>
                <LiveText class="rules-log" text={logText()} />
              </section>
            </aside>
          </div>
        </main>
      </div>
    </div>
  );
}
