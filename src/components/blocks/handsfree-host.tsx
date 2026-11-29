import { createSignal, createEffect, onMount, onCleanup } from "@krate/runtime";
import { HandsFreeKey, HandsFreePanic, HandsFreeSetArmed, HandsFreeStream } from "../../../api/rules.go";
import { LiveText } from "../ui/live-text";
import { KEYMAP, chordOf } from "../../lib/keymap";
import { eventFor, footswitchKey, ruleKeyName, wantsKey } from "../../lib/rule-keys";
import { safeShortcut } from "../../lib/rule-blocks";
import { logFailure } from "../../lib/service";

const MESSAGE_MS = 5000;

interface CueShared {
  context: AudioContext | null;
  seen: number;
  started: boolean;
}

function cueShared(): CueShared {
  const holder = globalThis as unknown as { __pmCues?: CueShared };
  if (!holder.__pmCues) holder.__pmCues = { context: null, seen: 0, started: false };
  return holder.__pmCues;
}

const CUES: Record<string, [number, number][]> = {
  tick: [[1200, 0]],
  good: [
    [660, 0],
    [990, 0.09],
  ],
  bad: [
    [220, 0],
    [175, 0.12],
  ],
  ready: [
    [520, 0],
    [520, 0.18],
  ],
};

function playCue(name: string) {
  const shared = cueShared();
  if (!shared.context) shared.context = new AudioContext();
  const audio = shared.context;
  void audio.resume().catch(() => undefined);
  for (const [frequency, delay] of CUES[name] ?? CUES.tick) {
    const tone = audio.createOscillator();
    const level = audio.createGain();
    const at = audio.currentTime + delay;
    tone.frequency.value = frequency;
    level.gain.setValueAtTime(0.18, at);
    level.gain.exponentialRampToValueAtTime(0.001, at + 0.08);
    tone.connect(level);
    level.connect(audio.destination);
    tone.start(at);
    tone.stop(at + 0.09);
  }
}

function pressShortcut(command: string) {
  const found = KEYMAP.find((entry) => entry.id === command);
  if (!found || !safeShortcut(command)) return;
  document.body.dispatchEvent(
    new KeyboardEvent("keydown", { ...eventFor(found.keys[0]), bubbles: true, cancelable: true }),
  );
}

export function HandsFreeStatus() {
  const [armedNow, setArmedNow] = createSignal(false);
  const [ruleMessage, setRuleMessage] = createSignal("");
  const [ruleTone, setRuleTone] = createSignal("info");
  const listening = { keys: [] as string[], held: new Set<string>(), timer: 0 };

  function show(text: string, tone: string) {
    window.clearTimeout(listening.timer);
    setRuleTone(tone || "info");
    setRuleMessage(text);
    listening.timer = window.setTimeout(() => setRuleMessage(""), MESSAGE_MS);
  }

  createEffect(() => {
    const state = HandsFreeStream();
    if (!state) return;
    setArmedNow(state.armed);
    listening.keys = state.keys || [];
    const shared = cueShared();
    const fresh = (state.feedback || []).filter((item) => item.seq > shared.seen);
    const newest = state.feedback?.[state.feedback.length - 1]?.seq ?? 0;
    const first = !shared.started;
    shared.started = true;
    shared.seen = Math.max(shared.seen, newest);
    if (first) return;
    for (const item of fresh) {
      if (item.kind === "message") show(item.text, item.tone);
      else if (item.kind === "cue") playCue(item.text);
      else if (item.kind === "shortcut") pressShortcut(item.text);
    }
  });

  function toggleArmed() {
    HandsFreeSetArmed(!armedNow()).catch((e) => logFailure("could not change hands-free", e));
  }

  function stopRules() {
    HandsFreePanic()
      .then(() => show("Every rule was stopped.", "info"))
      .catch((e) => logFailure("could not stop the rules", e));
  }

  onMount(() => {
    const typing = (target: EventTarget | null) =>
      target instanceof HTMLTextAreaElement ||
      (target instanceof HTMLInputElement && !["range", "checkbox", "radio", "button"].includes(target.type));
    const down = (e: KeyboardEvent) => {
      if (!e.isTrusted || listening.keys.length === 0) return;
      const wanted = wantsKey(listening.keys, ruleKeyName(e, chordOf));
      if (!wanted || (typing(e.target) && !footswitchKey(ruleKeyName(e, chordOf)))) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (e.repeat) return;
      listening.held.add(e.code + "|" + wanted);
      HandsFreeKey(wanted, true).catch((err) => logFailure("could not send a key", err));
    };
    const up = (e: KeyboardEvent) => {
      for (const entry of Array.from(listening.held)) {
        const [code, wanted] = entry.split("|");
        if (code !== e.code) continue;
        listening.held.delete(entry);
        e.preventDefault();
        HandsFreeKey(wanted, false).catch((err) => logFailure("could not send a key", err));
      }
    };
    window.addEventListener("keydown", down, true);
    window.addEventListener("keyup", up, true);
    onCleanup(() => {
      window.removeEventListener("keydown", down, true);
      window.removeEventListener("keyup", up, true);
      window.clearTimeout(listening.timer);
    });
  });

  return (
    <div class="handsfree-status">
      <button
        class="krate-button krate-button-ghost krate-button-sm arm-button"
        type="button"
        aria-pressed={armedNow() ? "true" : "false"}
        data-on={armedNow() ? "true" : "false"}
        data-tip={armedNow() ? "Hands-free is armed. Click to stop listening." : "Arm hands-free rules"}
        data-command="app.arm"
        onClick={toggleArmed}
      >
        <Icon name="lucide:hand" />
        <LiveText class="arm-label" text={armedNow() ? "Armed" : "Hands-free"} />
      </button>
      <button
        class="krate-button krate-button-ghost krate-button-icon krate-button-sm stop-rules"
        type="button"
        data-on={armedNow() ? "true" : "false"}
        aria-label="Stop every rule"
        data-tip="Stop every rule that is running"
        data-command="app.panic"
        onClick={stopRules}
      >
        <Icon name="lucide:octagon-x" />
      </button>
      <div class="rule-message" role="status" data-tone={ruleTone()} data-hidden={ruleMessage() ? "false" : "true"}>
        <LiveText class="rule-message-text" text={ruleMessage()} />
      </div>
    </div>
  );
}
