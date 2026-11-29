import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { AudioStream } from "../../../api/audio.go";
import { Engine, Health } from "../../../api/host.go";
import { countdownText } from "../../lib/errors";
import {
  noteAudioRunning,
  reportOnline,
  requestAudio,
  retryAudio,
  serviceState,
  subscribeService,
  type ServiceState,
} from "../../lib/service";
import { closeToast, showToast, type ToastAction } from "../../lib/toast";
import { openSettings } from "../../lib/go";

const PROBE_FIRST_MS = 1000;
const PROBE_MAX_MS = 10000;

export function ServiceWatch() {
  const [serviceSnap, setServiceSnap] = createSignal<ServiceState>(serviceState());
  const [retrying, setRetrying] = createSignal(false);

  onMount(() => {
    const stop = subscribeService((s) => setServiceSnap(s));
    const tick = window.setInterval(() => setServiceSnap({ ...serviceState() }), 1000);
    onCleanup(() => {
      stop();
      window.clearInterval(tick);
    });
  });

  createEffect(() => {
    const state = serviceSnap();
    const waiting = retrying();
    const failed = state.audio === "failed" || state.audio === "paused";
    if (!state.offline && !failed) {
      if (state.audio !== "starting") closeToast("service");
      return;
    }
    const buttons: ToastAction[] = [
      { id: "retry", label: "Retry now", main: true, keepOpen: true, disabled: waiting, run: () => void retry() },
    ];
    if (!state.offline)
      buttons.push({ id: "audio", label: "Audio settings", keepOpen: true, run: () => openSettings("audio") });
    const after =
      state.audio === "paused" ? "Automatic retries have stopped." : countdownText(state.retryAt, Date.now());
    showToast({
      key: "service",
      tone: state.offline ? "error" : "warning",
      title: state.offline ? "Lost contact with the PracticeMusic host" : "Audio output is unavailable",
      text: state.offline ? "Reconnecting automatically." : (state.message + " " + after).trim(),
      signature: state.offline ? "offline" : "audio " + state.message,
      actions: buttons,
    });
  });

  createEffect(() => {
    const audio = AudioStream();
    const engine = Engine();
    const running = !!audio && audio.running;
    noteAudioRunning(running);
    if (engine && engine.state === "running" && !running) requestAudio();
  });

  createEffect(() => {
    if (!serviceSnap().offline) return;
    let attempt = 0;
    let timer = 0;
    const probe = async () => {
      try {
        await Health();
        reportOnline();
      } catch {
        attempt += 1;
        timer = window.setTimeout(probe, Math.min(PROBE_MAX_MS, PROBE_FIRST_MS * 2 ** attempt));
      }
    };
    timer = window.setTimeout(probe, PROBE_FIRST_MS);
    onCleanup(() => window.clearTimeout(timer));
  });

  async function retry() {
    setRetrying(true);
    try {
      if (serviceSnap().offline) {
        await Health();
        reportOnline();
      } else {
        await retryAudio();
      }
    } catch {
      return;
    } finally {
      setRetrying(false);
    }
  }

  return <span class="watch" hidden></span>;
}
