import { createSignal, createEffect } from "@krate/runtime";
import { AudioStream } from "../../../api/audio.go";
import { GetMixer, SetMixerMaster, SetMixerStrip } from "../../../api/session.go";
import { Panel, PanelHead, PanelBody } from "../ui/panel";
import { Field } from "../ui/field";
import { Select } from "../ui/select";
import { Toggle } from "../ui/toggle";
import { LiveText } from "../ui/live-text";
import { channelPairs, sourceOptions, type Option } from "../../lib/mixer";
import { handleError, logFailure } from "../../lib/service";
import { toastLine } from "../../lib/toast";
import type { AudioState, MixerBoard, MixerStrip } from "../../lib/types";

interface InputRow {
  index: number;
  key: string;
  label: string;
  source: string;
  stereo: boolean;
  options: Option[];
}

interface OutputView {
  main: string;
  monitor: string;
  mainOptions: Option[];
  monitorOptions: Option[];
  mainHint: string;
  monitorHint: string;
  warning: string;
}

const noOutputs: OutputView = {
  main: "0",
  monitor: "0",
  mainOptions: [],
  monitorOptions: [],
  mainHint: "Waiting for the audio engine.",
  monitorHint: "No monitor device chosen, so it plays on the main output.",
  warning: "",
};

function inputRows(board: MixerBoard, channels: number): InputRow[] {
  return board.strips
    .filter((strip) => strip.kind === "input")
    .map((strip) => ({
      index: strip.index,
      key: [strip.index, strip.source, strip.stereo, channels, strip.name].join(":"),
      label: strip.name,
      source: String(strip.source),
      stereo: strip.stereo,
      options: sourceOptions(channels, strip.stereo),
    }));
}

function outputView(board: MixerBoard, audio: AudioState | null): OutputView {
  const monitor = audio?.monitor;
  const apart = !!monitor && monitor.mode === "device";
  let warning = "";
  if (monitor?.error) warning = "Monitor output: " + monitor.error;
  else if (monitor?.rateMismatch)
    warning =
      "The monitor device runs at a different sample rate. Set both devices to the same rate for the best quality.";
  return {
    main: String(board.master.mainChannel),
    monitor: String(board.master.monitorChannel),
    mainOptions: channelPairs(audio?.channels || 0),
    monitorOptions: channelPairs((apart ? monitor.channels : audio?.channels) || 0),
    mainHint: audio?.running ? "On " + (audio.device || "the output device") : noOutputs.mainHint,
    monitorHint: apart ? "On " + (monitor.device || "the monitor device") : noOutputs.monitorHint,
    warning,
  };
}

export function InputRouting(props: { shown: boolean }) {
  const [routeBoard, setRouteBoard] = createSignal<MixerBoard | null>(null);
  const [routeAudio, setRouteAudio] = createSignal<AudioState | null>(null);
  const [routeInputs, setRouteInputs] = createSignal<InputRow[]>([]);
  const [routeOutputs, setRouteOutputs] = createSignal<OutputView>(noOutputs);
  const setRouteProblem = (text: string) => toastLine("error", "Audio routing", "routing-error", text);

  createEffect(() => {
    const next = AudioStream();
    if (next) setRouteAudio(next);
  });

  createEffect(() => {
    if (!props.shown) return;
    GetMixer()
      .then((board) => setRouteBoard(board))
      .catch((e) => logFailure("could not read the mixer", e));
  });

  createEffect(() => {
    const board = routeBoard();
    const audio = routeAudio();
    if (!board) return;
    setRouteInputs(inputRows(board, audio?.capture?.channels || 0));
    setRouteOutputs(outputView(board, audio));
  });

  async function saveStrip(index: number, patch: Partial<MixerStrip>) {
    const board = routeBoard();
    const strip = board?.strips[index];
    if (!board || !strip) return;
    setRouteProblem("");
    try {
      const saved = await SetMixerStrip(index, { ...strip, ...patch });
      setRouteBoard({ ...board, strips: board.strips.map((other) => (other.index === index ? saved : other)) });
    } catch (e) {
      logFailure("the input was not changed", e);
      handleError(e, setRouteProblem);
    }
  }

  async function saveMaster(channel: "mainChannel" | "monitorChannel", value: number) {
    const board = routeBoard();
    if (!board) return;
    setRouteProblem("");
    try {
      const master = await SetMixerMaster({ ...board.master, [channel]: value });
      setRouteBoard({ ...board, master });
    } catch (e) {
      logFailure("the output was not changed", e);
      handleError(e, setRouteProblem);
    }
  }

  return (
    <Panel>
      <PanelHead title="Mixer inputs and outputs" />
      <PanelBody>
        <div class="route-list">
          {routeInputs().map((row) => (
            <div class="route-row" key={row.key}>
              <span class="route-name">{row.label}</span>
              <Select
                id={"route-source-" + row.index}
                label={"Source for " + row.label}
                value={row.source}
                options={row.options}
                onChange={(v) => saveStrip(row.index, { source: Number(v) })}
              />
              <Toggle
                id={"route-stereo-" + row.index}
                label="Stereo pair"
                checked={row.stereo}
                onChange={(v) => saveStrip(row.index, { stereo: v })}
              />
            </div>
          ))}
        </div>
        <div class="field-row">
          <Field label="Main mix output" htmlFor="route-main" hint={routeOutputs().mainHint}>
            <Select
              id="route-main"
              value={routeOutputs().main}
              options={routeOutputs().mainOptions}
              onChange={(v) => saveMaster("mainChannel", Number(v))}
            />
          </Field>
          <Field label="Monitor mix output" htmlFor="route-monitor" hint={routeOutputs().monitorHint}>
            <Select
              id="route-monitor"
              value={routeOutputs().monitor}
              options={routeOutputs().monitorOptions}
              onChange={(v) => saveMaster("monitorChannel", Number(v))}
            />
          </Field>
        </div>
        <LiveText class="field-warn" text={routeOutputs().warning} />
      </PanelBody>
    </Panel>
  );
}
