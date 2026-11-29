import { createSignal, onMount, onCleanup } from "@krate/runtime";
import { AssistantAsk, AssistantCancel, AssistantChoose, AssistantGet } from "../../../api/assistant.go";
import { HandsFreeCheck } from "../../../api/rules.go";
import { Select } from "../ui/select";
import { LiveText } from "../ui/live-text";
import { describeError } from "../../lib/errors";
import { logFailure } from "../../lib/service";
import {
  askText,
  parseReply,
  readDraft,
  repairText,
  rulesForPrompt,
  systemPrompt,
  type AiTurn,
} from "../../lib/rule-ai";
import { programBlocks } from "../../lib/rule-build";
import { compileWorkspace } from "../../lib/rule-compile";
import { describeProgram, type RuleSummary } from "../../lib/rule-describe";
import { checkMerged, newPart, type Proposal, type Snapshot } from "../../lib/rule-merge";
import { showToast, toastLine } from "../../lib/toast";
import { openSettings } from "../../lib/go";

const TRIES = 3;
const TURNS = 10;

interface SavedModel {
  id: string;
  name: string;
  kind: string;
  address: string;
  model: string;
  hasKey: boolean;
}

interface ModelDocument {
  models: SavedModel[] | null;
  chosen: string;
  keyStorage: string;
}

interface Talk {
  turns: AiTurn[];
  models: SavedModel[];
  proposal: Proposal | null;
  run: number;
}

export function RuleWriter() {
  const [modelOptions, setModelOptions] = createSignal<{ value: string; label: string }[]>([]);
  const [chosenModel, setChosenModel] = createSignal("");
  const [wishText, setWishText] = createSignal("");
  const [shareRules, setShareRules] = createSignal(true);
  const [aiBusy, setAiBusy] = createSignal(false);
  const setAiProblem = (text: string) => toastLine("error", "Write with AI", "writer-error", text);
  const setAiDone = (text: string) => toastLine("success", "Write with AI", "writer-state", text);
  const setAiStatus = (text: string) =>
    showToast({ key: "writer-state", title: "Write with AI", text, sticky: true, signature: text, fresh: true });
  const [aiQuestion, setAiQuestion] = createSignal("");
  const [aiNote, setAiNote] = createSignal("");
  const [summaries, setSummaries] = createSignal<RuleSummary[]>([]);
  const [armedWarning, setArmedWarning] = createSignal("");
  const [targetText, setTargetText] = createSignal("");
  const talk: Talk = { turns: [], models: [], proposal: null, run: 0 };

  function report(context: string, e: unknown) {
    logFailure(context, e);
    setAiProblem(describeError(e));
  }

  function showTarget(id: string) {
    const found = talk.models.find((m) => m.id === id);
    setTargetText(found ? found.address.replace(/^https?:\/\//, "").split("/")[0] : "");
  }

  function showModels(found: ModelDocument) {
    talk.models = found.models || [];
    setModelOptions(talk.models.map((m) => ({ value: m.id, label: m.name })));
    setChosenModel(found.chosen);
    showTarget(found.chosen);
  }

  function chooseModel(id: string) {
    setChosenModel(id);
    showTarget(id);
    forgetProposal();
    AssistantChoose(id).catch((e) => report("the model was not chosen", e));
  }

  function forgetProposal() {
    talk.turns = [];
    talk.proposal = null;
    setSummaries([]);
    setAiNote("");
    setAiQuestion("");
    setArmedWarning("");
  }

  function snapshot(): Snapshot | null {
    const detail: { found: Snapshot | null } = { found: null };
    window.dispatchEvent(new CustomEvent("pm:rules-snapshot", { detail }));
    return detail.found;
  }

  async function proposalFrom(reply: string, now: Snapshot): Promise<Proposal | null> {
    const parsed = parseReply(reply);
    if (parsed.question) {
      setAiQuestion(parsed.question);
      return null;
    }
    const context = { catalog: now.catalog, shortcuts: now.shortcuts };
    const existing = compileWorkspace(now.state).program;
    const draft = readDraft(parsed, context, existing);
    const built = programBlocks(draft.program, now.catalog, now.newId);
    const merged = checkMerged(now.state, draft, built, compileWorkspace);
    if (merged.problems.length) throw new Error(merged.problems.join(" "));
    await HandsFreeCheck(JSON.stringify(merged.program));
    return { built, draft, explanation: parsed.explanation, summary: describeProgram(newPart(merged, built), context) };
  }

  async function write() {
    const wish = wishText().trim();
    if (aiBusy() || !wish) return;
    if (!chosenModel()) {
      setAiProblem("Add a model in Settings first.");
      return;
    }
    const now = snapshot();
    if (!now) {
      setAiProblem("The block editor is still loading.");
      return;
    }
    const following = talk.turns.length > 0 && talk.turns.length < TURNS;
    if (!following) talk.turns = [];
    const shared = shareRules() ? rulesForPrompt(compileWorkspace(now.state).program) : "";
    const text = following
      ? "Follow up. If you sent rules before, send the whole corrected JSON again.\n" + wish
      : askText(wish, shared);
    const before = talk.turns.slice();
    talk.turns.push({ role: "user", text });
    const run = ++talk.run;
    const system = systemPrompt({ catalog: now.catalog, shortcuts: now.shortcuts });
    setAiBusy(true);
    setAiProblem("");
    setAiQuestion("");
    setAiStatus("Waiting for the model. This can take a minute or more.");
    try {
      for (let attempt = 1; attempt <= TRIES; attempt++) {
        const reply = await AssistantAsk(chosenModel(), system, talk.turns as never);
        if (run !== talk.run) return;
        talk.turns.push({ role: "assistant", text: reply });
        try {
          const proposal = await proposalFrom(reply, now);
          setWishText("");
          setAiDone("");
          if (proposal) showProposal(proposal, now);
          break;
        } catch (e) {
          if (attempt === TRIES) {
            talk.turns = before;
            setAiDone("");
            setAiProblem(
              "The model's answers could not be turned into blocks. The last problem: " +
                describeError(e) +
                " Try wording it differently, or use a stronger model.",
            );
            break;
          }
          setAiStatus("Asking the model to fix its answer (" + attempt + " of " + (TRIES - 1) + ")...");
          talk.turns.push({ role: "user", text: repairText(describeError(e)) });
        }
      }
    } catch (e) {
      if (run !== talk.run) return;
      talk.turns = before;
      setAiDone("");
      setAiProblem(describeError(e));
    }
    setAiBusy(false);
  }

  function showProposal(proposal: Proposal, now: Snapshot) {
    talk.proposal = proposal;
    setSummaries(proposal.summary);
    setAiNote(proposal.explanation);
    setArmedWarning(now.armed ? "Hands-free is armed, so these rules start working as soon as you add them." : "");
  }

  function stopWaiting() {
    talk.run += 1;
    talk.turns = [];
    setAiBusy(false);
    toastLine("info", "Write with AI", "writer-state", "Cancelled.");
    AssistantCancel().catch((e) => report("could not cancel", e));
  }

  function accept() {
    const proposal = talk.proposal;
    if (!proposal) return;
    const detail = { proposal, done: false };
    window.dispatchEvent(new CustomEvent("pm:rules-apply", { detail }));
    if (!detail.done) {
      setAiProblem("The blocks could not be added.");
      return;
    }
    forgetProposal();
    setAiDone("Added. Check the blocks, and press Ctrl+Z on the blocks to undo.");
  }

  onMount(() => {
    const open = () => {
      AssistantGet()
        .then((found) => showModels(found as unknown as ModelDocument))
        .catch((e) => report("the AI models were not loaded", e));
    };
    window.addEventListener("pm:writer-open", open);
    onCleanup(() => {
      window.removeEventListener("pm:writer-open", open);
      if (aiBusy()) stopWaiting();
    });
  });

  return (
    <div class="rule-writer">
      <section class="rules-section">
        <h2 class="setup-title">Write with AI</h2>
        <div class="writer-row" data-hidden={modelOptions().length ? "false" : "true"}>
          <Select label="AI model" value={chosenModel()} options={modelOptions()} onChange={chooseModel} />
        </div>
        <p class="field-hint" data-hidden={modelOptions().length ? "true" : "false"}>
          Add a model first. Models and their keys are kept in Settings.
        </p>
        <button
          class="krate-button krate-button-secondary krate-button-sm"
          type="button"
          onClick={() => openSettings("ai")}
        >
          <Icon name="lucide:settings" />
          Manage AI models
        </button>
      </section>

      <section class="rules-section">
        <label class="field-label" for="ai-wish">
          What should it do?
        </label>
        <textarea
          id="ai-wish"
          class="krate-input writer-wish"
          rows={5}
          maxlength={4000}
          placeholder="For example: when I hit the crash twice and then stop playing, restart the loop on the next bar"
          value={wishText()}
          onChange={(e: Event) => setWishText((e.target as HTMLTextAreaElement).value)}
          onKeyDown={(e: KeyboardEvent) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              void write();
            }
          }}
        />
        <label class="trainer-skip">
          <input
            type="checkbox"
            checked={shareRules()}
            onChange={(e: Event) => setShareRules((e.target as HTMLInputElement).checked)}
          />
          Let it see and change my current rules
        </label>
        <div class="writer-row writer-actions" data-busy={aiBusy() ? "true" : "false"}>
          <button class="krate-button krate-button-primary krate-button-sm writer-write" type="button" onClick={write}>
            <Icon name="lucide:sparkles" />
            Write the blocks
          </button>
          <button
            class="krate-button krate-button-secondary krate-button-sm writer-cancel"
            type="button"
            onClick={stopWaiting}
          >
            <Icon name="lucide:x" />
            Cancel
          </button>
        </div>
        <LiveText
          class="field-hint"
          text={
            targetText()
              ? "Sends your request, the names of your drums, actions and playlists, the open song's title" +
                (shareRules() ? " and your rules" : "") +
                " to " +
                targetText() +
                "."
              : "Nothing is sent until you add a model."
          }
        />
        <LiveText class="writer-question" text={aiQuestion()} />
      </section>

      <section class="rules-section" data-hidden={summaries().length ? "false" : "true"}>
        <h2 class="setup-title">What it wrote</h2>
        <LiveText class="field-hint" text={aiNote() ? "The model says: " + aiNote() : ""} />
        <p class="field-hint">What the blocks will really do:</p>
        <ul class="rule-list">
          {summaries().map((item) => (
            <li key={item.name}>
              <span class="rule-name">{item.name}</span>
              <span class="writer-lines">{item.lines.join("\n")}</span>
            </li>
          ))}
        </ul>
        <LiveText class="field-warn" text={armedWarning()} />
        <div class="writer-row">
          <button class="krate-button krate-button-primary krate-button-sm writer-add" type="button" onClick={accept}>
            <Icon name="lucide:check" />
            Add to my rules
          </button>
          <button class="krate-button krate-button-ghost krate-button-sm" type="button" onClick={forgetProposal}>
            <Icon name="lucide:x" />
            Discard
          </button>
        </div>
        <p class="field-hint">To change it first, say what to change in the box above and press Write the blocks.</p>
      </section>
    </div>
  );
}
