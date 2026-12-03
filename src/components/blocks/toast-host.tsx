import { onMount } from "@krate/runtime";
import { ServiceWatch } from "./service-watch";
import { UpdateWatch } from "./update-watch";
import { JobWatch } from "./job-watch";
import { startToastScreen } from "../../lib/toast-dom";

export function ToastHost() {
  onMount(() => {
    const icons: Record<string, string> = {};
    for (const el of document.querySelectorAll<HTMLElement>("[data-toast-icon]"))
      icons[el.dataset.toastIcon || ""] = el.innerHTML;
    startToastScreen(icons);
  });

  return (
    <div class="app-hosts">
      <div hidden>
        <span data-toast-icon="info">
          <Icon name="info" />
        </span>
        <span data-toast-icon="success">
          <Icon name="circle-check" />
        </span>
        <span data-toast-icon="warning">
          <Icon name="triangle-alert" />
        </span>
        <span data-toast-icon="error">
          <Icon name="circle-alert" />
        </span>
        <span data-toast-icon="close">
          <Icon name="x" />
        </span>
      </div>
      <div class="goto-links" hidden>
        <Link href="/">Workspace</Link>
        <Link href="/settings">Settings</Link>
        <Link href="/handsfree">Hands-free</Link>
        <Link href="/trainer">Trainer</Link>
      </div>
      <ServiceWatch />
      <UpdateWatch />
      <JobWatch />
    </div>
  );
}
