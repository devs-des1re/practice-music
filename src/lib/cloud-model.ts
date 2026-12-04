export function dollars(amount: number): string {
  if (amount > 0 && amount < 0.01) return "under $0.01";
  return "$" + amount.toFixed(2);
}

function aboutDollars(amount: number): string {
  return amount > 0 && amount < 0.01 ? dollars(amount) : "about " + dollars(amount);
}

function aboutTime(seconds: number): string {
  if (seconds < 90) return "about " + Math.max(5, Math.round(seconds / 5) * 5) + " seconds";
  return "about " + Math.round(seconds / 60) + " minutes";
}

export interface CloudEstimate {
  known: boolean;
  seconds: number;
  gpu: string;
  cost: number;
}

export function cloudEstimateText(estimate: CloudEstimate): string {
  const price = "cost " + aboutDollars(estimate.cost) + " on a Modal " + estimate.gpu + ".";
  return estimate.known
    ? "It should take " + aboutTime(estimate.seconds) + " in the cloud and " + price
    : "Uses the cloud. This kind of split has not been timed there yet. It should " + price;
}

export interface CloudGPU {
  name: string;
  perMinute: number;
}

export interface CloudView {
  enabled: boolean;
  gpu: string;
  gpus: CloudGPU[];
  limit: number;
  hasToken: boolean;
  keyStorage: string;
  month: string;
  spent: number;
  songs: number;
  perMinute: number;
  pricesChecked: string;
  running: boolean;
}

const GPU_NAMES: Record<string, string> = {
  "A100-40GB": "A100 40 GB",
  "A100-80GB": "A100 80 GB",
  "RTX-PRO-6000": "RTX PRO 6000",
};

export function gpuChoices(gpus: CloudGPU[]): { value: string; label: string }[] {
  const list = gpus.length > 0 ? gpus : [{ name: "T4", perMinute: 0 }];
  return list.map((gpu) => ({
    value: gpu.name,
    label:
      (GPU_NAMES[gpu.name] || gpu.name) +
      (gpu.perMinute > 0 ? ", $" + gpu.perMinute.toFixed(3) + " a minute" : "") +
      (gpu.name === "T4" ? ", cheapest" : ""),
  }));
}

export interface CloudDraft {
  enabled: boolean;
  gpu: string;
  limit: string;
}

export interface CloudInput {
  enabled: boolean;
  gpu: string;
  limit: number;
  tokenId: string;
  tokenSecret: string;
  removeToken: boolean;
}

export function cloudDraft(view: CloudView | null): CloudDraft {
  if (!view) return { enabled: false, gpu: "T4", limit: "5" };
  return { enabled: view.enabled, gpu: view.gpu, limit: String(view.limit) };
}

export function parseLimit(text: string): number {
  const value = Number(String(text).trim() || "0");
  return Number.isFinite(value) ? value : -1;
}

export function cloudInput(draft: CloudDraft, tokenId: string, tokenSecret: string, removeToken: boolean): CloudInput {
  return {
    enabled: draft.enabled && !removeToken,
    gpu: draft.gpu,
    limit: parseLimit(draft.limit),
    tokenId: removeToken ? "" : tokenId.trim(),
    tokenSecret: removeToken ? "" : tokenSecret.trim(),
    removeToken,
  };
}

export function limitText(text: string): string {
  const limit = parseLimit(text);
  if (limit === 0) return "0 means no limit. Modal's own spending limit still applies.";
  if (limit > 0)
    return "Once this month's spending reaches " + dollars(limit) + ", songs are split on this computer instead.";
  return "Enter a number of dollars from 0 to 1000.";
}

export interface CloudSpend {
  spent: string;
  songs: string;
  perMinute: string;
  limit: string;
  note: string;
}

export function cloudSpendText(view: CloudView | null): CloudSpend {
  if (!view) return { spent: "-", songs: "-", perMinute: "-", limit: "-", note: "" };
  const running = view.running ? " A cloud graphics card is running now and is counted as it goes." : "";
  return {
    spent: dollars(view.spent),
    songs: String(view.songs),
    perMinute: "$" + view.perMinute.toFixed(3),
    limit: view.limit > 0 ? dollars(view.limit) : "None",
    note:
      "Worked out on this computer from Modal's prices on " +
      view.pricesChecked +
      ". Modal's own bill is the final word." +
      running,
  };
}
