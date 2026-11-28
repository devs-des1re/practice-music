import { createSignal, createEffect, onCleanup } from "@krate/runtime";
import { RecordingStream, StartRecording, StopRecording } from "../../../api/recording.go";
import { LiveText } from "../ui/live-text";
import { finishedNote, noTake, takeLabel, type TakeState } from "../../lib/recording-model";
import { describeError, isOffline } from "../../lib/errors";
import { ReportedError, logFailure, startAudioForUser } from "../../lib/service";

const NOTE_MS = 8000;

export function RecordButton() {
  const [take, setTake] = createSignal<TakeState>(noTake());
  const [takeBusy, setTakeBusy] = createSignal(false);
  const [takeMessage, setTakeMessage] = createSignal("");
  const [takeBad, setTakeBad] = createSignal(false);
  let seenFinish = -1;
  let hideTimer = 0;

  function showTakeNote(text: string, bad: boolean) {
    window.clearTimeout(hideTimer);
    setTakeBad(bad);
    setTakeMessage(text);
    if (text) hideTimer = window.setTimeout(() => setTakeMessage(""), NOTE_MS);
  }

  createEffect(() => {
    const next = RecordingStream();
    if (!next) return;
    const note = finishedNote(seenFinish, next);
    seenFinish = next.finish;
    setTake(next);
    if (note) showTakeNote(note.text, note.bad);
  });

  async function toggleTake() {
    if (takeBusy()) return;
    setTakeBusy(true);
    showTakeNote("", false);
    try {
      if (take().active) {
        await StopRecording();
      } else {
        await startAudioForUser();
        await StartRecording();
      }
    } catch (e) {
      logFailure("recording failed", e);
      if (!(e instanceof ReportedError) && !isOffline(e)) showTakeNote(describeError(e), true);
      else if (e instanceof ReportedError) showTakeNote(e.message, true);
    } finally {
      setTakeBusy(false);
    }
  }

  onCleanup(() => window.clearTimeout(hideTimer));

  return (
    <div class="record">
      <button
        class="krate-button krate-button-ghost krate-button-sm record-button"
        type="button"
        aria-pressed={take().active ? "true" : "false"}
        data-active={take().active ? "true" : "false"}
        data-tip={take().active ? "Stop and save the recording" : "Record what PracticeMusic plays"}
        data-command="app.record"
        disabled={takeBusy()}
        onClick={() => void toggleTake()}
      >
        <span class="record-start" showIf={!take().active}>
          <Icon name="lucide:circle-dot" />
        </span>
        <span class="record-stop" showIf={take().active}>
          <Icon name="lucide:square" />
        </span>
        <LiveText class="record-label" text={takeLabel(take())} />
      </button>
      <div class="record-note" role="status" data-bad={takeBad() ? "true" : "false"} showIf={!!takeMessage()}>
        <LiveText class="record-note-text" text={takeMessage()} />
        <button
          class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
          type="button"
          aria-label="Dismiss"
          data-tip="Dismiss"
          onClick={() => showTakeNote("", false)}
        >
          <Icon name="lucide:x" />
        </button>
      </div>
    </div>
  );
}
