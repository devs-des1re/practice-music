import { createSignal, createEffect } from "@krate/runtime";
import { CloudGet, CloudSave, CloudStream, CloudTest } from "../../../api/cloud.go";
import { Panel, PanelHead, PanelBody } from "../ui/panel";
import { Field } from "../ui/field";
import { Select } from "../ui/select";
import { Toggle } from "../ui/toggle";
import { Readout } from "../ui/readout";
import { LiveText } from "../ui/live-text";
import { askConfirm } from "../../lib/modal";
import { describeError } from "../../lib/errors";
import { logFailure } from "../../lib/service";
import { closeToast, say, showToast, toastLine } from "../../lib/toast";
import {
  cloudDraft,
  cloudInput,
  cloudSpendText,
  limitText,
  type CloudDraft,
  type CloudView,
} from "../../lib/cloud-model";

export function CloudSettings(props: { shown: boolean }) {
  const [view, setView] = createSignal<CloudView | null>(null);
  const [draft, setDraft] = createSignal<CloudDraft>(cloudDraft(null));
  const [tokenId, setTokenId] = createSignal("");
  const [tokenSecret, setTokenSecret] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const setProblem = (text: string) => toastLine("error", "Cloud separation", "cloud-error", text);

  function report(context: string, e: unknown) {
    logFailure(context, e);
    setProblem(describeError(e));
  }

  function showView(next: CloudView, reset: boolean) {
    setView(next);
    if (reset) setDraft(cloudDraft(next));
  }

  createEffect(() => {
    const next = CloudStream() as unknown as CloudView | undefined;
    if (next && next.gpus) setView(next);
  });

  createEffect(() => {
    if (!props.shown) return;
    CloudGet()
      .then((found) => showView(found as unknown as CloudView, true))
      .catch((e) => report("the cloud settings were not loaded", e));
  });

  function change(patch: Partial<CloudDraft>) {
    setDraft({ ...draft(), ...patch });
  }

  async function store(removeToken: boolean): Promise<boolean> {
    try {
      const saved = await CloudSave(cloudInput(draft(), tokenId(), tokenSecret(), removeToken));
      setTokenId("");
      setTokenSecret("");
      setProblem("");
      showView(saved as unknown as CloudView, true);
      return true;
    } catch (e) {
      report("the cloud settings were not saved", e);
      return false;
    }
  }

  async function save() {
    if (await store(false)) say("success", "Cloud separation", "Saved.", "cloud-state");
  }

  async function test() {
    if (busy()) return;
    if ((tokenId() || tokenSecret()) && !(await store(false))) return;
    setBusy(true);
    setProblem("");
    showToast({
      key: "cloud-state",
      title: "Cloud separation",
      text: "Asking Modal.",
      signature: "testing",
      fresh: true,
    });
    try {
      say("success", "Cloud separation", await CloudTest(), "cloud-state");
    } catch (e) {
      closeToast("cloud-state");
      report("the Modal test failed", e);
    }
    setBusy(false);
  }

  async function forget() {
    const sure = await askConfirm({
      title: "Remove token",
      message: "Remove the saved Modal token from this computer? Cloud separation turns off.",
      confirmLabel: "Remove",
      danger: true,
    });
    if (!sure) return;
    change({ enabled: false });
    if (await store(true)) say("success", "Cloud separation", "Token removed.", "cloud-state");
  }

  const gpuOptions = () =>
    (view()?.gpus || ["T4", "L4"]).map((gpu) => ({
      value: gpu,
      label: gpu === "T4" ? "T4, cheapest" : gpu === "L4" ? "L4, about a quarter faster" : gpu,
    }));

  return (
    <div class="settings-stack">
      <Panel>
        <PanelHead title="Cloud separation" />
        <PanelBody>
          <p class="field-hint">
            Splits songs on a rented graphics card at Modal instead of this computer. You pay Modal for the seconds it
            runs, usually a few cents a song. Parts start playing while the rest is still being split.
          </p>
          <form
            class="model-form"
            onSubmit={(e: Event) => {
              e.preventDefault();
              void save();
            }}
          >
            <Toggle
              id="cloud-on"
              label="Use the cloud"
              hint="Best available picks the cloud first while this is on."
              checked={draft().enabled}
              onChange={(enabled) => change({ enabled })}
            />
            <Field label="Token ID" htmlFor="cloud-token-id" hint="From modal.com, under Settings, API tokens.">
              <input
                id="cloud-token-id"
                class="krate-input"
                type="text"
                autocomplete="off"
                spellcheck="false"
                placeholder={view()?.hasToken ? "Saved (" + view()?.tokenHint + "). Leave empty to keep it" : "ak-..."}
                value={tokenId()}
                onChange={(e: Event) => setTokenId((e.target as HTMLInputElement).value)}
              />
            </Field>
            <Field label="Token secret" htmlFor="cloud-token-secret">
              <input
                id="cloud-token-secret"
                class="krate-input"
                type="password"
                autocomplete="off"
                spellcheck="false"
                placeholder={view()?.hasToken ? "Saved. Leave empty to keep it" : "as-..."}
                value={tokenSecret()}
                onChange={(e: Event) => setTokenSecret((e.target as HTMLInputElement).value)}
              />
            </Field>
            <Field label="Graphics card" htmlFor="cloud-gpu">
              <Select id="cloud-gpu" value={draft().gpu} options={gpuOptions()} onChange={(gpu) => change({ gpu })} />
            </Field>
            <Field label="Monthly limit in dollars" htmlFor="cloud-limit" hint={limitText(draft().limit)}>
              <input
                id="cloud-limit"
                class="krate-input"
                type="number"
                min="0"
                max="1000"
                step="1"
                value={draft().limit}
                onChange={(e: Event) => change({ limit: (e.target as HTMLInputElement).value })}
              />
            </Field>
            <LiveText
              class="field-hint"
              text={view()?.keyStorage ? view()?.keyStorage + ". It is not put in backups or logs." : ""}
            />
            <div class="actions">
              <button class="krate-button krate-button-primary krate-button-sm" type="submit">
                <Icon name="check" />
                Save
              </button>
              <button
                class="krate-button krate-button-secondary krate-button-sm"
                type="button"
                disabled={busy()}
                onClick={() => void test()}
              >
                <Icon name="plug-zap" />
                Test connection
              </button>
              <button
                class="krate-button krate-button-destructive krate-button-sm"
                type="button"
                showIf={!!view()?.hasToken}
                onClick={() => void forget()}
              >
                <Icon name="trash-2" />
                Remove token
              </button>
            </div>
          </form>
        </PanelBody>
      </Panel>

      <Panel>
        <PanelHead title="Spending" />
        <PanelBody>
          <div class="readout-grid">
            <Readout label="This month" value={cloudSpendText(view()).spent} />
            <Readout label="Songs" value={cloudSpendText(view()).songs} />
            <Readout label="Per minute" value={cloudSpendText(view()).perMinute} />
            <Readout label="Limit" value={cloudSpendText(view()).limit} />
          </div>
          <LiveText class="field-hint" text={cloudSpendText(view()).note} />
        </PanelBody>
      </Panel>
    </div>
  );
}
