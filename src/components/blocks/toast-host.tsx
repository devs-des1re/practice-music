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
          <Icon name="lucide:info" />
        </span>
        <span data-toast-icon="success">
          <Icon name="lucide:circle-check" />
        </span>
        <span data-toast-icon="warning">
          <Icon name="lucide:triangle-alert" />
        </span>
        <span data-toast-icon="error">
          <Icon name="lucide:circle-alert" />
        </span>
        <span data-toast-icon="close">
          <Icon name="lucide:x" />
        </span>
      </div>
      <div class="goto-links" hidden>
        <Link href="/">Workspace</Link>
        <Link href="/drums">Drums</Link>
        <Link href="/latency">Latency</Link>
        <Link href="/settings">Settings</Link>
        <Link href="/packages">Packages</Link>
        <Link href="/handsfree">Hands-free</Link>
        <Link href="/trainer">Trainer</Link>
      </div>
      <ServiceWatch />
      <UpdateWatch />
      <JobWatch />
    </div>
  );
}
