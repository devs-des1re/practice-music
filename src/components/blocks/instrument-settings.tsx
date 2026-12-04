import { createSignal, createEffect } from "@krate/runtime";
import { InstrumentStream, Instruments, SetSeparationOptions } from "../../../api/instruments.go";
import { Panel, PanelHead, PanelBody } from "../ui/panel";
import { Field } from "../ui/field";
import { Select } from "../ui/select";
import { LiveText } from "../ui/live-text";
import { noParts, type PartState, type SeparationChoices } from "../../lib/instrument-model";
import { handleError, logFailure } from "../../lib/service";
import { openSettings } from "../../lib/go";
import { toastLine } from "../../lib/toast";

const SPLIT_ENGINES = [
  { value: "auto", label: "Best available" },
  { value: "cloud", label: "Modal cloud" },
  { value: "fast", label: "Fast engine" },
  { value: "builtin", label: "Built-in engine" },
];

const SPLIT_DEVICES = [
  { value: "auto", label: "Graphics card when possible" },
  { value: "cpu", label: "Processor only" },
];

function readyText(state: PartState): string {
  const ready = [
    state.tools.cloud ? "the Modal cloud" : "",
    state.tools.fast ? "the fast engine" : "",
    state.tools.builtin ? "the built-in engine" : "",
  ].filter(Boolean);
  const best = " Best available picks the first of these.";
  return ready.length > 0
    ? "Ready now: " + ready.join(", ") + "." + (ready.length > 1 ? best : "")
    : "No separation engine is ready yet.";
}

export function InstrumentSettings(props: { shown: boolean }) {
  const [splitOptions, setSplitOptions] = createSignal<SeparationChoices>(noParts().options);
  const [splitReady, setSplitReady] = createSignal("");
  const setSplitProblem = (text: string) => toastLine("error", "Instruments", "instrument-error", text);

  function showState(next: PartState) {
    setSplitOptions(next.options);
    setSplitReady(readyText(next));
  }

  createEffect(() => {
    const next = InstrumentStream() as PartState | undefined;
    if (next && next.song) showState(next);
  });

  createEffect(() => {
    if (!props.shown) return;
    Instruments()
      .then((state) => showState(state as unknown as PartState))
      .catch((e) => logFailure("instrument state failed", e));
  });

  async function pickOption(patch: Partial<SeparationChoices>) {
    const next = { ...splitOptions(), ...patch };
    setSplitOptions(next);
    setSplitProblem("");
    try {
      await SetSeparationOptions(next);
    } catch (e) {
      logFailure("the choice was not saved", e);
      handleError(e, setSplitProblem);
    }
  }

  return (
    <Panel>
      <PanelHead title="Instrument separation" />
      <PanelBody>
        <Field label="Engine" htmlFor="separate-engine">
          <Select
            id="separate-engine"
            value={splitOptions().engine}
            options={SPLIT_ENGINES}
            onChange={(v) => pickOption({ engine: v })}
          />
        </Field>
        <Field
          label="Runs on"
          htmlFor="separate-device"
          hint="Use the processor if the graphics card gives trouble. The cloud always uses its graphics card."
        >
          <Select
            id="separate-device"
            value={splitOptions().device}
            options={SPLIT_DEVICES}
            onChange={(v) => pickOption({ device: v })}
          />
        </Field>
        <LiveText class="field-hint" text={splitReady()} />
        <div class="actions">
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            onClick={() => openSettings("packages")}
          >
            <Icon name="package" />
            Engines and models in Packages
          </button>
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            onClick={() => openSettings("cloud")}
          >
            <Icon name="cloud" />
            Cloud separation
          </button>
        </div>
        <p class="field-hint">What to split out of each song is chosen under Instruments in the mixer.</p>
      </PanelBody>
    </Panel>
  );
}
