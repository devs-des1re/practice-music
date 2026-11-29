export interface ArgShape {
  name: string;
  label: string;
  kind: string;
  number: number;
  text: string;
  on: boolean;
  choices: string[] | null;
  source: string;
}

export interface ActionShape {
  name: string;
  label: string;
  group: string;
  timed: boolean;
  args: ArgShape[] | null;
}

export interface ReadShape {
  name: string;
  label: string;
  kind: string;
  arg: string;
}

export interface Choice {
  id: string;
  label: string;
}

export interface CatalogShape {
  actions: ActionShape[] | null;
  reads: ReadShape[] | null;
  events: string[] | null;
  channels: string[] | null;
  parts: string[] | null;
  pads: Choice[] | null;
  playlists: Choice[] | null;
  songPath: string;
  songTitle: string;
}

export interface BlockDefinition {
  [key: string]: unknown;
  type: string;
}

type Options = [string, string][];

const CHANNEL_NAMES: Record<string, string> = {
  song: "Song",
  click: "Click",
  drums: "Drums channel",
  in1: "Input 1",
  in2: "Input 2",
  in3: "Input 3",
  in4: "Input 4",
  master: "Master",
};

const PART_NAMES: Record<string, string> = {
  drums: "Drums",
  kick: "Kick",
  snare: "Snare",
  toms: "Toms",
  hh: "Hi-hat",
  ride: "Ride",
  crash: "Crash",
  kitrest: "Kit rest",
  bass: "Bass",
  guitar: "Guitar",
  piano: "Piano",
  vocals: "Vocals",
  other: "Other",
};

const EVENT_NAMES: Record<string, string> = {
  play: "starts",
  pause: "pauses",
  load: "is loaded",
  end: "reaches the end",
  loop: "loop repeats",
  beat: "reaches a beat",
  bar: "reaches a bar",
  section: "enters a section",
  record_start: "recording starts",
  record_stop: "recording stops",
  armed: "hands-free is armed",
  disarmed: "hands-free is disarmed",
};

const FORBIDDEN_SHORTCUT = /delete|erase|remove|reset|import|export|download|clear|update|restart-engine|engine$/;

export function safeShortcut(id: string): boolean {
  return !FORBIDDEN_SHORTCUT.test(id);
}

function titled(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export function padOptions(catalog: CatalogShape): Options {
  const pads: Options = (catalog.pads ?? []).map((pad) => [pad.label, pad.id]);
  return ([["any pad", "any"]] as Options).concat(pads);
}

function choiceOptions(arg: ArgShape, catalog: CatalogShape, commands: Choice[]): Options {
  if (arg.source === "channels") return (catalog.channels ?? []).map((id) => [CHANNEL_NAMES[id] ?? id, id]);
  if (arg.source === "parts") return (catalog.parts ?? []).map((id) => [PART_NAMES[id] ?? id, id]);
  if (arg.source === "commands") return commands.filter((c) => safeShortcut(c.id)).map((c) => [c.label, c.id]);
  return (arg.choices ?? []).map((id) => [id, id]);
}

function dropdown(name: string, options: Options) {
  return { type: "field_dropdown", name, options: options.length ? options : [["none", ""]] };
}

const field = {
  number: (name: string, value: number, min?: number, max?: number) => ({
    type: "field_number",
    name,
    value,
    min,
    max,
  }),
  text: (name: string, value: string) => ({ type: "field_input", name, text: value }),
  check: (name: string, checked: boolean) => ({ type: "field_checkbox", name, checked }),
};

const input = {
  value: (name: string, check?: string) => ({ type: "input_value", name, check }),
  stack: (name: string, check: string) => ({ type: "input_statement", name, check }),
};

type Line = [string, ...unknown[]];

function define(type: string, style: string, lines: Line[], extra: Record<string, unknown> = {}): BlockDefinition {
  const out: BlockDefinition = { type, style, inputsInline: true, ...extra };
  lines.forEach(([message, ...args], i) => {
    const more = i + 1 < lines.length;
    const endsWithStack = (args[args.length - 1] as { type?: string } | undefined)?.type === "input_statement";
    if (more && !endsWithStack) {
      out["message" + i] = message + " %" + (args.length + 1);
      out["args" + i] = [...args, { type: "input_end_row" }];
    } else {
      out["message" + i] = message;
      out["args" + i] = args;
    }
  });
  return out;
}

const statementShape = { previousStatement: "Do", nextStatement: "Do" };
const stepShape = { previousStatement: "Step", nextStatement: "Step" };

function structureBlocks(): BlockDefinition[] {
  return [
    define(
      "myblock",
      "pm_rule",
      [
        ["my block %1", field.text("NAME", "cheer")],
        ["inputs %1 %2 %3 %4", field.text("P1", ""), field.text("P2", ""), field.text("P3", ""), field.text("P4", "")],
        ["do %1", input.stack("DO", "Do")],
      ],
      { tooltip: "Steps you can use from any rule with the run my block block." },
    ),
    define("variable", "pm_rule", [["variable %1 starts as %2", field.text("NAME", "rounds"), input.value("VALUE")]]),
  ];
}

function triggerBlocks(catalog: CatalogShape): BlockDefinition[] {
  const events: Options = (catalog.events ?? []).map((id) => [EVENT_NAMES[id] ?? id, id]);
  const trigger = { output: "Trigger" };
  return [
    define(
      "trig_pattern",
      "pm_trigger",
      [
        ["drum pattern"],
        ["%1", input.stack("STEPS", "Step")],
        ["quiet before %1 quiet after %2", field.number("QUIET_BEFORE", 1000, 0), field.number("QUIET_AFTER", 0, 0)],
        ["whole pattern within %1 (0 = any)", field.number("WITHIN", 0, 0)],
        [
          "times in %1 no other hits allowed %2",
          dropdown("UNIT", [
            ["milliseconds", "ms"],
            ["beats", "beats"],
          ]),
          field.check("STRICT", false),
        ],
        ["flam window %1 ms (0 = 45)", field.number("FLAM", 0, 0, 500)],
      ],
      trigger,
    ),
    define(
      "trig_pedal",
      "pm_trigger",
      [
        [
          "hi-hat pedal goes %1 %2",
          dropdown("WAY", [
            ["above", "above"],
            ["below", "below"],
          ]),
          field.number("NUMBER", 64, 0, 127),
        ],
      ],
      trigger,
    ),
    define("trig_choke", "pm_trigger", [["cymbal choked %1", input.value("WHAT", "Match")]], trigger),
    define(
      "trig_key",
      "pm_trigger",
      [
        [
          "key %1 is %2",
          field.text("KEY", "F13"),
          dropdown("EDGE", [
            ["pressed", "down"],
            ["let go", "up"],
            ["held", "hold"],
          ]),
        ],
        ["held for %1 ms", field.number("MILLIS", 800, 100)],
      ],
      { ...trigger, tooltip: "Footswitches usually send a keyboard key. Type the key, for example F13 or Page Down." },
    ),
    define(
      "trig_event",
      "pm_trigger",
      [
        ["song %1", dropdown("EVENT", events)],
        ["only number %1 (0 = any) only named %2", field.number("NUMBER", 0, 0), field.text("NAME", "")],
      ],
      trigger,
    ),
    define("trig_silence", "pm_trigger", [["no hits for %1 seconds", field.number("SECONDS", 5, 0.2)]], trigger),
    define("trig_timer", "pm_trigger", [["every %1 seconds", field.number("SECONDS", 60, 0.2)]], trigger),
  ];
}

function stepBlocks(): BlockDefinition[] {
  return [
    define(
      "step_hit",
      "pm_step",
      [
        ["hit %1", input.value("WHAT", "Match")],
        ["at least %1 at most %2 times (0 = no limit)", field.number("MIN", 1, 1, 64), field.number("MAX", 0, 0, 64)],
        ["each repeat within %1", field.number("GAP", 600, 0)],
        ["within %1 of the step before", field.number("AFTER", 1500, 0)],
        ["at least %1 apart, optional %2", field.number("MINGAP", 0, 0), field.check("OPTIONAL", false)],
      ],
      stepShape,
    ),
    define(
      "step_together",
      "pm_step",
      [
        ["hit together %1", input.value("A", "Match")],
        ["and %1", input.value("B", "Match")],
        ["and %1", input.value("C", "Match")],
        ["within %1 of the step before, optional %2", field.number("AFTER", 1500, 0), field.check("OPTIONAL", false)],
      ],
      stepShape,
    ),
  ];
}

function hitBlocks(catalog: CatalogShape): BlockDefinition[] {
  const match = { output: "Match" };
  return [
    define("hit_pad", "pm_hit", [["%1", dropdown("PAD", padOptions(catalog))]], match),
    define("hit_note", "pm_hit", [["MIDI note %1", field.number("NOTE", 38, 0, 127)]], match),
    define("hit_either", "pm_hit", [["%1 or %2", input.value("A", "Match"), input.value("B", "Match")]], match),
    define("hit_except", "pm_hit", [["%1 except %2", input.value("A", "Match"), input.value("B", "Match")]], match),
    define(
      "hit_velocity",
      "pm_hit",
      [
        ["%1", input.value("A", "Match")],
        ["velocity from %1 to %2", field.number("MIN", 0, 0, 127), field.number("MAX", 127, 0, 127)],
      ],
      match,
    ),
  ];
}

function valueBlocks(): BlockDefinition[] {
  const number = { output: "Number" };
  const bool = { output: "Boolean" };
  const text = { output: "String" };
  return [
    define("v_number", "pm_value", [["%1", field.number("NUM", 1)]], { output: null }),
    define("v_text", "pm_value", [["text %1", field.text("TEXT", "")]], { output: null }),
    define(
      "v_bool",
      "pm_logic",
      [
        [
          "%1",
          dropdown("BOOL", [
            ["true", "true"],
            ["false", "false"],
          ]),
        ],
      ],
      bool,
    ),
    define(
      "v_math",
      "pm_value",
      [
        [
          "%1 %2 %3",
          input.value("A"),
          dropdown("OP", [
            ["plus", "add"],
            ["minus", "sub"],
            ["times", "mul"],
            ["divided by", "div"],
            ["remainder of", "mod"],
            ["smaller of", "min"],
            ["larger of", "max"],
          ]),
          input.value("B"),
        ],
      ],
      number,
    ),
    define(
      "v_unary",
      "pm_value",
      [
        [
          "%1 %2",
          dropdown("OP", [
            ["round", "round"],
            ["round down", "floor"],
            ["without sign", "abs"],
          ]),
          input.value("A"),
        ],
      ],
      number,
    ),
    define(
      "v_compare",
      "pm_logic",
      [
        [
          "%1 %2 %3",
          input.value("A"),
          dropdown("OP", [
            ["is", "eq"],
            ["is not", "ne"],
            ["is less than", "lt"],
            ["is more than", "gt"],
            ["is at most", "le"],
            ["is at least", "ge"],
          ]),
          input.value("B"),
        ],
      ],
      bool,
    ),
    define(
      "v_logic",
      "pm_logic",
      [
        [
          "%1 %2 %3",
          input.value("A", "Boolean"),
          dropdown("OP", [
            ["and", "and"],
            ["or", "or"],
          ]),
          input.value("B", "Boolean"),
        ],
      ],
      bool,
    ),
    define("v_not", "pm_logic", [["not %1", input.value("A", "Boolean")]], bool),
    define(
      "v_between",
      "pm_logic",
      [["%1 is from %2 to %3", input.value("X"), input.value("LOW"), input.value("HIGH")]],
      bool,
    ),
    define("v_contains", "pm_logic", [["%1 contains %2", input.value("TEXT"), input.value("PART")]], bool),
    define(
      "v_pick",
      "pm_logic",
      [["if %1 then %2 else %3", input.value("IF", "Boolean"), input.value("A"), input.value("B")]],
      { output: null },
    ),
    define("v_random", "pm_value", [["random from %1 to %2", input.value("LOW"), input.value("HIGH")]], number),
    define("v_join", "pm_value", [["join %1 %2 %3", input.value("A"), input.value("B"), input.value("C")]], text),
    define("v_var", "pm_value", [["variable %1", field.text("NAME", "rounds")]], { output: null }),
  ];
}

function controlBlocks(): BlockDefinition[] {
  return [
    define(
      "do_if",
      "pm_control",
      [
        ["if %1", input.value("TEST", "Boolean")],
        ["then %1", input.stack("DO", "Do")],
        ["otherwise %1", input.stack("ELSE", "Do")],
      ],
      statementShape,
    ),
    define(
      "do_repeat",
      "pm_control",
      [
        ["repeat %1 times", input.value("COUNT")],
        ["%1", input.stack("DO", "Do")],
      ],
      statementShape,
    ),
    define(
      "do_while",
      "pm_control",
      [
        ["repeat while %1", input.value("TEST", "Boolean")],
        ["%1", input.stack("DO", "Do")],
      ],
      statementShape,
    ),
    define(
      "do_wait",
      "pm_control",
      [
        [
          "wait %1 %2",
          input.value("AMOUNT"),
          dropdown("UNIT", [
            ["seconds", "seconds"],
            ["milliseconds", "ms"],
            ["beats", "beats"],
          ]),
        ],
      ],
      statementShape,
    ),
    define(
      "do_wait_boundary",
      "pm_control",
      [
        [
          "wait for the next %1",
          dropdown("BOUNDARY", [
            ["bar", "next_bar"],
            ["beat", "next_beat"],
          ]),
        ],
      ],
      statementShape,
    ),
    define(
      "do_wait_hit",
      "pm_control",
      [
        ["wait for a hit on %1", input.value("WHAT", "Match")],
        ["give up after %1 seconds", input.value("TIMEOUT")],
      ],
      { ...statementShape, tooltip: "If it gives up, the rest of the rule is skipped. Leave empty to wait forever." },
    ),
    define(
      "do_set",
      "pm_control",
      [["set %1 to %2", field.text("NAME", "rounds"), input.value("VALUE")]],
      statementShape,
    ),
    define(
      "do_change",
      "pm_control",
      [["change %1 by %2", field.text("NAME", "rounds"), input.value("VALUE")]],
      statementShape,
    ),
    define(
      "do_parallel",
      "pm_control",
      [
        ["at the same time %1", input.stack("A", "Do")],
        ["and %1", input.stack("B", "Do")],
        ["and %1", input.stack("C", "Do")],
      ],
      statementShape,
    ),
    define(
      "do_stop",
      "pm_control",
      [
        [
          "stop %1",
          dropdown("SCOPE", [
            ["this run", "this"],
            ["every run of this rule", "rule"],
            ["every rule", "all"],
          ]),
        ],
      ],
      statementShape,
    ),
    define(
      "do_call",
      "pm_control",
      [
        ["run my block %1", field.text("NAME", "cheer")],
        ["with %1 %2 %3 %4", input.value("A1"), input.value("A2"), input.value("A3"), input.value("A4")],
      ],
      statementShape,
    ),
  ];
}

export function actionDefinition(action: ActionShape, catalog: CatalogShape, commands: Choice[]): BlockDefinition {
  let message = action.label;
  const args: unknown[] = [];
  const push = (piece: string, arg: unknown) => {
    args.push(arg);
    message += " " + piece.replace("%n", "%" + args.length);
  };
  for (const arg of action.args ?? []) {
    const upper = arg.name.toUpperCase();
    if (arg.kind === "choice") push("%n", dropdown("PICK_" + upper, choiceOptions(arg, catalog, commands)));
    else {
      const needsLabel = (action.args ?? []).length > 1;
      push((needsLabel ? arg.label + " " : "") + "%n", input.value("ARG_" + upper));
    }
  }
  if (action.timed)
    push(
      "%n",
      dropdown("WHEN", [
        ["now", "now"],
        ["on the next beat", "beat"],
        ["on the next bar", "bar"],
      ]),
    );
  return define("a_" + action.name, "pm_action", [[message, ...args]], statementShape);
}

function readBlocks(catalog: CatalogShape): BlockDefinition[] {
  return (catalog.reads ?? []).map((read) => {
    const args: unknown[] = [];
    let message = read.label;
    if (read.arg === "channels" || read.arg === "parts") {
      const options: Options =
        read.arg === "channels"
          ? (catalog.channels ?? []).map((id) => [CHANNEL_NAMES[id] ?? id, id])
          : (catalog.parts ?? []).map((id) => [PART_NAMES[id] ?? id, id]);
      args.push(dropdown("ARG", options));
      message += " %" + args.length;
    }
    if (read.arg === "pads") {
      args.push(dropdown("ARG", padOptions(catalog)), input.value("WINDOW"));
      message = "hits on %1 in the last %2 seconds";
    }
    const output = read.kind === "bool" ? "Boolean" : read.kind === "number" ? "Number" : "String";
    return define("v_read_" + read.name, "pm_read", [[message, ...args]], { output });
  });
}

export function blockDefinitions(catalog: CatalogShape, commands: Choice[]): BlockDefinition[] {
  return [
    ...structureBlocks(),
    ...triggerBlocks(catalog),
    ...stepBlocks(),
    ...hitBlocks(catalog),
    ...valueBlocks(),
    ...controlBlocks(),
    ...(catalog.actions ?? []).map((action) => actionDefinition(action, catalog, commands)),
    ...readBlocks(catalog),
  ];
}

export function scopeOptions(catalog: CatalogShape, current: string): Options {
  const options: Options = [["every song", "all"]];
  if (catalog.songPath)
    options.push(["only " + (catalog.songTitle || "this song"), "song|" + catalog.songPath + "|" + catalog.songTitle]);
  for (const list of catalog.playlists ?? [])
    options.push(["songs in " + list.label, "playlist|" + list.id + "|" + list.label]);
  if (current && !options.some(([, value]) => value === current)) {
    const [kind, , ...label] = current.split("|");
    options.push([(kind === "playlist" ? "songs in " : "only ") + (label.join("|") || "a saved song"), current]);
  }
  return options;
}

export interface ToolboxBlock {
  kind: "block";
  type: string;
  inputs?: Record<string, { shadow: { type: string; fields: Record<string, unknown> } }>;
}

export interface Category {
  id: string;
  label: string;
  blocks: ToolboxBlock[];
}

const shadowNumber = (value: number) => ({ shadow: { type: "v_number", fields: { NUM: value } } });
const shadowText = (value: string) => ({ shadow: { type: "v_text", fields: { TEXT: value } } });
const shadowBool = (value: boolean) => ({ shadow: { type: "v_bool", fields: { BOOL: String(value) } } });
const shadowPad = (pad: string) => ({ shadow: { type: "hit_pad", fields: { PAD: pad } } });

const SHADOWS: Record<string, ToolboxBlock["inputs"]> = {
  variable: { VALUE: shadowNumber(0) },
  trig_choke: { WHAT: shadowPad("any") },
  step_hit: { WHAT: shadowPad("kick") },
  step_together: { A: shadowPad("kick"), B: shadowPad("crash1") },
  hit_either: { A: shadowPad("tom1"), B: shadowPad("tom2") },
  hit_except: { A: shadowPad("any"), B: shadowPad("kick") },
  hit_velocity: { A: shadowPad("snare") },
  v_math: { A: shadowNumber(1), B: shadowNumber(1) },
  v_unary: { A: shadowNumber(1) },
  v_compare: { A: shadowNumber(1), B: shadowNumber(1) },
  v_between: { X: shadowNumber(5), LOW: shadowNumber(1), HIGH: shadowNumber(10) },
  v_contains: { TEXT: shadowText(""), PART: shadowText("") },
  v_random: { LOW: shadowNumber(1), HIGH: shadowNumber(6) },
  v_join: { A: shadowText(""), B: shadowText("") },
  v_pick: { A: shadowNumber(1), B: shadowNumber(0) },
  do_repeat: { COUNT: shadowNumber(4) },
  do_wait: { AMOUNT: shadowNumber(1) },
  do_wait_hit: { WHAT: shadowPad("crash1") },
  do_set: { VALUE: shadowNumber(0) },
  do_change: { VALUE: shadowNumber(1) },
};

function tool(type: string): ToolboxBlock {
  return SHADOWS[type] ? { kind: "block", type, inputs: SHADOWS[type] } : { kind: "block", type };
}

function actionTool(action: ActionShape): ToolboxBlock {
  const inputs: NonNullable<ToolboxBlock["inputs"]> = {};
  for (const arg of action.args ?? []) {
    if (arg.kind === "choice") continue;
    const shadow =
      arg.kind === "number"
        ? shadowNumber(arg.number)
        : arg.kind === "bool"
          ? shadowBool(arg.on)
          : shadowText(arg.text);
    inputs["ARG_" + arg.name.toUpperCase()] = shadow;
  }
  return { kind: "block", type: "a_" + action.name, inputs };
}

export function categories(catalog: CatalogShape): Category[] {
  const actions = catalog.actions ?? [];
  const groups = Array.from(new Set(actions.map((a) => a.group)));
  return [
    { id: "rules", label: "Rules", blocks: ["rule", "myblock", "variable"].map(tool) },
    {
      id: "when",
      label: "When",
      blocks: ["trig_pattern", "trig_event", "trig_silence", "trig_timer", "trig_key", "trig_pedal", "trig_choke"].map(
        tool,
      ),
    },
    {
      id: "steps",
      label: "Drum steps",
      blocks: ["step_hit", "step_together", "hit_pad", "hit_either", "hit_except", "hit_velocity", "hit_note"].map(
        tool,
      ),
    },
    ...groups.map((group) => ({
      id: "do-" + group.toLowerCase(),
      label: titled(group),
      blocks: actions.filter((a) => a.group === group).map(actionTool),
    })),
    {
      id: "control",
      label: "Control",
      blocks: [
        "do_if",
        "do_repeat",
        "do_while",
        "do_wait",
        "do_wait_boundary",
        "do_wait_hit",
        "do_parallel",
        "do_set",
        "do_change",
        "do_call",
        "do_stop",
      ].map(tool),
    },
    {
      id: "logic",
      label: "Logic",
      blocks: ["v_compare", "v_logic", "v_not", "v_between", "v_contains", "v_pick", "v_bool"].map(tool),
    },
    {
      id: "values",
      label: "Values",
      blocks: ["v_number", "v_text", "v_math", "v_unary", "v_random", "v_join", "v_var"].map(tool),
    },
    {
      id: "read",
      label: "Look up",
      blocks: (catalog.reads ?? []).map((r) => ({
        kind: "block" as const,
        type: "v_read_" + r.name,
        ...(r.arg === "pads" ? { inputs: { WINDOW: shadowNumber(2) } } : {}),
      })),
    },
  ];
}
