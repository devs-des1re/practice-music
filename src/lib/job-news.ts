import type { ToastTone } from "./toast";

export interface News {
  key: string;
  tone: ToastTone;
  title: string;
  text: string;
}

export interface JobSeen {
  id: number;
  state: string;
  title: string;
  url: string;
  error: string;
}

export function downloadNews(
  before: Record<number, string> | null,
  jobs: JobSeen[],
): { states: Record<number, string>; news: News[] } {
  const states: Record<number, string> = {};
  const news: News[] = [];
  for (const job of jobs) {
    states[job.id] = job.state;
    if (!before || before[job.id] === job.state) continue;
    const name = job.title || job.url;
    if (job.state === "done")
      news.push({ key: "download-" + job.id, tone: "success", title: "Download finished", text: name });
    if (job.state === "failed")
      news.push({
        key: "download-" + job.id,
        tone: "error",
        title: "Download failed",
        text: job.error ? name + ": " + job.error : name,
      });
  }
  return { states, news };
}

export interface SplitSeen {
  finished: number;
  problem: string;
  modelProblem: string;
}

export function splitNews(
  before: SplitSeen | null,
  state: { finished: number; finishedTitle: string; problem: string; modelProblem: string },
): { seen: SplitSeen; news: News[] } {
  const seen = { finished: state.finished, problem: state.problem, modelProblem: state.modelProblem };
  const news: News[] = [];
  if (before && state.finished > before.finished)
    news.push({ key: "split-done", tone: "success", title: "Instruments are ready", text: state.finishedTitle });
  if (before && state.problem && state.problem !== before.problem)
    news.push({ key: "split-failed", tone: "error", title: "Instruments", text: state.problem });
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
