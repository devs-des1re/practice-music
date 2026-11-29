import {
  dismissToast,
  holdToast,
  releaseToast,
  runToastAction,
  subscribeToasts,
  toastList,
  type ToastItem,
} from "./toast";

const LEAVE_MS = 240;

interface ToastView {
  box: HTMLElement;
  title: HTMLElement;
  text: HTMLElement;
  meter: HTMLElement;
  fill: HTMLElement;
  actions: HTMLElement;
  icon: HTMLElement;
  drawn: string;
  tone: string;
}

interface ToastScreen {
  area: HTMLElement | null;
  views: Map<number, ToastView>;
  icons: Record<string, string>;
  started: boolean;
}

function toastScreen(): ToastScreen {
  const holder = globalThis as unknown as { __pmToastScreen?: ToastScreen };
  if (!holder.__pmToastScreen) holder.__pmToastScreen = { area: null, views: new Map(), icons: {}, started: false };
  return holder.__pmToastScreen;
}

function toastArea(): HTMLElement {
  const screen = toastScreen();
  if (!screen.area) {
    screen.area = document.createElement("div");
    screen.area.className = "toasts";
    screen.area.setAttribute("role", "region");
    screen.area.setAttribute("aria-label", "Notifications");
  }
  if (!screen.area.isConnected) document.body.appendChild(screen.area);
  return screen.area;
}

function part(tag: string, name: string, parent: HTMLElement): HTMLElement {
  const el = document.createElement(tag);
  el.className = name;
  parent.appendChild(el);
  return el;
}

function makeView(item: ToastItem): ToastView {
  const box = document.createElement("div");
  box.className = "toast";
  box.dataset.state = "in";
  box.dataset.toast = String(item.id);
  const icon = part("span", "toast-icon", box);
  const body = part("div", "toast-body", box);
  const title = part("p", "toast-title", body);
  const text = part("p", "toast-text", body);
  const meter = part("div", "bar toast-meter", body);
  meter.setAttribute("role", "progressbar");
  const fill = part("div", "bar-fill", meter);
  const actions = part("div", "toast-actions", body);
  const close = part("button", "krate-button krate-button-ghost krate-button-icon krate-button-sm toast-close", box);
  close.setAttribute("type", "button");
  close.setAttribute("aria-label", "Dismiss this notification");
  close.dataset.tip = "Dismiss";
  close.innerHTML = toastScreen().icons.close || "";
  close.addEventListener("click", () => dismissToast(item.id));
  box.addEventListener("pointerenter", () => holdToast(item.id, "pointer"));
  box.addEventListener("pointerleave", () => releaseToast(item.id, "pointer"));
  box.addEventListener("focusin", () => holdToast(item.id, "focus"));
  box.addEventListener("focusout", () => releaseToast(item.id, "focus"));
  return { box, title, text, meter, fill, actions, icon, drawn: "", tone: "" };
}

function write(el: HTMLElement, value: string) {
  if (el.textContent !== value) el.textContent = value;
  el.hidden = value === "";
}

function drawActions(view: ToastView, item: ToastItem) {
  const shape = item.actions.map((a) => [a.id, a.label, a.main ? 1 : 0, a.disabled ? 1 : 0].join(":")).join("|");
  if (shape === view.drawn) return;
  view.drawn = shape;
  view.actions.replaceChildren();
  for (const action of item.actions) {
    const look = action.main ? "krate-button-primary" : "krate-button-secondary";
    const button = part("button", "krate-button krate-button-sm " + look, view.actions) as HTMLButtonElement;
    button.type = "button";
    button.textContent = action.label;
    button.disabled = !!action.disabled;
    button.addEventListener("click", () => runToastAction(item.id, action.id));
  }
  view.actions.hidden = item.actions.length === 0;
}

function drawView(view: ToastView, item: ToastItem) {
  if (view.tone !== item.tone) {
    view.tone = item.tone;
    view.box.dataset.tone = item.tone;
    view.box.setAttribute("role", item.tone === "error" ? "alert" : "status");
    view.icon.innerHTML = toastScreen().icons[item.tone] || "";
  }
  write(view.title, item.title);
  write(view.text, item.text);
  view.meter.hidden = item.progress === null;
  if (item.progress !== null) {
    const percent = Math.max(0, Math.min(100, Math.round(item.progress)));
    view.meter.setAttribute("aria-valuenow", String(percent));
    view.fill.style.width = percent + "%";
  }
  drawActions(view, item);
}

function drawToasts(items: ToastItem[]) {
  const screen = toastScreen();
  const wanted = new Set(items.map((item) => item.id));
  for (const [id, view] of screen.views) {
    if (wanted.has(id)) continue;
    screen.views.delete(id);
    view.box.dataset.state = "out";
    window.setTimeout(() => view.box.remove(), LEAVE_MS);
  }
  if (items.length === 0) return;
  const area = toastArea();
  for (const item of items) {
    let view = screen.views.get(item.id);
    const added = !view;
    if (!view) {
      view = makeView(item);
      screen.views.set(item.id, view);
    }
    drawView(view, item);
    if (!view.box.isConnected) area.appendChild(view.box);
    if (added) {
      const box = view.box;
      void box.offsetHeight;
      window.setTimeout(() => {
        if (box.dataset.state === "in") box.dataset.state = "shown";
      }, 20);
    }
  }
}

export function startToastScreen(icons: Record<string, string>) {
  const screen = toastScreen();
  Object.assign(screen.icons, icons);
  if (!screen.started) {
    screen.started = true;
    subscribeToasts(drawToasts);
    return;
  }
  drawToasts(toastList());
}
