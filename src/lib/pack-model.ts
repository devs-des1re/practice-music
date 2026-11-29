export interface PackShape {
  running: boolean;
  mode: string;
  done: number;
  total: number;
  title: string;
  message: string;
  error: string;
  notes: string[] | null;
}

export function packText(status: PackShape): string {
  if (status.running) {
    const verb = status.mode === "export" ? "Making the song pack" : "Opening the song pack";
    const percent = status.total > 0 ? Math.min(99, Math.floor((status.done / status.total) * 100)) : 0;
    return verb + ", " + percent + "%" + (status.title ? ": " + status.title : "");
  }
  const lead = status.error ? sentence(status.error) : status.message;
  if (!lead) return "";
  return [lead, ...(status.notes ?? [])].join(" ");
}

function sentence(text: string): string {
  const first = text.charAt(0).toUpperCase() + text.slice(1);
  return /[.!?]$/.test(first) ? first : first + ".";
}

export function packDefaultName(titles: string[]): string {
  const only = titles.length === 1 ? titles[0].replace(/[\\/:*?"<>|]+/g, " ").trim() : "";
  return (only.slice(0, 80).trim() || "Practice songs") + ".pmsong";
}
