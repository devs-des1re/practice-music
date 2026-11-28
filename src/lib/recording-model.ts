export interface TakeState {
  active: boolean;
  seconds: number;
  finish: number;
  saved: string;
  problem: string;
}

export interface TakeNote {
  text: string;
  bad: boolean;
}

export function noTake(): TakeState {
  return { active: false, seconds: 0, finish: 0, saved: "", problem: "" };
}

export function takeClock(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const rest = (total % 60).toString().padStart(2, "0");
  return hours > 0 ? hours + ":" + minutes.toString().padStart(2, "0") + ":" + rest : minutes + ":" + rest;
}

export function takeLabel(state: TakeState): string {
  return state.active ? "Stop " + takeClock(state.seconds) : "Record";
}

export function finishedNote(before: number, state: TakeState): TakeNote | null {
  if (before < 0 || state.finish <= before) return null;
  if (!state.saved) return { text: "The recording was not saved: " + (state.problem || "unknown problem"), bad: true };
  const kept = 'Saved "' + state.saved + '" to your library, tagged recording.';
  return state.problem
    ? { text: kept + " It ended early: " + state.problem + ".", bad: true }
    : { text: kept, bad: false };
}
