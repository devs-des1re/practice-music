import { createSignal } from "@krate/runtime";
import { Menu } from "../ui/menu";
import { RecordButton } from "./record-button";
import { HandsFreeStatus } from "./handsfree-host";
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
  const [layoutX, setLayoutX] = createSignal(0);
  const [layoutY, setLayoutY] = createSignal(0);

  const toggle = (key: PanelKey) => {
    if (props.onToggle) props.onToggle(key);
    setMenu(false);
  };
  const preset = (name: string) => {
    if (props.onPreset) props.onPreset(name);
  };
  const reset = () => {
    if (props.onReset) props.onReset();
  };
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
      <Link class="brand" href="/">
        <img class="brand-logo" src="/logo.svg" alt="" width="34" height="34" />
        <span class="brand-name">PracticeMusic</span>
      </Link>

      <nav class="nav-tabs" aria-label="Panels" showIf={!!props.panels}>
        <button
          class="tab"
          type="button"
          aria-pressed={props.panels && props.panels.library ? "true" : "false"}
          data-tip="Show or hide the library"
          data-command="workspace.library"
          onClick={() => toggle("library")}
        >
          <Icon name="lucide:library-big" />
          <span>Library</span>
        </button>
        <button
          class="tab"
          type="button"
          aria-pressed={props.panels && props.panels.mixer ? "true" : "false"}
          data-tip="Show or hide the mixer"
          data-command="workspace.mixer"
          onClick={() => toggle("mixer")}
        >
          <Icon name="lucide:sliders-vertical" />
          <span>Mixer</span>
        </button>
        <button
          class="tab"
          type="button"
          aria-pressed={props.panels && props.panels.downloads ? "true" : "false"}
          data-tip="Show or hide downloads"
          data-command="workspace.downloads"
          onClick={() => toggle("downloads")}
        >
          <Icon name="lucide:download" />
          <span>Downloads</span>
        </button>
        <button
          class="tab"
          type="button"
          aria-pressed={props.panels && props.panels.browser ? "true" : "false"}
          data-tip="Show or hide the browser"
          data-command="workspace.browser"
          onClick={() => toggle("browser")}
        >
          <Icon name="lucide:globe" />
          <span>Browser</span>
        </button>
      </nav>

      <Link class="krate-button krate-button-secondary krate-button-sm back-link" href="/" showIf={!props.panels}>
        <Icon name="lucide:arrow-left" />
        Workspace
      </Link>

      <div class="topbar-spacer" />

      <div class="topbar-tools">
        <RecordButton />
        <HandsFreeStatus />
        <Link
          class="krate-button krate-button-ghost krate-button-icon rules-link"
          href="/handsfree"
          aria-label="Hands-free rules"
          data-tip="Hands-free rules"
          data-command="app.handsfree"
        >
          <Icon name="lucide:workflow" />
        </Link>
        <Link
          class="krate-button krate-button-ghost krate-button-icon rules-link"
          href="/trainer"
          aria-label="Drum trainer"
          data-tip="Drum trainer"
          data-command="app.trainer"
        >
          <Icon name="lucide:target" />
        </Link>
        <button
          class="krate-button krate-button-ghost krate-button-sm layout-button"
          type="button"
          aria-haspopup="menu"
          aria-label="Layout"
          showIf={!!props.panels}
          data-tip="Workspace layouts"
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
        </button>
        <Link
          class="krate-button krate-button-ghost krate-button-sm drum-link"
          href="/drums"
          aria-label="MIDI drums"
          data-tip="MIDI drums and kit settings"
          data-command="app.drums"
        >
          <Icon name="lucide:drum" />
          <span>Drums</span>
        </Link>
        <Link
          class="krate-button krate-button-ghost krate-button-icon"
          href="/latency"
          aria-label="Latency"
          data-tip="Latency tools"
          data-command="app.latency"
        >
          <Icon name="lucide:gauge" />
        </Link>
        <Link
          class="krate-button krate-button-ghost krate-button-icon"
          href="/packages"
          aria-label="Packages"
          data-tip="Packages installed separately"
          data-command="app.packages"
        >
          <Icon name="lucide:package" />
        </Link>
        <Link
          class="krate-button krate-button-ghost krate-button-icon"
          href="/settings"
          aria-label="Settings"
          data-tip="Settings"
          data-command="app.settings"
        >
          <Icon name="lucide:settings" />
        </Link>
        <button
          class="krate-button krate-button-ghost krate-button-icon menu-toggle"
          type="button"
          aria-label="Menu"
          data-tip="Show or hide the menu"
          showIf={!!props.panels}
          onClick={() => setMenu(!menu())}
        >
          <Icon name="lucide:menu" />
        </button>
      </div>

      <Menu
        id="layout-menu"
        open={layoutOpen()}
        x={layoutX()}
        y={layoutY()}
        onClose={() => setLayoutOpen(false)}
        items={[
          { label: "Practice layout", onSelect: () => preset("practice") },
          { label: "Mixing layout", onSelect: () => preset("mixing") },
          { label: "", separator: true },
          { label: "Reset panels", onSelect: reset },
        ]}
      />
    </header>
  );
}
