import type { KeyLike } from "./keymap";

export function ruleKeyName(e: KeyLike, chordOf: (e: KeyLike) => string): string {
  const chord = chordOf(e);
  if (chord) return chord;
  const key = e.key === " " ? "Space" : e.key;
  if (!key || ["Shift", "Control", "Alt", "Meta"].includes(key)) return "";
  const parts: string[] = [];
  if (e.ctrlKey || e.metaKey) parts.push("Ctrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  parts.push(key.length === 1 ? key.toUpperCase() : key);
  return parts.join("+");
}

export function normalKey(name: string): string {
  return name.replace(/\s+/g, "").toLowerCase();
}

export function wantsKey(wanted: string[], pressed: string): string {
  const target = normalKey(pressed);
  return wanted.find((key) => normalKey(key) === target) ?? "";
}

export function footswitchKey(name: string): boolean {
  return /^(Ctrl\+|Alt\+|Shift\+)*F(1[3-9]|2[0-4])$/i.test(name);
}

const CODES: Record<string, [string, string]> = {
  "-": ["-", "Minus"],
  "=": ["=", "Equal"],
  "[": ["[", "BracketLeft"],
  "]": ["]", "BracketRight"],
  ",": [",", "Comma"],
  ".": [".", "Period"],
  "/": ["/", "Slash"],
  Space: [" ", "Space"],
  Up: ["ArrowUp", "ArrowUp"],
  Down: ["ArrowDown", "ArrowDown"],
  Left: ["ArrowLeft", "ArrowLeft"],
  Right: ["ArrowRight", "ArrowRight"],
};

export function eventFor(chord: string): KeyLike {
  const parts = chord.split("+");
  const name = parts.pop() || "+";
  let key = name;
  let code = name;
  if (CODES[name]) [key, code] = CODES[name];
  else if (/^[A-Z]$/.test(name)) {
    key = name.toLowerCase();
    code = "Key" + name;
  } else if (/^[0-9]$/.test(name)) code = "Digit" + name;
  const shiftKey = parts.includes("Shift");
  if (shiftKey && /^[a-z]$/.test(key)) key = key.toUpperCase();
  if (shiftKey && name === "/") key = "?";
  return { key, code, ctrlKey: parts.includes("Ctrl"), altKey: parts.includes("Alt"), metaKey: false, shiftKey };
}

export interface TraceShape {
  id: string;
  progress: number;
  total: number;
  reason: string;
  fired: number;
  firedAt: number;
  running: boolean;
  block: string;
}

export function traceText(trace: TraceShape | undefined, now: number): string {
  if (!trace) return "Not saved yet";
  if (trace.running) return "Running now";
  const parts: string[] = [];
  if (trace.total > 0 && trace.progress > 0 && trace.progress < trace.total)
    parts.push("Heard step " + trace.progress + " of " + trace.total);
  if (trace.fired > 0) {
    const ago = Math.max(0, Math.round((now - trace.firedAt) / 1000));
    parts.push("Started " + trace.fired + (trace.fired === 1 ? " time" : " times") + ", last " + ago + " s ago");
  }
  if (trace.reason) parts.push("Last time: " + trace.reason);
  return parts.join(". ") || "Waiting";
}

export function highlightedBlocks(traces: TraceShape[], order: { ruleId: string; steps: string[] }[]): string[] {
  const out: string[] = [];
  for (const trace of traces) {
    if (trace.running && trace.block) out.push(trace.block);
    const steps = order.find((o) => o.ruleId === trace.id)?.steps ?? [];
    if (!trace.running && trace.progress > 0 && trace.progress < steps.length)
      out.push(...steps.slice(0, trace.progress));
  }
  return out;
}

export interface SimulatedShape {
  actions: { atMs: number; rule: string; label: string; when: string; args: Record<string, unknown> | null }[];
  rules: { id: string; name: string; fired: number; reason: string }[];
}

export function simulationLines(result: SimulatedShape): string[] {
  const lines = result.actions.map((action) => {
    const details = Object.values(action.args ?? {})
      .map((v) => String(v))
      .join(", ");
    const when = action.when === "now" || !action.when ? "" : " on the next " + action.when;
    return (
      (action.atMs / 1000).toFixed(1) +
      " s: " +
      action.rule +
      " would " +
      action.label +
      (details ? " (" + details + ")" : "") +
      when
    );
  });
  for (const rule of result.rules)
    if (rule.fired === 0)
      lines.push(rule.name + " did not start" + (rule.reason ? ": " + rule.reason : " from this playing"));
  return lines;
}
