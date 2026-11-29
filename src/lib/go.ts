export function goTo(path: string) {
  const link = document.querySelector('.goto-links a[href="' + path + '"]') as HTMLElement | null;
  if (link) link.click();
  else window.location.assign(path);
}

const SECTION_EVENT = "pm:settings-section";

function wanted(): { section: string } {
  const holder = globalThis as unknown as { __pmSettingsWish?: { section: string } };
  if (!holder.__pmSettingsWish) holder.__pmSettingsWish = { section: "" };
  return holder.__pmSettingsWish;
}

export function openSettings(section: string) {
  wanted().section = section;
  if (window.location.pathname.replace(/\/$/, "") === "/settings") window.dispatchEvent(new CustomEvent(SECTION_EVENT));
  else goTo("/settings");
}

export function followSettings(show: (section: string) => void): () => void {
  const take = () => {
    const section = wanted().section;
    wanted().section = "";
    if (section) show(section);
  };
  take();
  window.addEventListener(SECTION_EVENT, take);
  return () => window.removeEventListener(SECTION_EVENT, take);
}
