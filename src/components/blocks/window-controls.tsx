import { createSignal, onMount, onCleanup } from "@krate/runtime";
import { app } from "@krate/app";
import { main } from "@krate/app/window";
import { logger } from "../../lib/logger";

export function WindowControls() {
  const [native, setNative] = createSignal(false);
  const [maximized, setMaximized] = createSignal(false);

  const refresh = () => {
    main()
      .state()
      .then((state) => setMaximized(state.maximized))
      .catch((e) => logger.warn("window state was not read", e));
  };
  const minimize = () => {
    main()
      .minimize()
      .catch((e) => logger.warn("window was not minimised", e));
  };
  const toggle = () => {
    const work = maximized() ? main().restore() : main().maximize();
    work.then(refresh).catch((e) => logger.warn("window size was not changed", e));
  };
  const close = () => {
    main()
      .close()
      .catch((e) => logger.warn("window was not closed", e));
  };

  onMount(() => {
    if (!app.native) return;
    setNative(true);
    refresh();
    window.addEventListener("resize", refresh);
    onCleanup(() => window.removeEventListener("resize", refresh));
  });

  return (
    <div
      class="window-controls"
      data-native={native() ? "true" : "false"}
      data-maximized={maximized() ? "true" : "false"}
    >
      <button
        class="krate-button krate-button-ghost krate-button-icon"
        type="button"
        aria-label="Minimise"
        data-tip="Minimise"
        onClick={minimize}
      >
        <Icon name="lucide:minus" />
      </button>
      <button
        class="krate-button krate-button-ghost krate-button-icon"
        type="button"
        aria-label="Maximise or restore"
        data-tip="Maximise or restore"
        onClick={toggle}
      >
        <span class="window-maximise">
          <Icon name="lucide:square" />
        </span>
        <span class="window-restore">
          <Icon name="lucide:copy" />
        </span>
      </button>
      <button
        class="krate-button krate-button-ghost krate-button-icon window-close"
        type="button"
        aria-label="Close"
        data-tip="Close"
        onClick={close}
      >
        <Icon name="lucide:x" />
      </button>
    </div>
  );
}
