import { createSignal, createEffect } from "@krate/runtime";
import { Menu, type MenuItem } from "../ui/menu";
import { commandKeys } from "../../lib/keymap";
import { RecordButton } from "./record-button";
import { HandsFreeStatus } from "./handsfree-host";
import { WindowControls } from "./window-controls";
import type { PanelKey, PanelSet } from "../../lib/workspace";

export interface TopbarProps {
  panels?: PanelSet;
  onToggle?: (key: PanelKey) => void;
  onPreset?: (name: string) => void;
  onReset?: () => void;
}

export function Topbar(props: TopbarProps) {
  const [menu, setMenu] = createSignal(false);
  const [layoutOpen, setLayoutOpen] = createSignal(false);
  const [layoutItems, setLayoutItems] = createSignal<MenuItem[]>([]);
  const [layoutX, setLayoutX] = createSignal(0);
  const [layoutY, setLayoutY] = createSignal(0);

  const toggle = (key: PanelKey) => {
    if (props.onToggle) props.onToggle(key);
  };
  const preset = (name: string) => {
    if (props.onPreset) props.onPreset(name);
  };
  const reset = () => {
    if (props.onReset) props.onReset();
  };
  createEffect(() => {
    const shown = props.panels;
    setLayoutItems([
      {
        label: "Library",
        keys: commandKeys("workspace.library"),
        checked: !!shown?.library,
        onSelect: () => toggle("library"),
      },
      {
        label: "Mixer",
        keys: commandKeys("workspace.mixer"),
        checked: !!shown?.mixer,
        onSelect: () => toggle("mixer"),
      },
      { label: "", separator: true },
      { label: "Practice layout", checked: false, onSelect: () => preset("practice") },
      { label: "Mixing layout", checked: false, onSelect: () => preset("mixing") },
      { label: "", separator: true },
      { label: "Reset panels", checked: false, onSelect: reset },
    ]);
  });
  const shortcuts = () => {
    window.dispatchEvent(new CustomEvent("pm:help"));
  };
  const openLayout = (e: MouseEvent) => {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    setLayoutX(r.left);
    setLayoutY(r.bottom + 2);
    setLayoutOpen(!layoutOpen());
    setMenu(false);
  };

  return (
    <header class="topbar" data-menu={menu() ? "open" : "closed"}>
      <div class="brand">
        <img class="brand-logo" src="/logo.svg" alt="" width="26" height="26" />
        <span class="brand-name">PracticeMusic</span>
      </div>

      <div class="topbar-menu">
        <Link class="krate-button krate-button-secondary krate-button-sm back-link" href="/" showIf={!props.panels}>
          <Icon name="lucide:arrow-left" />
          Workspace
        </Link>

        <div class="topbar-spacer" />

        <div class="topbar-tools">
          <HandsFreeStatus />
          <Link
            class="krate-button krate-button-ghost krate-button-sm"
            href="/trainer"
            data-tip="Drum trainer"
            data-command="app.trainer"
          >
            <Icon name="lucide:target" />
            Trainer
          </Link>
          <button
            class="krate-button krate-button-ghost krate-button-sm layout-button"
            type="button"
            aria-haspopup="menu"
            data-menu-for="layout-menu"
            showIf={!!props.panels}
            data-tip="Show or hide the library and mixer, or change the layout"
            onClick={openLayout}
          >
            <Icon name="lucide:layout-template" />
            <span>Layout</span>
            <span class="layout-chevron">
              <Icon name="lucide:chevron-down" />
            </span>
          </button>
          <button
            class="krate-button krate-button-ghost krate-button-icon"
            type="button"
            aria-label="Keyboard shortcuts"
            data-tip="Keyboard shortcuts"
            data-command="app.help"
            onClick={shortcuts}
          >
            <Icon name="lucide:keyboard" />
            <span class="menu-name">Keyboard shortcuts</span>
          </button>
          <Link
            class="krate-button krate-button-ghost krate-button-icon"
            href="/settings"
            aria-label="Settings"
            data-tip="Settings"
            data-command="app.settings"
          >
            <Icon name="lucide:settings" />
            <span class="menu-name">Settings</span>
          </Link>
        </div>
      </div>

      <RecordButton />
      <button
        class="krate-button krate-button-ghost krate-button-icon menu-toggle"
        type="button"
        aria-label="Menu"
        aria-expanded={menu() ? "true" : "false"}
        data-tip="Show or hide the menu"
        onClick={() => setMenu(!menu())}
      >
        <Icon name="lucide:menu" />
      </button>
      <WindowControls />

      <Menu
        id="layout-menu"
        open={layoutOpen()}
        x={layoutX()}
        y={layoutY()}
        onClose={() => setLayoutOpen(false)}
        items={layoutItems()}
      />
    </header>
  );
}
