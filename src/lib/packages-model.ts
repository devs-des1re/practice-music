export interface PackageShape {
  id: string;
  name: string;
  installed: boolean;
  from: string;
  outdated: boolean;
  downloadBytes: number;
  diskBytes: number;
  downloads: string;
  warning: string;
  canInstall: boolean;
  phase: string;
  done: number;
  total: number;
}

export interface FeatureShape {
  id: string;
  name: string;
  needs: string[];
  missing: string[];
  bytes: number;
  ready: boolean;
  note: string;
}

export interface PackageCard<T extends PackageShape> {
  item: T;
  state: "ready" | "update" | "missing" | "busy";
  stateText: string;
  fromText: string;
  sizeText: string;
  installText: string;
  usedBy: string;
}

export interface FeatureRow {
  id: string;
  name: string;
  ready: boolean;
  text: string;
  install: string[];
  button: string;
}

export function sizeText(bytes: number): string {
  if (!(bytes > 0)) return "";
  const megabytes = bytes / 1_000_000;
  if (megabytes >= 1000) return (megabytes / 1000).toFixed(1) + " GB";
  return (megabytes >= 100 ? Math.round(megabytes).toString() : megabytes.toFixed(1)) + " MB";
}

const FROM: Record<string, string> = {
  app: "Installed by PracticeMusic",
  own: "Your own copy",
  system: "Found on this computer",
};

export function fromText(from: string): string {
  return FROM[from] || "Not installed";
}

const PHASES: Record<string, string> = {
  downloading: "Downloading",
  checking: "Checking",
  unpacking: "Unpacking",
  removing: "Removing",
};

export function progressText(item: PackageShape): string {
  if (!item.phase) return "";
  const word = PHASES[item.phase] || "Working";
  if (item.phase === "downloading" && item.total > 0)
    return word + " " + (sizeText(item.done) || "0 MB") + " of " + sizeText(item.total);
  if (item.phase === "unpacking" && item.total > 0) return word + " " + item.done + " of " + item.total;
  return word;
}

export function progressPercent(item: PackageShape): number {
  if (!item.phase || !(item.total > 0)) return 0;
  return Math.max(0, Math.min(100, (item.done / item.total) * 100));
}

function joinNames(names: string[]): string {
  if (names.length < 2) return names.join("");
  return names.slice(0, -1).join(", ") + " and " + names[names.length - 1];
}

export function packageCards<T extends PackageShape>(items: T[], features: FeatureShape[]): PackageCard<T>[] {
  return items.map((item) => {
    const state = item.phase ? "busy" : !item.installed ? "missing" : item.outdated ? "update" : "ready";
    const used = features.filter((f) => f.needs.includes(item.id)).map((f) => f.name);
    const size = sizeText(item.downloadBytes);
    const onDisk = sizeText(item.diskBytes);
    return {
      item,
      state,
      stateText: { ready: "Ready", update: "Update available", missing: "Not installed", busy: "Working" }[state],
      fromText: fromText(item.from),
      sizeText: [size ? size + " download" : "", onDisk ? onDisk + " on disk" : ""].filter(Boolean).join(", "),
      installText: (item.installed ? "Update" : "Install") + (size ? " (" + size + ")" : ""),
      usedBy: used.length ? joinNames(used) : "",
    };
  });
}

export function featureRows(features: FeatureShape[], items: PackageShape[]): FeatureRow[] {
  const byId = new Map(items.map((item) => [item.id, item]));
  return features.map((feature) => {
    if (feature.ready)
      return { id: feature.id, name: feature.name, ready: true, text: "Ready", install: [], button: "" };
    const missing = feature.missing.map((id) => byId.get(id)).filter(Boolean) as PackageShape[];
    const working = missing.some((item) => item.phase);
    const install = missing.filter((item) => item.canInstall && !item.phase).map((item) => item.id);
    const needs = "Needs " + joinNames(missing.map((item) => item.name));
    const text = working ? "Installing what it needs" : feature.note ? needs + ". " + feature.note : needs;
    const size = sizeText(
      missing.filter((item) => install.includes(item.id)).reduce((sum, item) => sum + item.downloadBytes, 0),
    );
    return {
      id: feature.id,
      name: feature.name,
      ready: false,
      text,
      install: working ? [] : install,
      button: install.length ? "Install what it needs" + (size ? " (" + size + ")" : "") : "",
    };
  });
}

export function installMessage(items: PackageShape[]): string {
  const lines = items.map((item) => {
    const size = sizeText(item.downloadBytes);
    return item.name + ": " + item.downloads + (size ? " (" + size + ")" : "") + ".";
  });
  const warnings = items.map((item) => item.warning).filter(Boolean);
  return ["Download these now?"].concat(lines, warnings).join(" ");
}

export function structureKey(items: PackageShape[], features: FeatureShape[]): string {
  return JSON.stringify([
    items.map((item) => ({ ...item, done: 0, total: 0, phase: item.phase ? "busy" : "" })),
    features,
  ]);
}
