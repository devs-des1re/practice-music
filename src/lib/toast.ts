export type ToastTone = "info" | "success" | "warning" | "error";

export interface ToastAction {
  id: string;
  label: string;
  main?: boolean;
  keepOpen?: boolean;
  disabled?: boolean;
  run: () => void;
}

export interface ToastInput {
  key?: string;
  tone?: ToastTone;
  title: string;
  text?: string;
  progress?: number | null;
  actions?: ToastAction[];
  sticky?: boolean;
  signature?: string;
  fresh?: boolean;
  onDismiss?: () => void;
}

export interface ToastItem {
  id: number;
  key: string;
  tone: ToastTone;
  title: string;
  text: string;
  progress: number | null;
  actions: ToastAction[];
  duration: number;
  signature: string;
  onDismiss: (() => void) | null;
}

interface ToastTimer {
  handle: ReturnType<typeof setTimeout> | null;
  left: number;
  since: number;
  holds: Set<string>;
}

interface ToastStore {
  items: ToastItem[];
  serial: number;
  hidden: Map<string, string>;
  timers: Map<number, ToastTimer>;
  listeners: Set<(items: ToastItem[]) => void>;
}

export const TOAST_LIMIT = 5;
const SHORT_MS = 5000;
const WARNING_MS = 8000;

function toastStore(): ToastStore {
  const holder = globalThis as unknown as { __pmToasts?: ToastStore };
  if (!holder.__pmToasts)
    holder.__pmToasts = { items: [], serial: 0, hidden: new Map(), timers: new Map(), listeners: new Set() };
  return holder.__pmToasts;
}

export function toastDuration(tone: ToastTone, input: { sticky?: boolean; actions?: unknown[]; progress?: unknown }) {
  if (input.sticky || input.actions?.length || typeof input.progress === "number") return 0;
  if (tone === "error") return 0;
  return tone === "warning" ? WARNING_MS : SHORT_MS;
}

function publishToasts() {
  const store = toastStore();
  for (const fn of store.listeners) fn(store.items);
}

function stopTimer(id: number) {
  const timer = toastStore().timers.get(id);
  if (timer?.handle) clearTimeout(timer.handle);
  toastStore().timers.delete(id);
}

function expireToast(id: number) {
  const found = toastStore().items.find((item) => item.id === id);
  if (found?.key) toastStore().hidden.set(found.key, found.signature);
  removeToast(id);
}

function runTimer(id: number, timer: ToastTimer) {
  timer.since = Date.now();
  timer.handle = setTimeout(() => expireToast(id), timer.left);
}

function startTimer(item: ToastItem) {
  const holds = toastStore().timers.get(item.id)?.holds || new Set<string>();
  stopTimer(item.id);
  if (item.duration <= 0) return;
  const timer: ToastTimer = { handle: null, left: item.duration, since: Date.now(), holds };
  toastStore().timers.set(item.id, timer);
  if (holds.size === 0) runTimer(item.id, timer);
}

function removeToast(id: number) {
  const store = toastStore();
  stopTimer(id);
  const next = store.items.filter((item) => item.id !== id);
  if (next.length === store.items.length) return;
  store.items = next;
  publishToasts();
}

function sameWords(a: ToastItem, b: { tone: ToastTone; title: string; text: string }) {
  return !a.key && a.tone === b.tone && a.title === b.title && a.text === b.text;
}

function trimToasts() {
  const store = toastStore();
  while (store.items.length > TOAST_LIMIT) {
    const spare = store.items.find((item) => item.duration > 0) || store.items[0];
    stopTimer(spare.id);
    store.items = store.items.filter((item) => item !== spare);
  }
}

export function showToast(input: ToastInput): number {
  const store = toastStore();
  const key = input.key || "";
  const signature = input.signature ?? "";
  if (key && store.hidden.has(key)) {
    if (store.hidden.get(key) === signature) return 0;
    store.hidden.delete(key);
  }
  const tone = input.tone || "info";
  const words = { tone, title: input.title, text: input.text || "" };
  const known = key ? store.items.find((item) => item.key === key) : store.items.find((i) => sameWords(i, words));
  const item: ToastItem = {
    ...words,
    id: known ? known.id : ++store.serial,
    key,
    progress: typeof input.progress === "number" ? input.progress : null,
    actions: input.actions || [],
    duration: toastDuration(tone, input),
    signature,
    onDismiss: input.onDismiss || null,
  };
  const restart = !known || !key || input.fresh || known.title !== item.title || known.duration !== item.duration;
  store.items = known ? store.items.map((other) => (other === known ? item : other)) : [...store.items, item];
  trimToasts();
  if (restart) startTimer(item);
  publishToasts();
  return item.id;
}

export function closeToast(key: string) {
  const store = toastStore();
  store.hidden.delete(key);
  const found = store.items.find((item) => item.key === key);
  if (found) removeToast(found.id);
}

export function dismissToast(id: number) {
  const store = toastStore();
  const found = store.items.find((item) => item.id === id);
  if (!found) return;
  if (found.key) store.hidden.set(found.key, found.signature);
  removeToast(id);
  found.onDismiss?.();
}

export function runToastAction(id: number, actionId: string) {
  const found = toastStore().items.find((item) => item.id === id);
  const action = found?.actions.find((a) => a.id === actionId);
  if (!found || !action || action.disabled) return;
  if (!action.keepOpen) {
    if (found.key) toastStore().hidden.set(found.key, found.signature);
    removeToast(id);
  }
  action.run();
}

export function holdToast(id: number, reason: string) {
  const timer = toastStore().timers.get(id);
  if (!timer) return;
  if (timer.holds.size === 0 && timer.handle) {
    clearTimeout(timer.handle);
    timer.handle = null;
    timer.left = Math.max(1000, timer.left - (Date.now() - timer.since));
  }
  timer.holds.add(reason);
}

export function releaseToast(id: number, reason: string) {
  const timer = toastStore().timers.get(id);
  if (!timer || !timer.holds.delete(reason)) return;
  if (timer.holds.size === 0) runTimer(id, timer);
}

export function toastList(): ToastItem[] {
  return toastStore().items;
}

export function subscribeToasts(fn: (items: ToastItem[]) => void): () => void {
  toastStore().listeners.add(fn);
  fn(toastStore().items);
  return () => {
    toastStore().listeners.delete(fn);
  };
}

export function resetToasts() {
  for (const id of [...toastStore().timers.keys()]) stopTimer(id);
  toastStore().items = [];
  toastStore().hidden.clear();
  publishToasts();
}

export function say(tone: ToastTone, title: string, text = "", key = ""): number {
  if (key) toastStore().hidden.delete(key);
  return showToast({ tone, title, text, key, signature: tone + title + text, fresh: true });
}

export function toastLine(tone: ToastTone, title: string, key: string, text: string) {
  if (text) say(tone, title, text, key);
  else closeToast(key);
}

export function toastState(key: string, tone: ToastTone, title: string, text: string, actions: ToastAction[] = []) {
  if (!text) closeToast(key);
  else showToast({ key, tone, title, text, actions, signature: title + " " + text });
}
