import { createSignal, createEffect } from "@krate/runtime";
import {
  AssistantCancel,
  AssistantGet,
  AssistantRemove,
  AssistantSave,
  AssistantTest,
} from "../../../api/assistant.go";
import { Panel, PanelHead, PanelBody } from "../ui/panel";
import { Field } from "../ui/field";
import { Select } from "../ui/select";
import { Toggle } from "../ui/toggle";
import { LiveText } from "../ui/live-text";
import { askConfirm } from "../../lib/modal";
import { describeError } from "../../lib/errors";
import { logFailure } from "../../lib/service";
import { closeToast, say, showToast, toastLine } from "../../lib/toast";

interface StoredModel {
  id: string;
  name: string;
  kind: string;
  address: string;
  model: string;
  hasKey: boolean;
}

interface StoredModels {
  models: StoredModel[] | null;
  chosen: string;
  keyStorage: string;
}

interface ModelRow extends StoredModel {
  key: string;
  detail: string;
}

const blankModel: StoredModel = { id: "", name: "", kind: "openai", address: "", model: "", hasKey: false };

const SERVER_KINDS = [
  { value: "openai", label: "OpenAI compatible" },
  { value: "anthropic", label: "Anthropic compatible" },
];

function modelRows(models: StoredModel[]): ModelRow[] {
  return models.map((entry) => ({
    ...entry,
    key: JSON.stringify(entry),
    detail: [entry.model, entry.address.replace(/^https?:\/\//, ""), entry.hasKey ? "key saved" : "no key"].join(", "),
  }));
}

export function AiSettings(props: { shown: boolean }) {
  const [modelList, setModelList] = createSignal<ModelRow[]>([]);
  const [modelsRead, setModelsRead] = createSignal(false);
  const [keyPlace, setKeyPlace] = createSignal("");
  const [formShown, setFormShown] = createSignal(false);
  const [modelDraft, setModelDraft] = createSignal<StoredModel>(blankModel);
  const [keyTyped, setKeyTyped] = createSignal("");
  const [keyDropped, setKeyDropped] = createSignal(false);
  const [testing, setTesting] = createSignal(false);
  const setModelProblem = (text: string) => toastLine("error", "AI models", "ai-error", text);

  function reportModel(context: string, e: unknown) {
    logFailure(context, e);
    setModelProblem(describeError(e));
  }

  function showStored(found: StoredModels) {
    setModelList(modelRows(found.models || []));
    setKeyPlace(found.keyStorage ? found.keyStorage + ". It is not put in backups or logs." : "");
    setModelsRead(true);
  }

  createEffect(() => {
    if (!props.shown) return;
    AssistantGet()
      .then((found) => showStored(found as unknown as StoredModels))
      .catch((e) => reportModel("the AI models were not loaded", e));
  });

  function openForm(entry: StoredModel) {
    setModelDraft({ ...entry });
    setKeyTyped("");
    setKeyDropped(false);
    setFormShown(true);
    window.setTimeout(() => document.getElementById("ai-address")?.focus(), 50);
  }

  function changeDraft(change: Partial<StoredModel>) {
    setModelDraft({ ...modelDraft(), ...change });
  }

  async function storeDraft(): Promise<string> {
    const draft = modelDraft();
    const before = modelList().map((entry) => entry.id);
    try {
      const found = (await AssistantSave({
        id: draft.id,
        name: draft.name,
        kind: draft.kind,
        address: draft.address,
        model: draft.model,
        key: keyTyped(),
        removeKey: keyDropped(),
      })) as unknown as StoredModels;
      setKeyTyped("");
      setModelProblem("");
      showStored(found);
      setFormShown(false);
      const added = (found.models || []).find((entry) => !before.includes(entry.id));
      return draft.id || added?.id || found.chosen;
    } catch (e) {
      reportModel("the model was not saved", e);
      return "";
    }
  }

  async function saveDraft() {
    if (await storeDraft()) say("success", "AI models", "Model saved.", "ai-state");
  }

  async function saveAndTest() {
    const id = await storeDraft();
    if (id) await runTest(id);
  }

  async function runTest(id: string) {
    if (testing()) return;
    setTesting(true);
    setModelProblem("");
    showToast({
      key: "ai-state",
      title: "AI models",
      text: "Testing the model.",
      actions: [{ id: "cancel", label: "Cancel", run: () => stopTest() }],
      signature: "testing",
      fresh: true,
    });
    try {
      say("success", "AI models", await AssistantTest(id), "ai-state");
    } catch (e) {
      closeToast("ai-state");
      reportModel("the model test failed", e);
    }
    setTesting(false);
  }

  function stopTest() {
    AssistantCancel().catch((e) => reportModel("could not cancel", e));
  }

  async function dropModel(entry: StoredModel) {
    const sure = await askConfirm({
      title: "Remove model",
      message: "Remove " + entry.name + " and its saved key from this computer?",
      confirmLabel: "Remove",
      danger: true,
    });
    if (!sure) return;
    try {
      showStored((await AssistantRemove(entry.id)) as unknown as StoredModels);
      if (modelDraft().id === entry.id) setFormShown(false);
    } catch (e) {
      reportModel("the model was not removed", e);
    }
  }

  return (
    <div class="settings-stack">
      <Panel>
        <PanelHead title="AI models">
          <button
            class="krate-button krate-button-primary krate-button-sm"
            type="button"
            onClick={() => openForm(blankModel)}
          >
            <Icon name="lucide:plus" />
            Add model
          </button>
        </PanelHead>
        <PanelBody>
          <p class="field-hint">
            Your own models write hands-free rules for you. A model can be a service on the internet or one running on
            your network.
          </p>
          <p class="empty" showIf={modelsRead() && modelList().length === 0}>
            No model yet.
          </p>
          <ul class="model-list">
            {modelList().map((entry) => (
              <li class="model-row" key={entry.key}>
                <div class="model-about">
                  <span class="model-name">{entry.name}</span>
                  <span class="model-detail">{entry.detail}</span>
                </div>
                <button
                  class="krate-button krate-button-secondary krate-button-sm"
                  type="button"
                  onClick={() => openForm(entry)}
                >
                  <Icon name="lucide:pencil" />
                  Edit
                </button>
                <button
                  class="krate-button krate-button-secondary krate-button-sm"
                  type="button"
                  onClick={() => void runTest(entry.id)}
                >
                  <Icon name="lucide:plug-zap" />
                  Test
                </button>
                <button
                  class="krate-button krate-button-destructive krate-button-sm"
                  type="button"
                  onClick={() => void dropModel(entry)}
                >
                  <Icon name="lucide:trash-2" />
                  Remove
                </button>
              </li>
            ))}
          </ul>
        </PanelBody>
      </Panel>

      <div data-hidden={formShown() ? "false" : "true"}>
        <Panel>
          <PanelHead title="Model details" />
          <PanelBody>
            <form
              class="model-form"
              onSubmit={(e: Event) => {
                e.preventDefault();
                void saveDraft();
              }}
            >
              <Field label="Type of server" htmlFor="ai-kind">
                <Select
                  id="ai-kind"
                  value={modelDraft().kind}
                  options={SERVER_KINDS}
                  onChange={(kind: string) => changeDraft({ kind })}
                />
              </Field>
              <Field
                label="Server address"
                htmlFor="ai-address"
                hint="Leave empty for the official OpenAI or Anthropic server."
              >
                <input
                  id="ai-address"
                  class="krate-input"
                  type="url"
                  autocomplete="off"
                  spellcheck="false"
                  value={modelDraft().address}
                  onChange={(e: Event) => changeDraft({ address: (e.target as HTMLInputElement).value })}
                />
              </Field>
              <Field label="Model ID" htmlFor="ai-model" hint="Exactly as the server names it.">
                <input
                  id="ai-model"
                  class="krate-input"
                  type="text"
                  autocomplete="off"
                  spellcheck="false"
                  value={modelDraft().model}
                  onChange={(e: Event) => changeDraft({ model: (e.target as HTMLInputElement).value })}
                />
              </Field>
              <Field label="Name (optional)" htmlFor="ai-name">
                <input
                  id="ai-name"
                  class="krate-input"
                  type="text"
                  autocomplete="off"
                  maxlength={60}
                  value={modelDraft().name}
                  onChange={(e: Event) => changeDraft({ name: (e.target as HTMLInputElement).value })}
                />
              </Field>
              <Field label="API key" htmlFor="ai-key">
                <input
                  id="ai-key"
                  class="krate-input"
                  type="password"
                  autocomplete="off"
                  spellcheck="false"
                  placeholder={modelDraft().hasKey ? "Saved. Leave empty to keep it" : "Leave empty if none is needed"}
                  value={keyTyped()}
                  onChange={(e: Event) => setKeyTyped((e.target as HTMLInputElement).value)}
                />
              </Field>
              <div data-hidden={modelDraft().hasKey ? "false" : "true"}>
                <Toggle
                  id="ai-forget-key"
                  label="Remove the saved key"
                  checked={keyDropped()}
                  onChange={(checked) => setKeyDropped(checked)}
                />
              </div>
              <LiveText class="field-hint" text={keyPlace()} />
              <div class="actions">
                <button class="krate-button krate-button-primary krate-button-sm" type="submit">
                  <Icon name="lucide:check" />
                  Save
                </button>
                <button class="krate-button krate-button-secondary krate-button-sm" type="button" onClick={saveAndTest}>
                  <Icon name="lucide:plug-zap" />
                  Save and test
                </button>
                <button
                  class="krate-button krate-button-ghost krate-button-sm"
                  type="button"
                  onClick={() => setFormShown(false)}
                >
                  <Icon name="lucide:x" />
                  Cancel
                </button>
              </div>
            </form>
          </PanelBody>
        </Panel>
      </div>
    </div>
  );
}
