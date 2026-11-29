import { scopeOptions, type BlockDefinition, type CatalogShape } from "./rule-blocks";

const SCRIPTS = ["/vendor/blockly/blockly_compressed.js", "/vendor/blockly/msg/en.js"];

const BLOCK_STYLES = [
  "pm_rule",
  "pm_trigger",
  "pm_step",
  "pm_hit",
  "pm_action",
  "pm_control",
  "pm_logic",
  "pm_value",
  "pm_read",
];

interface SetupShared {
  loading: Promise<BlocklyApi> | null;
  renderer: boolean;
}

function setupShared(): SetupShared {
  const holder = globalThis as unknown as { __pmBlockly?: SetupShared };
  if (!holder.__pmBlockly) holder.__pmBlockly = { loading: null, renderer: false };
  return holder.__pmBlockly;
}

function addScript(src: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const tag = document.createElement("script");
    tag.src = src;
    tag.async = false;
    tag.onload = () => resolve();
    tag.onerror = () => reject(new Error("could not load " + src));
    document.head.appendChild(tag);
  });
}

export function loadBlockly(): Promise<BlocklyApi> {
  const shared = setupShared();
  if (!shared.loading) {
    shared.loading = (async () => {
      for (const src of SCRIPTS) await addScript(src);
      if (!window.Blockly) throw new Error("the block editor did not start");
      return window.Blockly;
    })();
    shared.loading.catch(() => {
      shared.loading = null;
    });
  }
  return shared.loading;
}

function token(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

type Constants = Record<string, unknown>;

function plainRenderer(Blockly: BlocklyApi) {
  const shared = setupShared();
  if (shared.renderer) return;
  const proto = Blockly.thrasos.Renderer.prototype as unknown as { makeConstants_: () => Constants };
  const original = proto.makeConstants_;
  proto.makeConstants_ = function makeConstantsWithoutStyles(this: unknown) {
    const constants = original.call(this);
    constants.injectCSS_ = () => undefined;
    constants.CURSOR_COLOUR = token("--color-text");
    constants.MARKER_COLOUR = token("--color-text-muted");
    constants.INSERTION_MARKER_COLOUR = token("--color-text");
    constants.FIELD_BORDER_RECT_COLOUR = token("--color-block-field");
    constants.FIELD_TEXT_FONTFAMILY = token("--font-sans");
    return constants;
  };
  shared.renderer = true;
}

function makeTheme(Blockly: BlocklyApi) {
  const blockStyles: Record<string, { colourPrimary: string; colourSecondary: string; colourTertiary: string }> = {};
  for (const name of BLOCK_STYLES) {
    const key = "--color-block-" + name.slice(3);
    blockStyles[name] = {
      colourPrimary: token(key),
      colourSecondary: token("--color-block-field"),
      colourTertiary: token("--color-block-edge"),
    };
  }
  return Blockly.Theme.defineTheme("pm-dark-" + Date.now(), {
    name: "pm-dark",
    blockStyles,
    componentStyles: {
      workspaceBackgroundColour: token("--color-surface-inset"),
      flyoutBackgroundColour: token("--color-surface"),
      flyoutForegroundColour: token("--color-text"),
      flyoutOpacity: 1,
      scrollbarColour: token("--color-border"),
      insertionMarkerColour: token("--color-text"),
      insertionMarkerOpacity: 0.25,
      cursorColour: token("--color-text"),
    },
    fontStyle: { family: token("--font-sans"), size: 10 },
  });
}

interface DynamicField {
  getValue(): string | null;
  getOptions(useCache?: boolean): unknown;
  doClassValidation_(value?: unknown): unknown;
}

function scopeDropdown(Blockly: BlocklyApi, catalog: () => CatalogShape) {
  const options = function (this: unknown) {
    const field = this as DynamicField | undefined;
    const current = typeof field?.getValue === "function" ? (field.getValue() ?? "") : "";
    return scopeOptions(catalog(), current);
  };
  const field = new Blockly.FieldDropdown(options as never) as unknown as DynamicField;
  const fresh = field.getOptions.bind(field);
  field.getOptions = () => fresh(false);
  field.doClassValidation_ = (value?: unknown) => (typeof value === "string" ? value : null);
  return field;
}

export function registerBlocks(Blockly: BlocklyApi, definitions: BlockDefinition[], catalog: () => CatalogShape) {
  for (const definition of definitions) delete Blockly.Blocks[definition.type];
  Blockly.common.defineBlocksWithJsonArray(definitions as never[]);
  const scopeField = () => scopeDropdown(Blockly, catalog);
  Blockly.Blocks["rule"] = {
    init(this: InstanceType<BlocklyApi["Block"]>) {
      const check = (value: boolean) => new Blockly.FieldCheckbox(value ? "TRUE" : "FALSE");
      this.appendDummyInput()
        .appendField("rule")
        .appendField(new Blockly.FieldTextInput("New rule"), "NAME")
        .appendField("on")
        .appendField(check(true), "ENABLED");
      this.appendValueInput("TRIGGER").setCheck("Trigger").appendField("when");
      this.appendValueInput("IF").setCheck("Boolean").appendField("only if");
      this.appendStatementInput("DO").setCheck("Do").appendField("do");
      this.appendDummyInput()
        .appendField("for")
        .appendField(scopeField() as never, "SCOPE");
      this.appendDummyInput()
        .appendField("priority")
        .appendField(new Blockly.FieldNumber(0, -100, 100, 1), "PRIORITY")
        .appendField("rest")
        .appendField(new Blockly.FieldNumber(0, 0, 600), "REST")
        .appendField("seconds");
      this.appendDummyInput()
        .appendField("if still running")
        .appendField(
          new Blockly.FieldDropdown([
            ["ignore it", "ignore"],
            ["start over", "restart"],
            ["run again as well", "again"],
          ]),
          "RUNNING",
        );
      this.appendDummyInput()
        .appendField("works when not armed")
        .appendField(check(false), "ALWAYS")
        .appendField("takes the hit from lower rules")
        .appendField(check(false), "EXCLUSIVE");
      this.setStyle("pm_rule");
    },
  };
}

export function createWorkspace(Blockly: BlocklyApi, host: HTMLElement, contents: unknown[]) {
  plainRenderer(Blockly);
  return Blockly.inject(host, {
    css: false,
    renderer: "thrasos",
    theme: makeTheme(Blockly),
    toolbox: { kind: "flyoutToolbox", contents } as never,
    trashcan: false,
    sounds: false,
    media: "/vendor/blockly/media/",
    zoom: { controls: false, wheel: true, startScale: 0.85, maxScale: 1.6, minScale: 0.4, pinch: true },
    move: { scrollbars: true, drag: true, wheel: true },
    comments: false,
  });
}
