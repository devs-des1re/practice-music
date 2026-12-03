import { createSignal, createEffect, onMount } from "@krate/runtime";
import { quit } from "@krate/app/app";
import {
  AutoCheckForUpdate,
  CancelUpdate,
  HideUpdate,
  InstallUpdate,
  OpenReleasePage,
  UpdateStream,
} from "../../../api/updates.go";
import { askConfirm } from "../../lib/modal";
import { installQuestion, updateToast, type UpdateView } from "../../lib/update-model";
import { logger } from "../../lib/logger";
import { closeToast, showToast, type ToastAction } from "../../lib/toast";

const CLOSE_DELAY_MS = 1500;

const noUpdate: UpdateView = {
  phase: "idle",
  current: "",
  latest: "",
  size: 0,
  done: 0,
  canInstall: false,
  hidden: false,
  error: "",
};

export function UpdateWatch() {
  const [updateInfo, setUpdateInfo] = createSignal<UpdateView>(noUpdate);
  const closing = { started: false };

  const updateProblem = (e: unknown) => logger.warn("update action failed", e);

  createEffect(() => {
    const next = UpdateStream();
    if (next) setUpdateInfo(next);
  });

  createEffect(() => {
    const state = updateInfo();
    const card = updateToast(state);
    if (!card.shown) {
      closeToast("update");
    } else {
      const buttons: ToastAction[] = [];
      if (card.offer)
        buttons.push({ id: "update", label: "Update", main: true, keepOpen: true, run: () => void install() });
      if (state.phase === "available")
        buttons.push({ id: "notes", label: "Release notes", keepOpen: true, run: () => openNotes() });
      if (card.busy) buttons.push({ id: "cancel", label: "Cancel", keepOpen: true, run: () => stopDownload() });
      showToast({
        key: "update",
        tone: card.tone,
        title: card.title,
        text: card.text,
        progress: card.percent,
        actions: buttons,
        sticky: card.sticky,
        signature: state.phase + " " + state.latest + " " + state.error,
        onDismiss: state.phase === "available" ? () => hideOffer() : undefined,
      });
    }
    if (state.phase !== "opened" || closing.started) return;
    closing.started = true;
    window.setTimeout(() => quit().catch(updateProblem), CLOSE_DELAY_MS);
  });

  onMount(() => {
    AutoCheckForUpdate()
      .then((state) => setUpdateInfo(state))
      .catch(updateProblem);
  });

  function openNotes() {
    OpenReleasePage().catch(updateProblem);
  }

  function stopDownload() {
    CancelUpdate().catch(updateProblem);
  }

  function hideOffer() {
    HideUpdate()
      .then((state) => setUpdateInfo(state))
      .catch(updateProblem);
  }

  async function install() {
    const yes = await askConfirm({
      title: "Update PracticeMusic",
      message: installQuestion(updateInfo()),
      confirmLabel: "Download and install",
    });
    if (yes) await InstallUpdate().catch(updateProblem);
  }

  return <span class="watch" hidden></span>;
}
