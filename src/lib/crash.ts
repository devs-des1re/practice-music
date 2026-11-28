export interface Crash {
  context: string;
  name: string;
  message: string;
  stack: string;
  page: string;
}

interface CrashShared {
  open: Crash | null;
  offered: Set<string>;
  listeners: Set<(next: Crash | null) => void>;
}

const HARMLESS = /resizeobserver loop|^script error\.?$|aborterror/i;

export const NOTE_LIMIT = 4096;

function crashShared(): CrashShared {
  const holder = globalThis as unknown as { __pmCrash?: CrashShared };
  if (!holder.__pmCrash) holder.__pmCrash = { open: null, offered: new Set(), listeners: new Set() };
  return holder.__pmCrash;
}

function plainText(value: unknown): string {
  if (typeof value === "string") return value;
  try {
    return JSON.stringify(value) ?? String(value);
  } catch {
    return String(value);
  }
}

export function crashFrom(context: string, reason: unknown, page: string): Crash {
  const shape = (typeof reason === "object" && reason !== null ? reason : {}) as {
    name?: unknown;
    message?: unknown;
    stack?: unknown;
    code?: unknown;
  };
  const kind = typeof shape.name === "string" && shape.name ? shape.name : "Error";
  const code = typeof shape.code === "string" && shape.code ? " (" + shape.code + ")" : "";
  return {
    context,
    name: kind + code,
    message: typeof shape.message === "string" ? shape.message || "No message" : plainText(reason),
    stack: typeof shape.stack === "string" ? shape.stack : "",
    page,
  };
}

export function worthReporting(crash: Crash): boolean {
  return !HARMLESS.test(crash.message) && !HARMLESS.test(crash.name);
}

export function crashSummary(crash: Crash): string {
  const text = crash.message.split("\n")[0].trim();
  return text.length > 220 ? text.slice(0, 217) + "..." : text;
}

function publishCrash(next: Crash | null) {
  crashShared().open = next;
  for (const fn of crashShared().listeners) fn(next);
}

export function noteCrash(context: string, reason: unknown) {
  const page = typeof location === "undefined" ? "" : location.pathname;
  const crash = crashFrom(context, reason, page);
  const key = [crash.context, crash.name, crash.message].join("|");
  if (!worthReporting(crash) || crashShared().open || crashShared().offered.has(key)) return;
  crashShared().offered.add(key);
  publishCrash(crash);
}

export function subscribeCrash(fn: (next: Crash | null) => void): () => void {
  crashShared().listeners.add(fn);
  fn(crashShared().open);
  return () => {
    crashShared().listeners.delete(fn);
  };
}

export function openCrash(): Crash | null {
  return crashShared().open;
}

export function closeCrash() {
  if (crashShared().open) publishCrash(null);
}
