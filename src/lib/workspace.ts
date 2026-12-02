export type PanelKey = "library" | "mixer";

export type PanelSet = Record<PanelKey, boolean>;

export const defaultPanels: PanelSet = {
  library: true,
  mixer: true,
};

const KEY = "pm.workspace.panels";

export function loadPanels(): PanelSet {
  try {
    const raw = localStorage.getItem(KEY);
    if (!raw) return { ...defaultPanels };
    const parsed = JSON.parse(raw) as Partial<PanelSet>;
    return {
      library: typeof parsed.library === "boolean" ? parsed.library : defaultPanels.library,
      mixer: typeof parsed.mixer === "boolean" ? parsed.mixer : defaultPanels.mixer,
    };
  } catch {
    return { ...defaultPanels };
  }
}

export function savePanels(panels: PanelSet) {
  try {
    localStorage.setItem(KEY, JSON.stringify(panels));
  } catch {
    return;
  }
}

export function lowerCount(panels: PanelSet): number {
  return (Object.keys(panels) as PanelKey[]).filter((k) => panels[k]).length;
}

export function panelShown(name: string): boolean {
  const el = document.querySelector('[data-tile="' + name + '"]');
  return !!el && el.getClientRects().length > 0;
}
