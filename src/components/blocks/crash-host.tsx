import { createSignal, onMount, onCleanup } from "@krate/runtime";
import { Dialog } from "@krate/components/dialog";
import { LiveText } from "../ui/live-text";
import { PrepareReport, SendReport } from "../../../api/reports.go";
import { NOTE_LIMIT, closeCrash, crashSummary, openCrash, subscribeCrash, type Crash } from "../../lib/crash";
import { describeError } from "../../lib/errors";
import { logFailure } from "../../lib/service";
import { Toggle } from "../ui/toggle";

export function CrashHost() {
  const [crashVisible, setCrashVisible] = createSignal(false);
  const [crashLine, setCrashLine] = createSignal("");
  const [crashDetails, setCrashDetails] = createSignal("");
  const [crashStage, setCrashStage] = createSignal("checking");
  const [crashStatus, setCrashStatus] = createSignal("");
  const [crashLog, setCrashLog] = createSignal("");

  const noteBox = () => document.getElementById("pm-crash-note") as HTMLTextAreaElement | null;
  const logChoice = () => document.getElementById("pm-crash-log") as HTMLInputElement | null;

  async function describeCrash(crash: Crash) {
    try {
      const draft = await PrepareReport(crash);
      if (openCrash() !== crash) return;
      setCrashDetails(draft.details);
      setCrashLog(draft.log);
      setCrashStage(draft.canSend ? "ready" : "unavailable");
    } catch {
      if (openCrash() !== crash) return;
      setCrashDetails(crash.context + "\n" + crash.name + ": " + crash.message + "\n" + crash.stack);
      setCrashStage("unavailable");
    }
  }

  async function sendCrash() {
    const crash = openCrash();
    if (!crash || crashStage() !== "ready") return;
    setCrashStage("sending");
    setCrashStatus("Sending the report.");
    try {
      await SendReport(crash, noteBox()?.value || "", !!logChoice()?.checked);
      setCrashStage("sent");
      setCrashStatus("Report sent. Thank you.");
    } catch (e) {
      setCrashStage("ready");
      setCrashStatus(describeError(e));
    }
  }

  async function copyCrash() {
    try {
      await navigator.clipboard.writeText(crashDetails());
      setCrashStatus("Copied.");
    } catch {
      setCrashStatus("Could not copy. Open the error details and select the text.");
    }
  }

  onMount(() => {
    const stop = subscribeCrash((crash) => {
      if (!crash) {
        setCrashVisible(false);
        return;
      }
      setCrashLine(crashSummary(crash));
      setCrashDetails("");
      setCrashStatus("");
      setCrashLog("");
      setCrashStage("checking");
      const box = noteBox();
      if (box) box.value = "";
      const choice = logChoice();
      if (choice) choice.checked = false;
      setCrashVisible(true);
      void describeCrash(crash);
    });
    const onThrown = (e: ErrorEvent) => logFailure("unexpected error", e.error || e.message);
    const onRejected = (e: PromiseRejectionEvent) => logFailure("unexpected error", e.reason);
    window.addEventListener("error", onThrown);
    window.addEventListener("unhandledrejection", onRejected);
    onCleanup(() => {
      stop();
      window.removeEventListener("error", onThrown);
      window.removeEventListener("unhandledrejection", onRejected);
    });
  });

  return (
    <Dialog
      id="pm-crash"
      class="pm-modal"
      label="Something went wrong"
      open={crashVisible()}
      onOpenChange={(next: boolean) => {
        if (!next) closeCrash();
      }}
    >
      <Dialog.Content class="pm-modal-content pm-crash-content">
        <div class="pm-modal-title pm-crash-title">
          <Icon name="lucide:triangle-alert" />
          Something went wrong
        </div>
        <div class="pm-crash-error" role="alert">
          <LiveText class="pm-crash-line" text={crashLine()} />
        </div>
        <div
          class="pm-modal-field pm-crash-field"
          data-hidden={crashStage() === "ready" || crashStage() === "sending" ? "false" : "true"}
        >
          <label class="field-label" for="pm-crash-note">
            What were you doing? (optional)
          </label>
          <textarea id="pm-crash-note" class="krate-input pm-crash-note" rows={4} maxLength={NOTE_LIMIT} />
          <Toggle
            id="pm-crash-log"
            label="Also send the last lines of the log file"
            hint="They can include file and song names."
            checked={false}
            onChange={() => undefined}
          />
          <p class="pm-modal-message">
            Nothing is sent unless you press Send report. It sends your note, the error details below, and the log lines
            only if you switch them on.
          </p>
        </div>
        <p class="pm-modal-message" showIf={crashStage() === "unavailable"}>
          This copy of PracticeMusic cannot send reports. You can copy the details and share them yourself.
        </p>
        <details class="pm-crash-details">
          <summary>Error details</summary>
          <LiveText class="pm-crash-text" text={crashDetails()} />
        </details>
        <details class="pm-crash-details" data-hidden={crashLog() ? "false" : "true"}>
          <summary>Log lines</summary>
          <LiveText class="pm-crash-text" text={crashLog()} />
        </details>
        <div role="status" showIf={!!crashStatus()}>
          <LiveText class="pm-crash-status" text={crashStatus()} />
        </div>
        <div class="pm-modal-actions">
          <button class="krate-button krate-button-secondary" type="button" onClick={() => closeCrash()}>
            <Icon name="lucide:x" />
            Close
          </button>
          <button
            class="krate-button krate-button-primary"
            type="button"
            showIf={crashStage() === "unavailable"}
            onClick={() => void copyCrash()}
          >
            <Icon name="lucide:copy" />
            Copy details
          </button>
          <button
            class="krate-button krate-button-primary"
            type="button"
            showIf={crashStage() === "ready" || crashStage() === "sending"}
            disabled={crashStage() === "sending"}
            onClick={() => void sendCrash()}
          >
            <Icon name="lucide:send" />
            Send report
          </button>
        </div>
      </Dialog.Content>
    </Dialog>
  );
}
