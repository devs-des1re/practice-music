export function binName(agent: string): string {
  return /windows/i.test(agent) ? "Recycle Bin" : "Trash";
}

export interface Picked {
  ids: number[];
  anchor: number;
  focus: number;
}

export function nothingPicked(): Picked {
  return { ids: [], anchor: 0, focus: 0 };
}

export function pickOne(id: number): Picked {
  return id ? { ids: [id], anchor: id, focus: id } : nothingPicked();
}

function stretch(order: number[], from: number, to: number): number[] {
  const a = order.indexOf(from);
  const b = order.indexOf(to);
  if (a < 0 || b < 0) return [to];
  return order.slice(Math.min(a, b), Math.max(a, b) + 1);
}

export function pickClick(state: Picked, order: number[], id: number, toggle: boolean, range: boolean): Picked {
  if (range && state.anchor) {
    const span = stretch(order, state.anchor, id);
    const kept = toggle ? state.ids.filter((x) => !span.includes(x)) : [];
    return { ids: kept.concat(span), anchor: state.anchor, focus: id };
  }
  if (toggle) {
    const ids = state.ids.includes(id) ? state.ids.filter((x) => x !== id) : state.ids.concat(id);
    return { ids, anchor: id, focus: ids.includes(id) ? id : (ids[ids.length - 1] ?? 0) };
  }
  return pickOne(id);
}

export function pickStep(state: Picked, order: number[], delta: number, extend: boolean): Picked {
  if (order.length === 0) return nothingPicked();
  const at = order.indexOf(state.focus);
  const to = order[at < 0 ? 0 : Math.min(order.length - 1, Math.max(0, at + delta))];
  if (!extend || !state.anchor) return pickOne(to);
  return { ids: stretch(order, state.anchor, to), anchor: state.anchor, focus: to };
}

export function pickAll(state: Picked, order: number[]): Picked {
  if (order.length === 0) return nothingPicked();
  const focus = order.includes(state.focus) ? state.focus : order[0];
  return { ids: order.slice(), anchor: order[0], focus };
}

export function pickKeep(state: Picked, order: number[]): Picked {
  const ids = state.ids.filter((x) => order.includes(x));
  if (ids.length === state.ids.length) return state;
  const focus = ids.includes(state.focus) ? state.focus : (ids[0] ?? 0);
  return { ids, anchor: ids.includes(state.anchor) ? state.anchor : focus, focus };
}

export function pickedInOrder(state: Picked, order: number[]): number[] {
  return order.filter((x) => state.ids.includes(x));
}

export function nameSongs(titles: string[]): string {
  const shown = titles.slice(0, 4);
  const rest = titles.length - shown.length;
  if (rest > 0) return shown.join(", ") + " and " + rest + " more";
  if (shown.length < 2) return shown.join("");
  return shown.slice(0, -1).join(", ") + " and " + shown[shown.length - 1];
}
