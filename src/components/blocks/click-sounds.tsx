import { createSignal, createEffect } from "@krate/runtime";
import { openFile } from "@krate/app/dialog";
import { ClearMetronomeSound, GetMetronome, LoadMetronomeSound } from "../../../api/session.go";
import { Panel, PanelHead, PanelBody } from "../ui/panel";
import { askConfirm } from "../../lib/modal";
import { handleError, logFailure, startAudioForUser } from "../../lib/service";
import { toastLine } from "../../lib/toast";

const CLICK_ROLES = [
  { role: "accent", label: "Accented beat" },
  { role: "normal", label: "Normal beat" },
  { role: "soft", label: "Soft beat" },
  { role: "sub", label: "Subdivision" },
];

const CLICK_PATTERNS = ["*.wav", "*.mp3", "*.flac", "*.ogg", "*.aiff", "*.aif", "*.m4a"];

interface ClickRow {
  role: string;
  label: string;
  path: string;
  file: string;
}

function clickRows(custom: Record<string, string>): ClickRow[] {
  return CLICK_ROLES.map((entry) => {
    const path = custom[entry.role] || "";
    return { ...entry, path, file: path ? path.split(/[\\/]/).pop() || path : "Built-in" };
  });
}

export function ClickSounds(props: { shown: boolean }) {
  const [clickList, setClickList] = createSignal<ClickRow[]>(clickRows({}));
  const setClickProblem = (text: string) => toastLine("error", "Metronome", "metronome-error", text);

  createEffect(() => {
    if (!props.shown) return;
    GetMetronome()
      .then((setup) => setClickList(clickRows(setup.customSounds || {})))
      .catch((e) => logFailure("could not read the metronome", e));
  });

  async function change(action: () => Promise<{ customSounds: Record<string, string> } | null>) {
    setClickProblem("");
    try {
      const setup = await action();
      if (setup) setClickList(clickRows(setup.customSounds || {}));
    } catch (e) {
      logFailure("metronome action failed", e);
      handleError(e, setClickProblem);
    }
  }

  function pickSound(role: string, label: string) {
    void change(async () => {
      const files = await openFile({
        title: role === "all" ? "Choose a click sound" : "Choose a sound for " + label.toLowerCase(),
        filters: [{ name: "Audio", patterns: CLICK_PATTERNS }],
      });
      if (!files || files.length === 0) return null;
      await startAudioForUser();
      return await LoadMetronomeSound(role, files[0]);
    });
  }

  async function restoreSound(role: string, label: string) {
    const yes = await askConfirm({
      title: label ? "Remove custom sound" : "Remove all custom sounds",
      message: label
        ? "Go back to the built-in sound for " + label.toLowerCase() + "?"
        : "Go back to the built-in sound for every beat?",
      confirmLabel: "Use built-in",
      danger: true,
    });
    if (yes) void change(() => ClearMetronomeSound(role));
  }

  return (
    <Panel>
      <PanelHead title="Your own click sounds" />
      <PanelBody>
        <p class="field-hint">
          A file here replaces the built-in sound for that beat. The built-in sound is chosen on the metronome itself.
        </p>
        <div class="sound-list">
          {clickList().map((row) => (
            <div class="sound-row" key={row.role + row.path}>
              <span class="sound-role">{row.label}</span>
              <span class="sound-file mono" title={row.path}>
                {row.file}
              </span>
              <button
                class="krate-button krate-button-secondary krate-button-icon krate-button-sm"
                type="button"
                aria-label={"Choose a file for " + row.label}
                data-tip="Choose a file"
                onClick={() => pickSound(row.role, row.label)}
              >
                <Icon name="lucide:folder-open" />
              </button>
              <button
                class="krate-button krate-button-destructive krate-button-icon krate-button-sm"
                type="button"
                aria-label={"Reset " + row.label}
                data-tip="Back to built-in"
                disabled={!row.path}
                onClick={() => restoreSound(row.role, row.label)}
              >
                <Icon name="lucide:rotate-ccw" />
              </button>
            </div>
          ))}
        </div>
        <div class="detail-actions">
          <button
            class="krate-button krate-button-secondary krate-button-sm"
            type="button"
            onClick={() => pickSound("all", "")}
          >
            <Icon name="lucide:folder-open" />
            Same sound for all
          </button>
          <button
            class="krate-button krate-button-destructive krate-button-sm"
            type="button"
            onClick={() => restoreSound("all", "")}
          >
            <Icon name="lucide:rotate-ccw" />
            Reset all sounds
          </button>
        </div>
      </PanelBody>
    </Panel>
  );
}
