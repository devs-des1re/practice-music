import { createSignal, createEffect, onMount } from "@krate/runtime";
import { openFile, openFolder } from "@krate/app/dialog";
import {
  PackageStream,
  PackageList,
  PackageInstall,
  PackageInstallFrom,
  PackageCancel,
  PackageRemove,
  PackageUseOwn,
  PackageForgetOwn,
  PackageOpenSource,
} from "../../api/externals.go";
import { Topbar } from "../components/blocks/topbar";
import { ShortcutsHost } from "../components/blocks/shortcuts-dialog";
import { UpdateNotice } from "../components/blocks/update-notice";
import { ModalHost } from "../components/blocks/modal-host";
import { CrashHost } from "../components/blocks/crash-host";
import { ContextHost } from "../components/blocks/context-host";
import { TooltipHost } from "../components/ui/tooltip";
import { Panel, PanelHead, PanelBody } from "../components/ui/panel";
import { Notice } from "../components/ui/notice";
import { askConfirm } from "../lib/modal";
import { describeError } from "../lib/errors";
import { logFailure, onRefresh } from "../lib/service";
import {
  featureRows,
  installMessage,
  packageCards,
  progressPercent,
  progressText,
  sizeText,
  structureKey,
  type FeatureRow,
  type PackageCard,
} from "../lib/packages-model";
import type { PackageBoard, PackageInfo } from "../lib/types";

export default function PackagesPage() {
  const [packageList, setPackageList] = createSignal<PackageCard<PackageInfo>[]>([]);
  const [featureList, setFeatureList] = createSignal<FeatureRow[]>([]);
  const [packageError, setPackageError] = createSignal("");
  const seen = { key: "", items: [] as PackageInfo[] };

  function drawProgress() {
    for (const item of seen.items) {
      const label = document.getElementById("pkg-progress-" + item.id);
      if (label) label.textContent = progressText(item);
      const bar = document.getElementById("pkg-bar-" + item.id);
      if (bar) bar.style.width = progressPercent(item) + "%";
    }
  }

  function showBoard(board: PackageBoard) {
    if (!board || !board.items || board.items.length === 0) return;
    seen.items = board.items;
    const key = structureKey(board.items, board.features);
    if (key !== seen.key) {
      seen.key = key;
      setPackageList(packageCards(board.items, board.features));
      setFeatureList(featureRows(board.features, board.items));
    }
    requestAnimationFrame(drawProgress);
  }

  createEffect(() => {
    showBoard(PackageStream() as PackageBoard);
  });

  async function refreshPackages() {
    try {
      showBoard(await PackageList());
    } catch (e) {
      logFailure("could not list the packages", e);
      setPackageError(describeError(e));
    }
  }

  async function attemptChange(context: string, work: () => Promise<unknown>) {
    setPackageError("");
    try {
      await work();
    } catch (e) {
      logFailure(context, e);
      setPackageError(describeError(e));
    }
  }

  function itemFor(id: string): PackageInfo | undefined {
    return seen.items.find((item) => item.id === id);
  }

  async function installPackages(ids: string[]) {
    const chosen = ids.map(itemFor).filter(Boolean) as PackageInfo[];
    if (chosen.length === 0) return;
    const total = sizeText(chosen.reduce((sum, item) => sum + item.downloadBytes, 0));
    const yes = await askConfirm({
      title: chosen.length === 1 ? "Install " + chosen[0].name : "Install " + chosen.length + " packages",
      message: installMessage(chosen),
      confirmLabel: total ? "Download " + total : "Download",
    });
    if (!yes) return;
    for (const item of chosen) await attemptChange("could not install " + item.id, () => PackageInstall(item.id));
  }

  async function installFromFiles(id: string) {
    const item = itemFor(id);
    if (!item) return;
    await attemptChange("could not install from a file", async () => {
      const files = await openFile({
        title:
          item.fileCount > 1
            ? "Choose all " + item.fileCount + " downloaded files for " + item.name
            : "Choose the downloaded file for " + item.name,
        multiple: item.fileCount > 1,
      });
      if (files && files.length > 0) await PackageInstallFrom(id, files);
    });
  }

  async function useMine(id: string) {
    const item = itemFor(id);
    if (!item) return;
    await attemptChange("could not use your copy", async () => {
      const chosen = item.ownIsFolder
        ? await openFolder({ title: "Choose the folder that holds " + item.name })
        : await openFile({ title: "Choose your copy of " + item.name });
      if (chosen && chosen.length > 0) await PackageUseOwn(id, chosen[0]);
    });
  }

  async function removePackage(id: string) {
    const item = itemFor(id);
    if (!item) return;
    const yes = await askConfirm({
      title: "Remove " + item.name,
      message:
        "Remove the copy PracticeMusic installed" +
        (item.diskBytes ? ", freeing " + sizeText(item.diskBytes) : "") +
        "? You can install it again later.",
      confirmLabel: "Remove",
      danger: true,
    });
    if (yes) await attemptChange("could not remove " + id, () => PackageRemove(id));
  }

  onMount(() => {
    void refreshPackages();
    const stop = onRefresh(() => void refreshPackages());
    return stop;
  });

  return (
    <div class="screen">
      <ModalHost />
      <CrashHost />
      <ContextHost />
      <TooltipHost />
      <ShortcutsHost scope="packages" />
      <Topbar />
      <UpdateNotice />
      <div class="viewport">
        <main class="page packages-page">
          <header class="page-head">
            <h1 class="page-title">
              <Icon name="lucide:package" />
              Packages
            </h1>
            <div class="actions">
              <button class="krate-button krate-button-secondary" type="button" onClick={refreshPackages}>
                <Icon name="lucide:refresh-cw" />
                Check again
              </button>
            </div>
          </header>
          <p class="field-hint">
            Things PracticeMusic can use that are installed separately. Nothing is downloaded until you ask, and every
            download is checked against a known checksum before it is used.
          </p>
          <div showIf={!!packageError()}>
            <Notice tone="bad" text={packageError()} />
          </div>

          <Panel hue="library">
            <PanelHead title="What you can do" />
            <PanelBody>
              <div class="feature-list">
                {featureList().map((row) => (
                  <div class="feature-row" key={row.id} data-ready={row.ready ? "true" : "false"}>
                    <div class="feature-about">
                      <span class="feature-name">{row.name}</span>
                      <span class="feature-text">{row.text}</span>
                    </div>
                    {row.install.length > 0 && (
                      <button
                        class="krate-button krate-button-secondary krate-button-sm"
                        type="button"
                        onClick={() => installPackages(row.install)}
                      >
                        {row.button}
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </PanelBody>
          </Panel>

          <div class="package-grid">
            {packageList().map((card) => (
              <article class="package-card" key={card.item.id} data-state={card.state}>
                <header class="package-head">
                  <h2 class="package-name">{card.item.name}</h2>
                  <span class="package-state">{card.stateText}</span>
                </header>
                <p class="package-purpose">{card.item.purpose}</p>
                {card.item.warning && <p class="package-warning">{card.item.warning}</p>}
                <dl class="package-facts">
                  {card.usedBy && <dt>Used for</dt>}
                  {card.usedBy && <dd>{card.usedBy}</dd>}
                  <dt>Status</dt>
                  <dd>{card.item.version ? card.fromText + ", version " + card.item.version : card.fromText}</dd>
                  {card.item.location && <dt>Location</dt>}
                  {card.item.location && <dd class="package-path">{card.item.location}</dd>}
                  {card.sizeText && <dt>Size</dt>}
                  {card.sizeText && <dd>{card.sizeText}</dd>}
                  <dt>Licence</dt>
                  <dd>{card.item.licence}</dd>
                  {card.item.downloads && <dt>Download</dt>}
                  {card.item.downloads && <dd class="package-path">{card.item.downloads}</dd>}
                </dl>
                {card.item.hint && <p class="field-hint">{card.item.hint}</p>}
                {card.item.error && (
                  <p class="field-warn" role="alert">
                    {card.item.error}
                  </p>
                )}
                {card.state === "busy" && (
                  <div class="package-progress">
                    <div class="package-meter">
                      <span class="package-bar" id={"pkg-bar-" + card.item.id} />
                    </div>
                    <span class="package-progress-text" id={"pkg-progress-" + card.item.id} aria-live="polite" />
                  </div>
                )}
                <div class="package-actions">
                  {card.state === "busy" && (
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      onClick={() => attemptChange("could not cancel", () => PackageCancel(card.item.id))}
                    >
                      Cancel
                    </button>
                  )}
                  {card.item.canInstall && card.state !== "busy" && (
                    <button
                      class="krate-button krate-button-primary krate-button-sm"
                      type="button"
                      onClick={() => installPackages([card.item.id])}
                    >
                      {card.installText}
                    </button>
                  )}
                  {card.item.canFile && card.item.canInstall && card.state !== "busy" && (
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      data-tip="Use files you downloaded on another computer"
                      onClick={() => installFromFiles(card.item.id)}
                    >
                      Install from file
                    </button>
                  )}
                  {card.item.canOwn && card.item.from !== "own" && card.state !== "busy" && (
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      onClick={() => useMine(card.item.id)}
                    >
                      Use my own copy
                    </button>
                  )}
                  {card.item.from === "own" && (
                    <button
                      class="krate-button krate-button-secondary krate-button-sm"
                      type="button"
                      onClick={() => attemptChange("could not forget your copy", () => PackageForgetOwn(card.item.id))}
                    >
                      Stop using my copy
                    </button>
                  )}
                  {card.item.canRemove && card.state !== "busy" && (
                    <button
                      class="krate-button krate-button-destructive krate-button-sm"
                      type="button"
                      onClick={() => removePackage(card.item.id)}
                    >
                      Remove
                    </button>
                  )}
                  {card.item.source && (
                    <button
                      class="krate-button krate-button-ghost krate-button-sm"
                      type="button"
                      onClick={() => attemptChange("could not open the page", () => PackageOpenSource(card.item.id))}
                    >
                      Source page
                    </button>
                  )}
                </div>
              </article>
            ))}
          </div>
        </main>
      </div>
    </div>
  );
}
