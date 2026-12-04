import type { ToastTone } from "./toast";

export interface News {
  key: string;
  tone: ToastTone;
  title: string;
  text: string;
}

export interface SplitSeen {
  finished: number;
  problem: string;
  modelProblem: string;
  notices: number;
}

export function splitNews(
  before: SplitSeen | null,
  state: {
    finished: number;
    finishedTitle: string;
    problem: string;
    modelProblem: string;
    notice: string;
    notices: number;
  },
): { seen: SplitSeen; news: News[] } {
  const seen = {
    finished: state.finished,
    problem: state.problem,
    modelProblem: state.modelProblem,
    notices: state.notices,
  };
  const news: News[] = [];
  if (before && state.finished > before.finished)
    news.push({ key: "split-done", tone: "success", title: "Instruments are ready", text: state.finishedTitle });
  if (before && state.problem && state.problem !== before.problem)
    news.push({ key: "split-failed", tone: "error", title: "Instruments", text: state.problem });
  if (before && state.notice && state.notices > before.notices)
    news.push({ key: "split-notice", tone: "warning", title: "Cloud separation", text: state.notice });
  if (state.modelProblem && state.modelProblem !== before?.modelProblem)
    news.push({ key: "split-model", tone: "error", title: "Separation model", text: state.modelProblem });
  return { seen, news };
}

export interface ImportSeen {
  running: boolean;
  total: number;
  done: number;
  current: string;
  errors: string[];
}

export function importNews(sawRunning: boolean, state: ImportSeen): News | null {
  if (state.running)
    return {
      key: "import",
      tone: "info",
      title: "Importing songs",
      text: state.done + " of " + state.total + ": " + state.current,
    };
  if (!sawRunning) return null;
  if (state.errors.length > 0)
    return { key: "import", tone: "warning", title: "Some files were not imported", text: state.errors.join("; ") };
  return { key: "import", tone: "success", title: "Import finished", text: "" };
}
