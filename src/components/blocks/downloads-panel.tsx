import { createSignal, createEffect, createMemo, onMount, onCleanup } from "@krate/runtime";
import { pressedCommand } from "../../lib/keymap";
import { panelShown } from "../../lib/workspace";
import {
  EnqueueDownload,
  CancelDownload,
  RetryDownload,
  RemoveDownload,
  ClearDownloads,
  CheckTools,
  InstallYtDlp,
  ToolStatus,
  DownloadList,
  ToolsInfo,
} from "../../../api/downloads.go";
import { FoldButton } from "../ui/fold-button";
import { Notice } from "../ui/notice";
import { StatusDot } from "../ui/status-dot";
import { jobTone } from "../../lib/format";
import { askConfirm, askForm } from "../../lib/modal";
import { currentPrefs } from "../../lib/prefs";
import { DOWNLOAD_CHOICES, downloadDefault } from "../../lib/prefs-model";
import { handleError, logFailure } from "../../lib/service";
import type { Job, ToolsState } from "../../lib/types";

const CHOICE_KEY = "pm.download.choice";

const emptyTools: ToolsState = {
  ytDlp: {
    source: "missing",
    path: "",
    version: "",
    latest: "",
    updateAvailable: false,
    busy: "",
    error: "",
    checkedAt: 0,
  },
  ffmpeg: "",
  ffprobe: "",
  deno: "",
  libraryDir: "",
};

export function DownloadsPanel() {
  const [jobs, setJobs] = createSignal<Job[]>([]);
  const [tools, setTools] = createSignal<ToolsState>(emptyTools);
  const [error, setError] = createSignal("");
  const [info, setInfo] = createSignal("");

  createEffect(() => {
    const next = DownloadList();
    if (next) setJobs(next);
  });
  createEffect(() => {
    const next = ToolsInfo();
    if (next) setTools(next);
  });

  onMount(() => {
    ToolStatus()
      .then((st) => setTools(st))
      .catch((e) => logFailure("tool status failed", e));
    const onKey = (e: KeyboardEvent) => {
      if (!panelShown("downloads")) return;
      const hit = pressedCommand(e, "workspace", "downloads");
      if (!hit) return;
      if (hit.id === "downloads.new") void add();
      else if (hit.id === "downloads.clear" && jobs().length > 0) void clearFinished();
      else if (hit.id === "downloads.check" && !tools().ytDlp.busy) void guard(() => CheckTools());
    };
    window.addEventListener("keydown", onKey);
    onCleanup(() => window.removeEventListener("keydown", onKey));
  });

  async function guard(action: () => Promise<unknown>) {
    setError("");
    try {
      await action();
    } catch (e) {
      logFailure("download action failed", e);
      handleError(e, setError);
    }
  }

  async function add() {
    const preferred = downloadDefault(currentPrefs().downloadChoice, localStorage.getItem(CHOICE_KEY));
    const values = await askForm({
      title: "New download",
      confirmLabel: "Download",
      fields: [
        { key: "url", label: "Link", type: "url", placeholder: "Paste a link", required: true },
        { key: "choice", label: "Format and quality", type: "select", options: DOWNLOAD_CHOICES, value: preferred },
      ],
    });
    if (!values) return;
    const [format, quality] = values.choice.split(":");
    await guard(async () => {
      await EnqueueDownload(values.url, format, quality);
      localStorage.setItem(CHOICE_KEY, values.choice);
      setInfo("Added to the queue.");
    });
  }

  async function clearFinished() {
    const yes = await askConfirm({
      title: "Clear finished downloads",
      message: "Remove every finished download from this list? Saved files stay in your library.",
      confirmLabel: "Clear list",
      danger: true,
    });
    if (yes) await guard(() => ClearDownloads());
  }

  async function cancelJob(job: Job) {
    const yes = await askConfirm({
      title: "Cancel download",
      message: "Stop downloading " + (job.title || job.url) + "?",
      confirmLabel: "Stop download",
      danger: true,
    });
    if (yes) await guard(() => CancelDownload(job.id));
  }

  async function removeJob(job: Job) {
    const yes = await askConfirm({
      title: "Remove download",
      message: "Remove " + (job.title || job.url) + " from this list?",
      confirmLabel: "Remove",
      danger: true,
    });
    if (yes) await guard(() => RemoveDownload(job.id));
  }

  const ytVersion = createMemo(() => tools().ytDlp.version || "-");
  const ytLatest = createMemo(() => tools().ytDlp.latest || "-");
  const ytSource = createMemo(() =>
    tools().ytDlp.source === "managed"
      ? "Managed by PracticeMusic"
      : tools().ytDlp.source === "path"
        ? "Found on PATH"
        : tools().ytDlp.source === "own"
          ? "Your own copy"
          : "Not installed",
  );
  const ffmpegText = createMemo(() => tools().ffmpeg || "Not found");
  const libDir = createMemo(() => tools().libraryDir || "No library folder set");
  const ytBusy = createMemo(() => tools().ytDlp.busy || "");
  const ytError = createMemo(() => tools().ytDlp.error || "");
  const installLabel = createMemo(() => (tools().ytDlp.source === "managed" ? "Update yt-dlp" : "Install yt-dlp"));

  return (
    <section class="panel ws-panel" data-panel="downloads" aria-label="Downloads">
      <header class="panel-head" data-drag="true">
        <h2 class="panel-title">
          <Icon name="lucide:download" />
          Downloads
        </h2>
        <div class="panel-tools">
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            disabled={jobs().length === 0}
            data-tip="Remove finished downloads from the list"
            data-command="downloads.clear"
            onClick={clearFinished}
          >
            <Icon name="lucide:list-x" />
            Clear finished
          </button>
          <button
            class="krate-button krate-button-primary krate-button-sm"
            type="button"
            data-tip="Download from a link"
            data-command="downloads.new"
            onClick={add}
          >
            <Icon name="lucide:plus" />
            New download
          </button>
          <FoldButton />
        </div>
      </header>

      <div class="panel-notices">
        <div showIf={!!error()}>
          <Notice tone="bad" text={error()} />
        </div>
        <div showIf={!!info() && !error()}>
          <Notice tone="ok" text={info()} />
        </div>
        <div showIf={tools().ytDlp.source === "missing"}>
          <Notice
            tone="warn"
            title="yt-dlp is not installed"
            text="Install it below. The release is checked against its SHA-256 before use."
          />
        </div>
        <div showIf={!tools().ffmpeg}>
          <Notice tone="warn" title="ffmpeg was not found" text="MP3 conversion and video merging need ffmpeg." />
        </div>
        <div showIf={!!tools().ffmpeg && !tools().deno}>
          <Notice
            tone="warn"
            title="Deno is not installed"
            text="YouTube needs it before yt-dlp can download. Some YouTube downloads may fail without it."
          />
        </div>
        <div class="detail-actions" showIf={!tools().ffmpeg || !tools().deno}>
          <Link class="krate-button krate-button-secondary krate-button-sm" href="/packages">
            <Icon name="lucide:package" />
            Open Packages
          </Link>
        </div>
      </div>

      <div class="dl-body">
        <div class="dl-queue">
          <div class="empty-state" showIf={jobs().length === 0}>
            <span class="empty-icon">
              <Icon name="lucide:download" />
            </span>
            <span>No downloads yet</span>
          </div>
          {jobs().map((j) => (
            <div class="job-row" key={j.id}>
              <div class="job-main">
                <div class="job-line">
                  <StatusDot tone={jobTone(j.state)} label={j.state} />
                  <span class="job-title">{j.title || j.url}</span>
                  <span class="tag">{j.format + " " + j.quality}</span>
                </div>
                <div class="bar">
                  <div class="bar-fill" data-state={j.state} style={"width:" + Math.round(j.percent) + "%"} />
                </div>
                <span class="job-info">
                  {j.state === "failed"
                    ? j.error
                    : j.state === "running"
                      ? Math.round(j.percent) + "%  " + j.speed + "  " + (j.eta ? "ETA " + j.eta : "")
                      : j.state === "done"
                        ? "Saved to the library"
                        : j.state}
                </span>
              </div>
              <div class="detail-actions">
                {(j.state === "queued" || j.state === "running") && (
                  <button
                    class="krate-button krate-button-secondary krate-button-sm"
                    type="button"
                    onClick={() => cancelJob(j)}
                  >
                    Cancel
                  </button>
                )}
                {(j.state === "failed" || j.state === "cancelled") && (
                  <button
                    class="krate-button krate-button-secondary krate-button-sm"
                    type="button"
                    onClick={() => guard(() => RetryDownload(j.id))}
                  >
                    <Icon name="lucide:rotate-cw" />
                    Retry
                  </button>
                )}
                {(j.state === "done" || j.state === "failed" || j.state === "cancelled") && (
                  <button
                    class="krate-button krate-button-ghost krate-button-icon krate-button-sm"
                    type="button"
                    aria-label="Remove from the list"
                    data-tip="Remove from the list"
                    onClick={() => removeJob(j)}
                  >
                    <Icon name="lucide:x" />
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>

        <aside class="dl-tools" aria-label="Download tools">
          <span class="setup-title">Tools</span>
          <div class="kv">
            <span class="kv-key">yt-dlp</span>
            <span class="kv-value mono">{ytVersion()}</span>
            <span class="kv-key">Latest</span>
            <span class="kv-value mono">{ytLatest()}</span>
            <span class="kv-key">Source</span>
            <span class="kv-value">{ytSource()}</span>
            <span class="kv-key">ffmpeg</span>
            <span class="kv-value mono" title={ffmpegText()}>
              {ffmpegText()}
            </span>
            <span class="kv-key">Saves to</span>
            <span class="kv-value mono" title={libDir()}>
              {libDir()}
            </span>
          </div>
          <div showIf={!!ytError()}>
            <Notice tone="bad" title="yt-dlp" text={ytError()} />
          </div>
          <div class="detail-actions">
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              disabled={!!ytBusy() || (tools().ytDlp.source === "managed" && !tools().ytDlp.updateAvailable)}
              onClick={() => guard(() => InstallYtDlp())}
            >
              <Icon name="lucide:package" />
              {ytBusy() === "installing" ? "Installing" : installLabel()}
            </button>
            <button
              class="krate-button krate-button-secondary krate-button-sm"
              type="button"
              disabled={!!ytBusy()}
              onClick={() => guard(() => CheckTools())}
            >
              <Icon name="lucide:refresh-cw" />
              {ytBusy() === "checking" ? "Checking" : "Check version"}
            </button>
          </div>
          <p class="field-hint" showIf={tools().ytDlp.source === "path"}>
            This copy comes from your PATH, so it is not updated here.
          </p>
        </aside>
      </div>
    </section>
  );
}
