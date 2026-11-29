import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { PlayerStream } from "../../../api/player.go";
import {
  CancelInstrumentDownload,
  CancelSeparation,
  ClearSeparationQueue,
  DownloadInstrumentModel,
  EstimateSeparation,
  InstrumentModel,
  InstrumentStream,
  Instruments,
  PauseSeparationQueue,
  RemoveInstruments,
  RemoveQueuedSeparation,
  SeparateSong,
  SetInstrumentMix,
  SetSeparationOptions,
} from "../../../api/instruments.go";
import { Meter, PeakReadout } from "./meter";
import { Fader } from "../ui/fader";
import { NumberInput } from "../ui/number-input";
import { Notice } from "../ui/notice";
import { LiveText } from "../ui/live-text";
import { Toggle } from "../ui/toggle";
import { Select } from "../ui/select";
import { askConfirm } from "../../lib/modal";
import { DIVIDER, openContextMenu } from "../../lib/context-menu";
import { handleError, logFailure } from "../../lib/service";
import { subscribePrefs } from "../../lib/prefs";
import {
  PART_KEY_EVENT,
  PART_SLOTS,
  besidePart,
  changePart,
  channelOf,
  chosenPart,
  drumless,
  drumsOnly,
  estimateText,
  flatParts,
  isDrumless,
  isDrumsOnly,
  isFlat,
  jobDevice,
  jobText,
  megabytes,
  noParts,
  partLabel,
  partProblem,
  partView,
  percentOf,
  readySpans,
  type PartChannel,
  type PartState,
  type PartView,
  type SeparationChoices,
} from "../../lib/instrument-model";

const PART_MARKS = [12, 0, -12, -24, -36, -48, -60];

const ENGINE_CHOICES = [
  { value: "auto", label: "Fast engine when installed" },
  { value: "fast", label: "Fast engine" },
  { value: "builtin", label: "Built-in engine" },
];

const DEVICE_CHOICES = [
  { value: "auto", label: "Graphics card when possible" },
  { value: "cpu", label: "Processor only" },
];

export interface InstrumentMixerProps {
  shown: boolean;
}

interface SharedParts {
  __pmParts?: string[];
}

export function InstrumentMixer(props: InstrumentMixerProps) {
  const [parts, setParts] = createSignal<PartState>(noParts());
  const [partNames, setPartNames] = createSignal<string[]>([]);
  const [partMix, setPartMix] = createSignal<PartChannel[]>([]);
  const [partChoices, setPartChoices] = createSignal<SeparationChoices>(noParts().options);
  const [partSongId, setPartSongId] = createSignal(0);
  const [partSongTitle, setPartSongTitle] = createSignal("");
  const [partSongSeconds, setPartSongSeconds] = createSignal(0);
  const [partStep, setPartStep] = createSignal(0.5);
  const [partChosen, setPartChosen] = createSignal("");
  const [partError, setPartError] = createSignal("");
  const [partNote, setPartNote] = createSignal("");
  const [partBar, setPartBar] = createSignal(0);
  const [partBarText, setPartBarText] = createSignal("");
  const [partEstimate, setPartEstimate] = createSignal("");
  const [partCanStart, setPartCanStart] = createSignal(false);
  const mixSending = { busy: false, again: false, song: 0 };
  const estimating = { key: "" };

  const view = (): PartView => partView(parts(), partSongId());
  const jobHere = () => parts().job.running && parts().job.songId === partSongId();

  onMount(() => {
    onCleanup(subscribePrefs((p) => setPartStep(p.faderStepDb)));
    Instruments().catch((e) => logFailure("instrument state failed", e));
  });

  createEffect(() => {
    const p = PlayerStream();
    setPartSongId(p && p.loaded ? p.songId : 0);
    setPartSongTitle(p && p.loaded ? p.title || "Untitled" : "");
    setPartSongSeconds(p && p.loaded ? p.durationMs / 1000 : 0);
  });

  createEffect(() => {
    const next = InstrumentStream() as PartState | undefined;
    if (!next || !next.song) return;
    setParts(next);
    setPartChoices(next.options);
    if (!mixSending.busy || mixSending.song !== next.song.songId) {
      (globalThis as unknown as SharedParts).__pmParts = next.song.parts;
      setPartNames(next.song.parts);
      setPartMix(next.song.mix);
      setPartChosen(chosenPart(next.song.parts, partChosen()));
    }
  });

  createEffect(() => {
    const s = parts();
    if (s.downloading) {
      setPartBar(percentOf(s.downloaded, s.modelBytes));
      setPartBarText("Downloading the model, " + megabytes(s.downloaded) + " of " + megabytes(s.modelBytes));
      return;
    }
    setPartBar(s.job.stage === "separating" ? Math.round(s.job.percent) : 0);
    const device = jobDevice(s.job);
    setPartBarText(
      s.job.running ? s.job.title + ": " + jobText(s.job).toLowerCase() + (device ? " " + device : "") : "",
    );
  });

  createEffect(() => {
    const spans = readySpans(parts().job.ready, partSongSeconds());
    const here = jobHere();
    requestAnimationFrame(() => {
      const bar = document.getElementById("pm-ready-bar");
      if (!bar) return;
      bar.replaceChildren(
        ...(here ? spans : []).map((span) => {
          const piece = document.createElement("span");
          piece.className = "ready-piece";
          piece.style.left = span.left + "%";
          piece.style.width = span.width + "%";
          return piece;
        }),
      );
    });
  });

  createEffect(() => {
    setPartNote(partProblem(parts(), partSongId()));
  });

  createEffect(() => {
    const song = partSongId();
    const choices = partChoices();
    const state = parts();
    const key = JSON.stringify([song, choices, state.tools, state.job.running, state.song.parts]);
    if (key === estimating.key) return;
    estimating.key = key;
    if (!song) {
      setPartEstimate("");
      setPartCanStart(false);
      return;
    }
    EstimateSeparation(song, choices)
      .then((estimate) => {
        if (estimating.key !== key) return;
        setPartEstimate(estimateText(estimate, choices));
        setPartCanStart(!estimate.problem && !estimate.alreadyHas);
      })
      .catch((e) => logFailure("could not estimate the separation", e));
  });

  async function partGuard(action: () => Promise<unknown>) {
    setPartError("");
    try {
      await action();
    } catch (e) {
      logFailure("instrument action failed", e);
      handleError(e, setPartError);
    }
  }

  async function sendMix() {
    if (mixSending.busy) {
      mixSending.again = true;
      return;
    }
    mixSending.busy = true;
    await partGuard(async () => {
      do {
        mixSending.again = false;
        await SetInstrumentMix(mixSending.song, partMix());
      } while (mixSending.again);
    });
    mixSending.busy = false;
  }

  function applyMix(next: PartChannel[]) {
    setPartMix(next);
    mixSending.song = partSongId();
    void sendMix();
  }

  function patchPart(id: string, patch: Partial<PartChannel>) {
    setPartChosen(id);
    applyMix(changePart(partNames(), partMix(), id, patch));
  }

  function choose(patch: Partial<SeparationChoices>) {
    const next = { ...partChoices(), ...patch };
    setPartChoices(next);
    void partGuard(() => SetSeparationOptions(next));
  }

  function levelWithin(db: number): number {
    return Math.min(12, Math.max(-60, Math.round(db * 10) / 10));
  }

  function startSeparation(choices: SeparationChoices) {
    void partGuard(() => SeparateSong(partSongId(), choices));
  }

  async function downloadModel() {
    await partGuard(async () => {
      const info = await InstrumentModel();
      const yes = await askConfirm({
        title: "Download the instrument model",
        message:
          "PracticeMusic downloads " +
          megabytes(info.bytes) +
          " from " +
          info.source +
          ". The model is " +
          info.credit +
          " (" +
          info.license +
          "). It then runs on this computer and your songs are not uploaded.",
        confirmLabel: "Download",
      });
      if (yes) await DownloadInstrumentModel();
    });
  }

  async function removeParts() {
    const yes = await askConfirm({
      title: "Remove separated instruments",
      message:
        "Delete the separated instruments for " +
        partSongTitle() +
        "? The song itself is not touched. You can separate it again later.",
      confirmLabel: "Remove instruments",
      danger: true,
    });
    if (yes) await partGuard(() => RemoveInstruments(partSongId()));
  }

  function partMenu(e: MouseEvent, id: string) {
    if (e.target instanceof HTMLInputElement && e.target.type !== "range") return;
    const channel = channelOf(partNames(), partMix(), id);
    setPartChosen(id);
    openContextMenu(e, [
      { label: channel.mute ? "Unmute" : "Mute", onSelect: () => patchPart(id, { mute: !channel.mute }) },
      { label: channel.solo ? "Solo off" : "Solo", onSelect: () => patchPart(id, { solo: !channel.solo }) },
      DIVIDER,
      { label: "Set level to 0 dB", disabled: channel.db === 0, onSelect: () => patchPart(id, { db: 0 }) },
      {
        label: "Reset every instrument",
        disabled: isFlat(partMix()),
        onSelect: () => applyMix(flatParts(partNames().length)),
      },
    ]);
  }

  function toggleDrumless() {
    applyMix(isDrumless(partNames(), partMix()) ? flatParts(partNames().length) : drumless(partNames(), partMix()));
  }

  function runPartKey(name: string) {
    if (view() !== "mixer") return;
    const id = chosenPart(partNames(), partChosen());
    const channel = channelOf(partNames(), partMix(), id);
    const step = partStep();
    const actions: Record<string, () => void> = {
      previous: () => setPartChosen(besidePart(partNames(), id, -1)),
      next: () => setPartChosen(besidePart(partNames(), id, 1)),
      up: () => patchPart(id, { db: levelWithin(channel.db + step) }),
      down: () => patchPart(id, { db: levelWithin(channel.db - step) }),
      unity: () => patchPart(id, { db: 0 }),
      mute: () => patchPart(id, { mute: !channel.mute }),
      solo: () => patchPart(id, { solo: !channel.solo }),
      "no-drums": toggleDrumless,
    };
    actions[name]?.();
  }

  onMount(() => {
    const onKey = (e: Event) => {
      if (props.shown) runPartKey((e as CustomEvent<string>).detail);
    };
    window.addEventListener(PART_KEY_EVENT, onKey);
    onCleanup(() => window.removeEventListener(PART_KEY_EVENT, onKey));
  });

  return (
    <div class="instruments" data-hidden={props.shown ? "false" : "true"}>
      <div class="panel-notices" showIf={!!partError() || !!partNote()}>
        <div showIf={!!partError()}>
          <Notice tone="bad" text={partError()} />
        </div>
        <div showIf={!!partNote() && !partError()}>
          <Notice tone="bad" text={partNote()} />
        </div>
      </div>

      <div class="separation-strip" data-hidden={parts().job.running || parts().queue.length > 0 ? "false" : "true"}>
        <div class="separation-now" data-hidden={parts().job.running ? "false" : "true"}>
          <div role="status">
            <LiveText class="instrument-progress-text" text={partBarText()} />
          </div>
          <progress class="instrument-progress" max="100" value={String(partBar())} aria-label="Separation progress" />
          <div id="pm-ready-bar" class="ready-bar" data-hidden={jobHere() ? "false" : "true"} aria-hidden="true" />
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            onClick={() => void partGuard(() => CancelSeparation())}
          >
            <Icon name="lucide:circle-x" />
            Cancel this song
          </button>
        </div>
        <div class="separation-queue" data-hidden={parts().queue.length > 0 ? "false" : "true"}>
          <div class="separation-queue-head">
            <span>{parts().queuePaused ? "Queue paused" : "Waiting"}</span>
            <button
              class="krate-button krate-button-ghost krate-button-sm"
              type="button"
              onClick={() => void partGuard(() => PauseSeparationQueue(!parts().queuePaused))}
            >
              {parts().queuePaused ? "Resume queue" : "Pause after this song"}
            </button>
            <button
              class="krate-button krate-button-ghost krate-button-sm"
              type="button"
              onClick={() => void partGuard(() => ClearSeparationQueue())}
            >
              Clear queue
            </button>
          </div>
          <ul class="separation-list">
            {parts().queue.map((item) => (
              <li key={item.songId}>
                <span>{item.title}</span>
                <button
                  class="krate-button krate-button-ghost krate-button-sm"
                  type="button"
                  aria-label={"Remove " + item.title + " from the queue"}
                  onClick={() => void partGuard(() => RemoveQueuedSeparation(item.songId))}
                >
                  Remove
                </button>
              </li>
            ))}
          </ul>
        </div>
      </div>

      <div class="instrument-prompt" data-hidden={view() === "mixer" ? "true" : "false"}>
        <div class="instrument-step" showIf={view() === "install"}>
          <p>Split a song into drums, bass, guitar, piano, vocals and the rest, then mix them like channels.</p>
          <Link class="krate-button krate-button-primary" href="/packages">
            <Icon name="lucide:package" />
            Install a separation engine
          </Link>
          <button class="krate-button krate-button-secondary" type="button" onClick={() => void downloadModel()}>
            <Icon name="lucide:download" />
            Download the built-in model
          </button>
          <p class="instrument-small">Nothing is downloaded until you confirm.</p>
          <div role="status" showIf={parts().downloading}>
            <LiveText class="instrument-progress-text" text={partBarText()} />
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              onClick={() => void partGuard(() => CancelInstrumentDownload())}
            >
              Cancel download
            </button>
          </div>
        </div>

        <div class="instrument-step" showIf={view() === "no-song"}>
          <p>Double-click a song in the library to load it, then split it into instruments here.</p>
        </div>

        <div class="instrument-step" showIf={view() === "loading"}>
          <p>Loading the instruments.</p>
        </div>

        <div class="instrument-step" showIf={view() === "waiting"}>
          <p>
            This song is being separated or waiting its turn. The player uses each finished part as it arrives, starting
            from where you are in the song, and plays the original elsewhere.
          </p>
        </div>

        <div class="instrument-step instrument-setup" data-hidden={view() === "setup" ? "false" : "true"}>
          <LiveText class="instrument-song" text={partSongTitle()} />
          <div class="instrument-options">
            <Toggle
              id="separate-drums"
              label="Split the drums"
              hint="Kick, snare, toms, hi-hat, ride and crash as separate parts."
              checked={partChoices().drums}
              onChange={(v) => choose({ drums: v })}
            />
            <Toggle
              id="separate-vocals"
              label="Cleaner vocals"
              hint="A second, larger model works on the voice first."
              checked={partChoices().vocals}
              onChange={(v) => choose({ vocals: v })}
            />
            <label class="field-label" for="separate-engine">
              Engine
            </label>
            <Select
              id="separate-engine"
              value={partChoices().engine}
              options={ENGINE_CHOICES}
              onChange={(v) => choose({ engine: v })}
            />
            <label class="field-label" for="separate-device">
              Runs on
            </label>
            <Select
              id="separate-device"
              value={partChoices().device}
              options={DEVICE_CHOICES}
              onChange={(v) => choose({ device: v })}
            />
          </div>
          <div role="status">
            <LiveText class="instrument-small" text={partEstimate()} />
          </div>
          <button
            class="krate-button krate-button-primary"
            type="button"
            disabled={!partCanStart()}
            onClick={() => startSeparation(partChoices())}
          >
            <Icon name="lucide:split" />
            {parts().job.running ? "Add to the queue" : "Separate this song"}
          </button>
          <Link class="instrument-small" href="/packages">
            What each choice needs is on the Packages page
          </Link>
        </div>
      </div>

      <div class="instrument-console" data-hidden={view() === "mixer" ? "false" : "true"}>
        <div class="instrument-bar" role="toolbar" aria-label="Instrument mix">
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            aria-pressed={isDrumless(partNames(), partMix()) ? "true" : "false"}
            data-on={isDrumless(partNames(), partMix()) ? "true" : "false"}
            data-tip="Mute the drums so you can play them yourself"
            data-command="mixer.no-drums"
            onClick={() => applyMix(drumless(partNames(), partMix()))}
          >
            No drums
          </button>
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            aria-pressed={isDrumsOnly(partNames(), partMix()) ? "true" : "false"}
            data-on={isDrumsOnly(partNames(), partMix()) ? "true" : "false"}
            data-tip="Hear only the drums, to learn the part"
            onClick={() => applyMix(drumsOnly(partNames(), partMix()))}
          >
            Drums only
          </button>
          <button
            class="krate-button krate-button-destructive krate-button-sm"
            type="button"
            data-tip="Every instrument at 0 dB, nothing muted"
            onClick={() => applyMix(flatParts(partNames().length))}
          >
            <Icon name="lucide:rotate-ccw" />
            Reset levels
          </button>
          <button
            class="krate-button krate-button-ghost krate-button-sm"
            type="button"
            showIf={
              parts().tools.drums &&
              parts().song.ready &&
              !parts().song.hasKit &&
              !(parts().job.running && parts().job.songId === partSongId())
            }
            data-tip="Split the drum part into kick, snare, toms, hi-hat, ride and crash"
            onClick={() => startSeparation({ ...partChoices(), drums: true, vocals: false })}
          >
            <Icon name="lucide:drum" />
            Split the drums
          </button>
          <span class="instrument-bar-space" />
          <button
            class="krate-button krate-button-destructive krate-button-sm"
            type="button"
            disabled={!parts().song.ready}
            onClick={() => void removeParts()}
          >
            <Icon name="lucide:trash-2" />
            Remove instruments
          </button>
        </div>
        <div class="channels instrument-channels">
          {PART_SLOTS.map((slot) => (
            <section
              class="strip"
              key={slot.id}
              data-tone={slot.tone}
              data-hidden={partNames().includes(slot.id) ? "false" : "true"}
              data-selected={partChosen() === slot.id ? "true" : "false"}
              data-muted={channelOf(partNames(), partMix(), slot.id).mute ? "true" : "false"}
              aria-label={partLabel(slot.id) + " instrument"}
              onClick={() => setPartChosen(slot.id)}
              onContextMenu={(e: MouseEvent) => partMenu(e, slot.id)}
            >
              <div class="strip-body">
                <div class="strip-readouts">
                  <NumberInput
                    id={"part-db-" + slot.id}
                    class="strip-db mono"
                    label={slot.label + " level in dB"}
                    tip="Level in dB. Type a number and press Enter."
                    unit="db"
                    value={channelOf(partNames(), partMix(), slot.id).db}
                    min={-60}
                    max={12}
                    decimals={1}
                    onCommit={(v) => patchPart(slot.id, { db: v })}
                  />
                  <PeakReadout which={"part:" + slot.id} />
                </div>
                <div class="strip-main">
                  <Fader
                    label={slot.label + " level"}
                    value={channelOf(partNames(), partMix(), slot.id).db}
                    min={-60}
                    max={12}
                    step={partStep()}
                    marks={PART_MARKS}
                    onInput={(v) => patchPart(slot.id, { db: v })}
                    onReset={() => patchPart(slot.id, { db: 0 })}
                  />
                  <Meter which={"part:" + slot.id} label={slot.label} />
                </div>
                <div class="strip-controls">
                  <div class="strip-buttons">
                    <button
                      class="strip-toggle"
                      type="button"
                      data-on={channelOf(partNames(), partMix(), slot.id).mute ? "true" : "false"}
                      data-kind="mute"
                      aria-pressed={channelOf(partNames(), partMix(), slot.id).mute}
                      aria-label={"Mute " + slot.label}
                      data-tip="Mute"
                      data-command="mixer.mute"
                      onClick={() => patchPart(slot.id, { mute: !channelOf(partNames(), partMix(), slot.id).mute })}
                    >
                      M
                    </button>
                    <button
                      class="strip-toggle"
                      type="button"
                      data-on={channelOf(partNames(), partMix(), slot.id).solo ? "true" : "false"}
                      data-kind="solo"
                      aria-pressed={channelOf(partNames(), partMix(), slot.id).solo}
                      aria-label={"Solo " + slot.label}
                      data-tip="Solo"
                      data-command="mixer.solo"
                      onClick={() => patchPart(slot.id, { solo: !channelOf(partNames(), partMix(), slot.id).solo })}
                    >
                      S
                    </button>
                  </div>
                </div>
              </div>
              <div class="strip-foot">
                <span class="strip-name">{slot.label}</span>
              </div>
            </section>
          ))}
        </div>
      </div>
    </div>
  );
}
