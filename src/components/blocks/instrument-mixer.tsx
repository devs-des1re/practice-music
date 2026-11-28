import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { PlayerStream } from "../../../api/player.go";
import {
  CancelInstrumentDownload,
  CancelSeparation,
  DownloadInstrumentModel,
  InstrumentModel,
  InstrumentStream,
  Instruments,
  RemoveInstruments,
  SeparateSong,
  SetInstrumentMix,
} from "../../../api/instruments.go";
import { Meter, PeakReadout } from "./meter";
import { Fader } from "../ui/fader";
import { NumberInput } from "../ui/number-input";
import { Notice } from "../ui/notice";
import { LiveText } from "../ui/live-text";
import { askConfirm } from "../../lib/modal";
import { DIVIDER, openContextMenu } from "../../lib/context-menu";
import { handleError, logFailure } from "../../lib/service";
import { subscribePrefs } from "../../lib/prefs";
import {
  INSTRUMENTS,
  PART_KEY_EVENT,
  besidePart,
  changePart,
  drumless,
  drumsOnly,
  flatParts,
  isDrumless,
  isDrumsOnly,
  isFlat,
  jobText,
  megabytes,
  noParts,
  partProblem,
  partView,
  percentOf,
  type PartChannel,
  type PartState,
  type PartView,
} from "../../lib/instrument-model";

const PART_MARKS = [12, 0, -12, -24, -36, -48, -60];

export interface InstrumentMixerProps {
  shown: boolean;
}

export function InstrumentMixer(props: InstrumentMixerProps) {
  const [parts, setParts] = createSignal<PartState>(noParts());
  const [partMix, setPartMix] = createSignal<PartChannel[]>(flatParts());
  const [partSongId, setPartSongId] = createSignal(0);
  const [partSongTitle, setPartSongTitle] = createSignal("");
  const [partStep, setPartStep] = createSignal(0.5);
  const [partChosen, setPartChosen] = createSignal(0);
  const [partError, setPartError] = createSignal("");
  const [partNote, setPartNote] = createSignal("");
  const [partBar, setPartBar] = createSignal(0);
  const [partBarText, setPartBarText] = createSignal("");
  const mixSending = { busy: false, again: false, song: 0 };

  const view = (): PartView => partView(parts(), partSongId());

  onMount(() => {
    onCleanup(subscribePrefs((p) => setPartStep(p.faderStepDb)));
    Instruments().catch((e) => logFailure("instrument state failed", e));
  });

  createEffect(() => {
    const p = PlayerStream();
    setPartSongId(p && p.loaded ? p.songId : 0);
    setPartSongTitle(p && p.loaded ? p.title || "Untitled" : "");
  });

  createEffect(() => {
    const next = InstrumentStream() as PartState | undefined;
    if (!next || !next.song.mix) return;
    setParts(next);
    if (!mixSending.busy || mixSending.song !== next.song.songId) setPartMix(next.song.mix);
  });

  createEffect(() => {
    const s = parts();
    if (s.downloading) {
      setPartBar(percentOf(s.downloaded, s.modelBytes));
      setPartBarText("Downloading the model, " + megabytes(s.downloaded) + " of " + megabytes(s.modelBytes));
      return;
    }
    setPartBar(s.job.stage === "separating" ? percentOf(s.job.done, s.job.total) : 0);
    setPartBarText(s.job.running ? s.job.title + ": " + jobText(s.job).toLowerCase() : "");
  });

  createEffect(() => {
    setPartNote(partProblem(parts(), partSongId()));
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

  function patchPart(index: number, patch: Partial<PartChannel>) {
    setPartChosen(index);
    applyMix(changePart(partMix(), index, patch));
  }

  function levelWithin(db: number): number {
    return Math.min(12, Math.max(-60, Math.round(db * 10) / 10));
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

  function partMenu(e: MouseEvent, index: number) {
    if (e.target instanceof HTMLInputElement && e.target.type !== "range") return;
    const channel = partMix()[index];
    setPartChosen(index);
    openContextMenu(e, [
      { label: channel.mute ? "Unmute" : "Mute", onSelect: () => patchPart(index, { mute: !channel.mute }) },
      { label: channel.solo ? "Solo off" : "Solo", onSelect: () => patchPart(index, { solo: !channel.solo }) },
      DIVIDER,
      { label: "Set level to 0 dB", disabled: channel.db === 0, onSelect: () => patchPart(index, { db: 0 }) },
      { label: "Reset every instrument", disabled: isFlat(partMix()), onSelect: () => applyMix(flatParts()) },
    ]);
  }

  function runPartKey(name: string) {
    if (view() !== "mixer") return;
    const index = partChosen();
    const channel = partMix()[index];
    const step = partStep();
    const actions: Record<string, () => void> = {
      previous: () => setPartChosen(besidePart(index, -1)),
      next: () => setPartChosen(besidePart(index, 1)),
      up: () => patchPart(index, { db: levelWithin(channel.db + step) }),
      down: () => patchPart(index, { db: levelWithin(channel.db - step) }),
      unity: () => patchPart(index, { db: 0 }),
      mute: () => patchPart(index, { mute: !channel.mute }),
      solo: () => patchPart(index, { solo: !channel.solo }),
      "no-drums": () => applyMix(isDrumless(partMix()) ? flatParts() : drumless(partMix())),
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

      <div class="instrument-prompt" showIf={view() !== "mixer"}>
        <div class="instrument-step" showIf={view() === "download"}>
          <p>Split a song into drums, bass, guitar, piano, vocals and the rest, then mix them like channels.</p>
          <button class="krate-button krate-button-primary" type="button" onClick={() => void downloadModel()}>
            <Icon name="lucide:download" />
            Download the model
          </button>
          <p class="instrument-small">Nothing is downloaded until you confirm.</p>
        </div>

        <div class="instrument-step" showIf={view() === "no-song"}>
          <p>Double-click a song in the library to load it, then split it into instruments here.</p>
        </div>

        <div class="instrument-step" showIf={view() === "separate"}>
          <LiveText class="instrument-song" text={partSongTitle()} />
          <button
            class="krate-button krate-button-primary"
            type="button"
            onClick={() => void partGuard(() => SeparateSong(partSongId()))}
          >
            <Icon name="lucide:split" />
            Separate this song
          </button>
          <p class="instrument-small">
            This runs on your computer and can take as long as the song or longer. For a short while at the start it
            needs about 4 GB of free memory. Piano is the least accurate part.
          </p>
        </div>

        <div class="instrument-step" showIf={view() === "loading"}>
          <p>Loading the instruments.</p>
        </div>

        <div class="instrument-step" showIf={view() === "working" || view() === "downloading"}>
          <div role="status">
            <LiveText class="instrument-progress-text" text={partBarText()} />
          </div>
          <progress class="instrument-progress" max="100" value={String(partBar())} aria-label="Progress" />
          <button
            class="krate-button krate-button-secondary"
            type="button"
            showIf={view() === "working"}
            onClick={() => void partGuard(() => CancelSeparation())}
          >
            <Icon name="lucide:circle-x" />
            Cancel separation
          </button>
          <button
            class="krate-button krate-button-secondary"
            type="button"
            showIf={view() === "downloading"}
            onClick={() => void partGuard(() => CancelInstrumentDownload())}
          >
            <Icon name="lucide:circle-x" />
            Cancel download
          </button>
        </div>
      </div>

      <div class="instrument-console" data-hidden={view() === "mixer" ? "false" : "true"}>
        <div class="instrument-bar" role="toolbar" aria-label="Instrument mix">
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            aria-pressed={isDrumless(partMix()) ? "true" : "false"}
            data-on={isDrumless(partMix()) ? "true" : "false"}
            data-tip="Mute the drums so you can play them yourself"
            data-command="mixer.no-drums"
            onClick={() => applyMix(drumless(partMix()))}
          >
            No drums
          </button>
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            aria-pressed={isDrumsOnly(partMix()) ? "true" : "false"}
            data-on={isDrumsOnly(partMix()) ? "true" : "false"}
            data-tip="Hear only the drums, to learn the part"
            onClick={() => applyMix(drumsOnly(partMix()))}
          >
            Drums only
          </button>
          <button
            class="krate-button krate-button-ghost krate-button-sm"
            type="button"
            data-tip="Every instrument at 0 dB, nothing muted"
            onClick={() => applyMix(flatParts())}
          >
            <Icon name="lucide:rotate-ccw" />
            Reset levels
          </button>
          <span class="instrument-bar-space" />
          <button
            class="krate-button krate-button-ghost krate-button-sm"
            type="button"
            onClick={() => void removeParts()}
          >
            <Icon name="lucide:trash-2" />
            Remove instruments
          </button>
        </div>
        <div class="channels instrument-channels">
          {INSTRUMENTS.map((part) => (
            <section
              class="strip"
              key={part.index}
              data-tone={part.tone}
              data-selected={partChosen() === part.index ? "true" : "false"}
              data-muted={partMix()[part.index].mute ? "true" : "false"}
              aria-label={part.label + " instrument"}
              onClick={() => setPartChosen(part.index)}
              onContextMenu={(e: MouseEvent) => partMenu(e, part.index)}
            >
              <div class="strip-body">
                <div class="strip-readouts">
                  <NumberInput
                    id={"part-db-" + part.index}
                    class="strip-db mono"
                    label={part.label + " level in dB"}
                    tip="Level in dB. Type a number and press Enter."
                    unit="db"
                    value={partMix()[part.index].db}
                    min={-60}
                    max={12}
                    decimals={1}
                    onCommit={(v) => patchPart(part.index, { db: v })}
                  />
                  <PeakReadout which={"part" + part.index} />
                </div>
                <div class="strip-main">
                  <Fader
                    label={part.label + " level"}
                    value={partMix()[part.index].db}
                    min={-60}
                    max={12}
                    step={partStep()}
                    marks={PART_MARKS}
                    onInput={(v) => patchPart(part.index, { db: v })}
                    onReset={() => patchPart(part.index, { db: 0 })}
                  />
                  <Meter which={"part" + part.index} label={part.label} />
                </div>
                <div class="strip-controls">
                  <div class="strip-buttons">
                    <button
                      class="strip-toggle"
                      type="button"
                      data-on={partMix()[part.index].mute ? "true" : "false"}
                      data-kind="mute"
                      aria-pressed={partMix()[part.index].mute}
                      aria-label={"Mute " + part.label}
                      data-tip="Mute"
                      data-command="mixer.mute"
                      onClick={() => patchPart(part.index, { mute: !partMix()[part.index].mute })}
                    >
                      M
                    </button>
                    <button
                      class="strip-toggle"
                      type="button"
                      data-on={partMix()[part.index].solo ? "true" : "false"}
                      data-kind="solo"
                      aria-pressed={partMix()[part.index].solo}
                      aria-label={"Solo " + part.label}
                      data-tip="Solo"
                      data-command="mixer.solo"
                      onClick={() => patchPart(part.index, { solo: !partMix()[part.index].solo })}
                    >
                      S
                    </button>
                  </div>
                </div>
              </div>
              <div class="strip-foot">
                <span class="strip-name">{part.label}</span>
              </div>
            </section>
          ))}
        </div>
      </div>
    </div>
  );
}
