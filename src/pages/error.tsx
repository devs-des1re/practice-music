import { onMount } from "@krate/runtime";
import { CrashHost } from "../components/blocks/crash-host";
import { ToastHost } from "../components/blocks/toast-host";
import { logFailure } from "../lib/service";

export default function PageError(props: { error?: Error; reset?: () => void }) {
  onMount(() => {
    const reason = props.error?.message ? props.error : new Error("the page could not be shown");
    logFailure("a page failed", reason);
  });

  return (
    <section class="page-error">
      <h1>Something went wrong</h1>
      <p>This screen could not be shown. Your songs and settings are safe.</p>
      <div class="page-error-actions">
        <button class="krate-button krate-button-primary" type="button" onClick={() => props.reset?.()}>
          <Icon name="lucide:rotate-ccw" />
          Try again
        </button>
        <a class="krate-button krate-button-secondary" href="/">
          <Icon name="lucide:arrow-left" />
          Back to the workspace
        </a>
      </div>
      <CrashHost />
      <ToastHost />
    </section>
  );
}
