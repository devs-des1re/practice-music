import { createEffect } from "@krate/runtime";
import { DownloadList } from "../../../api/downloads.go";
import { ImportState } from "../../../api/library.go";
import { InstrumentStream } from "../../../api/instruments.go";
import { CancelSongPack, DismissSongPack, PackStream } from "../../../api/packs.go";
import { downloadNews, importNews, splitNews, type SplitSeen } from "../../lib/job-news";
import { packText } from "../../lib/pack-model";
import { say, showToast, closeToast } from "../../lib/toast";
import { logger } from "../../lib/logger";

interface JobMemory {
  downloads: Record<number, string> | null;
  split: SplitSeen | null;
  importing: boolean;
}

function jobMemory(): JobMemory {
  const holder = globalThis as unknown as { __pmJobs?: JobMemory };
  if (!holder.__pmJobs) holder.__pmJobs = { downloads: null, split: null, importing: false };
  return holder.__pmJobs;
}

export function JobWatch() {
  const packProblem = (e: unknown) => logger.warn("song pack action failed", e);

  createEffect(() => {
    const list = DownloadList();
    if (!list) return;
    const found = downloadNews(jobMemory().downloads, list);
    jobMemory().downloads = found.states;
    for (const item of found.news) say(item.tone, item.title, item.text, item.key);
  });

  createEffect(() => {
    const state = InstrumentStream();
    if (!state) return;
    const found = splitNews(jobMemory().split, state);
    jobMemory().split = found.seen;
    for (const item of found.news) say(item.tone, item.title, item.text, item.key);
  });

  createEffect(() => {
    const state = ImportState();
    if (!state) return;
    const item = importNews(jobMemory().importing, { ...state, errors: state.errors || [] });
    if (state.running) jobMemory().importing = true;
    if (!item) return;
    const percent = state.running && state.total > 0 ? (state.done / state.total) * 100 : null;
    showToast({ ...item, progress: percent, signature: state.running ? "running" : item.title + " " + item.text });
  });

  createEffect(() => {
    const status = PackStream();
    if (!status) return;
    const words = packText(status);
    if (!words) {
      closeToast("pack");
      return;
    }
    const percent = status.running && status.total > 0 ? (status.done / status.total) * 100 : null;
    let tone: "info" | "success" | "warning" | "error" = status.running ? "info" : "success";
    if (status.error) tone = "error";
    else if (!status.running && status.notes && status.notes.length > 0) tone = "warning";
    showToast({
      key: "pack",
      tone,
      title: "Song pack",
      text: words,
      progress: percent,
      actions: status.running ? [{ id: "cancel", label: "Cancel", keepOpen: true, run: () => stopPack() }] : [],
      signature: status.running ? "running" : words,
      onDismiss: status.running ? undefined : () => forgetPack(),
    });
  });

  function stopPack() {
    CancelSongPack().catch(packProblem);
  }

  function forgetPack() {
    DismissSongPack().catch(packProblem);
  }

  return <span class="watch" hidden></span>;
}
