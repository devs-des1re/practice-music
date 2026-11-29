import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { TrainerCalibrate, TrainerGet, TrainerSetOffset, TrainerStop, TrainerStream } from "../../../api/trainer.go";
import { Panel, PanelHead, PanelBody } from "../ui/panel";
import { Field } from "../ui/field";
import { NumberInput } from "../ui/number-input";
import { LiveText } from "../ui/live-text";
import { pressedCommand } from "../../lib/keymap";
import { describeError } from "../../lib/errors";
import { logFailure } from "../../lib/service";
import { toastLine } from "../../lib/toast";

export function TrainerSettings(props: { shown: boolean }) {
  const [correction, setCorrection] = createSignal(0);
  const [measuring, setMeasuring] = createSignal(false);
  const [measureText, setMeasureText] = createSignal("");
  const setMeasureProblem = (text: string) => toastLine("error", "Trainer", "trainer-error", text);

  function reportMeasure(context: string, e: unknown) {
    logFailure(context, e);
    setMeasureProblem(describeError(e));
  }

  createEffect(() => {
    const live = TrainerStream();
    if (!live || !live.phase) return;
    const calibrating = live.phase === "calibrating";
    setMeasuring(calibrating);
    setCorrection(live.offsetMs);
    if (calibrating) setMeasureText(live.collected + " of " + live.needed + " clicks heard");
    else setMeasureText(live.problem || (live.mode === "calibrating" ? live.status : ""));
  });

  createEffect(() => {
    if (!props.shown) return;
    TrainerGet()
      .then((found) => setCorrection(found.offsetMs))
      .catch((e) => reportMeasure("the trainer settings could not be read", e));
  });

  function startMeasure() {
    setMeasureProblem("");
    TrainerCalibrate().catch((e) => reportMeasure("calibration did not start", e));
  }

  function stopMeasure() {
    TrainerStop().catch((e) => reportMeasure("calibration did not stop", e));
  }

  function saveCorrection(value: number) {
    TrainerSetOffset(value)
      .then(setCorrection)
      .catch((e) => reportMeasure("the correction was not saved", e));
  }

  onMount(() => {
    const keys = (e: KeyboardEvent) => {
      if (!props.shown) return;
      if (pressedCommand(e, "calibration", "trainer")) startMeasure();
    };
    window.addEventListener("keydown", keys);
    onCleanup(() => window.removeEventListener("keydown", keys));
  });

  return (
    <Panel>
      <PanelHead title="Timing calibration" />
      <PanelBody>
        <p class="field-hint">
          Do this once for your kit and headphones. Relax and hit one pad with each click. It removes the delay of your
          kit and headphones, and also your own habit of playing early or late during the test.
        </p>
        <Field label="Correction (ms)" htmlFor="trainer-offset" hint="Taken off every hit. -300 to 300.">
          <NumberInput
            id="trainer-offset"
            class="krate-input"
            label="Milliseconds taken off every hit"
            value={correction()}
            min={-300}
            max={300}
            decimals={0}
            onCommit={saveCorrection}
          />
        </Field>
        <div class="actions">
          <button
            class="krate-button krate-button-primary krate-button-sm"
            type="button"
            disabled={measuring()}
            data-command="trainer.calibrate"
            onClick={startMeasure}
          >
            <Icon name="lucide:crosshair" />
            Calibrate
          </button>
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            disabled={!measuring()}
            onClick={stopMeasure}
          >
            <Icon name="lucide:x" />
            Stop
          </button>
        </div>
        <LiveText class="field-hint" text={measureText()} />
      </PanelBody>
    </Panel>
  );
}
