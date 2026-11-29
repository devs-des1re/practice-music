export function goTo(path: string) {
  const link = document.querySelector('.goto-links a[href="' + path + '"]') as HTMLElement | null;
  if (link) link.click();
  else window.location.assign(path);
}
