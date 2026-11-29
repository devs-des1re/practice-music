import { createSignal, createEffect } from "@krate/runtime";
import { RecordingStream, StartRecording, StopRecording } from "../../../api/recording.go";
import { LiveText } from "../ui/live-text";
import { finishedNote, noTake, takeLabel, type TakeState } from "../../lib/recording-model";
import { describeError, isOffline } from "../../lib/errors";
import { ReportedError, logFailure, startAudioForUser } from "../../lib/service";
import { closeToast, say } from "../../lib/toast";

export function RecordButton() {
  const [take, setTake] = createSignal<TakeState>(noTake());
  const [takeBusy, setTakeBusy] = createSignal(false);
  let seenFinish = -1;

  createEffect(() => {
    const next = RecordingStream();
    if (!next) return;
    const note = finishedNote(seenFinish, next);
    seenFinish = next.finish;
    setTake(next);
    if (!note) return;
    let tone: "success" | "warning" | "error" = "success";
    if (note.bad) tone = next.saved ? "warning" : "error";
    say(tone, next.saved ? "Recording saved" : "Recording not saved", note.text, "recording");
  });

  async function toggleTake() {
    if (takeBusy()) return;
    setTakeBusy(true);
    closeToast("recording-error");
    try {
      if (take().active) {
        await StopRecording();
      } else {
        await startAudioForUser();
        await StartRecording();
      }
    } catch (e) {
      logFailure("recording failed", e);
      if (isOffline(e)) return;
      say("error", "Recording failed", e instanceof ReportedError ? e.message : describeError(e), "recording-error");
    } finally {
      setTakeBusy(false);
    }
  }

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
    </div>
  );
}
