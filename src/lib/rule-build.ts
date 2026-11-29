import type {
  BlockState,
  Expr,
  HitMatch,
  Pattern,
  PatternStep,
  Program,
  Rule,
  RuleScope,
  Statement,
  Trigger,
} from "./rule-compile";
import type { CatalogShape } from "./rule-blocks";

export type MakeId = () => string;

function numberBlock(id: MakeId, value: number): BlockState {
  return { type: "v_number", id: id(), fields: { NUM: value } };
}

export function matchBlock(match: HitMatch, id: MakeId): BlockState {
  let block: BlockState;
  const choices: BlockState[] = [
    ...(match.pads ?? []).map((pad) => ({ type: "hit_pad", id: id(), fields: { PAD: pad } })),
    ...(match.notes ?? []).map((note) => ({ type: "hit_note", id: id(), fields: { NOTE: note } })),
  ];
  if (choices.length === 0) block = { type: "hit_pad", id: id(), fields: { PAD: "any" } };
  else
    block = choices.reduce((a, b) => ({
      type: "hit_either",
      id: id(),
      inputs: { A: { block: a }, B: { block: b } },
    }));
  for (const pad of match.except ?? []) {
    block = {
      type: "hit_except",
      id: id(),
      inputs: { A: { block }, B: { block: { type: "hit_pad", id: id(), fields: { PAD: pad } } } },
    };
  }
  if (match.minVelocity || match.maxVelocity) {
    block = {
      type: "hit_velocity",
      id: id(),
      fields: { MIN: match.minVelocity ?? 0, MAX: match.maxVelocity ?? 127 },
      inputs: { A: { block } },
    };
  }
  return block;
}

function stepBlock(step: PatternStep, id: MakeId): BlockState {
  if (step.together && step.together.length > 0) {
    const inputs: BlockState["inputs"] = {};
    step.together.slice(0, 3).forEach((match, i) => {
      inputs["ABC"[i]] = { block: matchBlock(match, id) };
    });
    return {
      type: "step_together",
      id: id(),
      fields: { AFTER: step.after ?? 0, OPTIONAL: !!step.optional },
      inputs,
    };
  }
  return {
    type: "step_hit",
    id: id(),
    fields: {
      MIN: step.min ?? 1,
      MAX: step.max ?? 0,
      GAP: step.gap ?? 0,
      AFTER: step.after ?? 0,
      MINGAP: step.minGap ?? 0,
      OPTIONAL: !!step.optional,
    },
    inputs: { WHAT: { block: matchBlock(step.match, id) } },
  };
}

export function link(blocks: BlockState[]): BlockState | undefined {
  for (let i = blocks.length - 2; i >= 0; i--) blocks[i].next = { block: blocks[i + 1] };
  return blocks[0];
}

export function patternBlock(pattern: Pattern, id: MakeId): BlockState {
  const first = link(pattern.steps.map((step) => stepBlock(step, id)));
  return {
    type: "trig_pattern",
    id: id(),
    fields: {
      UNIT: pattern.unit ?? "ms",
      STRICT: !!pattern.strict,
      QUIET_BEFORE: pattern.quietBefore ?? 0,
      QUIET_AFTER: pattern.quietAfter ?? 0,
      WITHIN: pattern.within ?? 0,
      FLAM: pattern.flamMillis ?? 0,
    },
    inputs: first ? { STEPS: { block: first } } : {},
  };
}

export interface RuleParts {
  name: string;
  trigger: BlockState;
  condition?: BlockState;
  actions: BlockState[];
  x?: number;
  y?: number;
}

export function ruleBlock(parts: RuleParts, id: MakeId): BlockState {
  const inputs: BlockState["inputs"] = { TRIGGER: { block: parts.trigger } };
  if (parts.condition) inputs.IF = { block: parts.condition };
  const first = link(parts.actions);
  if (first) inputs.DO = { block: first };
  return {
    type: "rule",
    id: id(),
    x: parts.x ?? 20,
    y: parts.y ?? 20,
    fields: {
      NAME: parts.name,
      ENABLED: true,
      PRIORITY: 0,
      REST: 0,
      RUNNING: "ignore",
      ALWAYS: false,
      EXCLUSIVE: false,
      SCOPE: "all",
    },
    inputs,
  };
}

export function exampleRule(id: MakeId): BlockState {
  const pattern: Pattern = {
    unit: "ms",
    quietBefore: 1000,
    steps: [
      { match: { pads: ["kick"] }, min: 3, max: 3, gap: 600 },
      { match: { except: ["kick"] }, min: 1, max: 0, after: 1000 },
    ],
  };
  return ruleBlock(
    {
      name: "Three kicks start the song",
      trigger: patternBlock(pattern, id),
      condition: {
        type: "v_not",
        id: id(),
        inputs: { A: { block: { type: "v_read_playing", id: id() } } },
      },
      actions: [{ type: "a_play", id: id(), fields: { WHEN: "bar" } }],
    },
    id,
  );
}

export function recordedRule(pattern: Pattern, count: number, y: number, id: MakeId): BlockState {
  return ruleBlock(
    {
      name: "Played pattern " + count,
      trigger: patternBlock(pattern, id),
      actions: [
        {
          type: "a_message",
          id: id(),
          fields: { PICK_TONE: "good" },
          inputs: { ARG_TEXT: { block: { type: "v_text", id: id(), fields: { TEXT: "Pattern heard" } } } },
        },
      ],
      y,
    },
    id,
  );
}

export function shadowNumber(id: MakeId, value: number): BlockState {
  return numberBlock(id, value);
}

export interface BuiltBlocks {
  variables: BlockState[];
  blocks: BlockState[];
  rules: BlockState[];
}

function literalBlock(value: unknown, id: MakeId): BlockState {
  if (typeof value === "number") return numberBlock(id, value);
  if (typeof value === "boolean") return { type: "v_bool", id: id(), fields: { BOOL: String(value) } };
  return { type: "v_text", id: id(), fields: { TEXT: String(value ?? "") } };
}

const MATH = ["add", "sub", "mul", "div", "mod", "min", "max"];
const COMPARE = ["eq", "ne", "lt", "gt", "le", "ge"];
const SIMPLE: Record<string, [string, string[]]> = {
  not: ["v_not", ["A"]],
  between: ["v_between", ["X", "LOW", "HIGH"]],
  random: ["v_random", ["LOW", "HIGH"]],
  contains: ["v_contains", ["TEXT", "PART"]],
  pick: ["v_pick", ["IF", "A", "B"]],
};

type Plug = NonNullable<BlockState["inputs"]>[string];

function plug(expr: Expr, id: MakeId): Plug {
  return expr.op === "value" ? { shadow: literalBlock(expr.value, id) } : { block: valueBlock(expr, id) };
}

function withInputs(type: string, id: MakeId, parts: [string, Expr][], fields?: Record<string, unknown>): BlockState {
  const inputs: NonNullable<BlockState["inputs"]> = {};
  for (const [name, expr] of parts) inputs[name] = plug(expr, id);
  return { type, id: id(), fields, inputs };
}

export function valueBlock(expr: Expr, id: MakeId): BlockState {
  const args = expr.args ?? [];
  const named = (names: string[]) =>
    names.map((name, i): [string, Expr] => [name, args[i]]).filter(([, found]) => !!found);
  if (expr.op === "value") return literalBlock(expr.value, id);
  if (expr.op === "var") return { type: "v_var", id: id(), fields: { NAME: expr.name } };
  if (expr.op === "read") {
    const type = "v_read_" + expr.name;
    if (args.length) return withInputs(type, id, [["WINDOW", args[0]]], { ARG: expr.value || "any" });
    return { type, id: id(), fields: expr.value === undefined ? undefined : { ARG: expr.value || "any" } };
  }
  if (SIMPLE[expr.op]) return withInputs(SIMPLE[expr.op][0], id, named(SIMPLE[expr.op][1]));
  if (MATH.includes(expr.op)) return withInputs("v_math", id, named(["A", "B"]), { OP: expr.op });
  if (COMPARE.includes(expr.op)) return withInputs("v_compare", id, named(["A", "B"]), { OP: expr.op });
  if (["round", "floor", "abs"].includes(expr.op)) return withInputs("v_unary", id, named(["A"]), { OP: expr.op });
  if (expr.op === "and" || expr.op === "or") {
    if (args.length === 1) return valueBlock(args[0], id);
    const rest = args.length === 2 ? args[1] : { op: expr.op, args: args.slice(1) };
    return withInputs(
      "v_logic",
      id,
      [
        ["A", args[0]],
        ["B", rest],
      ],
      { OP: expr.op },
    );
  }
  if (expr.op === "join") {
    const parts = args.length <= 3 ? args : [args[0], args[1], { op: "join", args: args.slice(2) }];
    return withInputs(
      "v_join",
      id,
      parts.map((part, i): [string, Expr] => ["ABC"[i], part]),
    );
  }
  throw new Error("there is no block for the operation " + expr.op);
}

function stacks(entries: [string, BlockState[]][]): NonNullable<BlockState["inputs"]> {
  const inputs: NonNullable<BlockState["inputs"]> = {};
  for (const [name, blocks] of entries) {
    const first = link(blocks);
    if (first) inputs[name] = { block: first };
  }
  return inputs;
}

export function statementBlock(statement: Statement, catalog: CatalogShape, id: MakeId): BlockState {
  const body = (list: Statement[] | undefined) => (list ?? []).map((s) => statementBlock(s, catalog, id));
  const value = (name: string, expr: Expr) => ({ [name]: plug(expr, id) });
  const make = (type: string, inputs: BlockState["inputs"] = {}, fields?: Record<string, unknown>): BlockState => ({
    type,
    id: id(),
    fields,
    inputs,
  });
  switch (statement.kind) {
    case "action": {
      const spec = (catalog.actions ?? []).find((a) => a.name === statement.action);
      if (!spec) throw new Error("there is no block for the action " + statement.action);
      const inputs: NonNullable<BlockState["inputs"]> = {};
      const fields: Record<string, unknown> = {};
      for (const arg of spec.args ?? []) {
        const expr = statement.args?.[arg.name];
        if (!expr) continue;
        if (arg.kind !== "choice") inputs["ARG_" + arg.name.toUpperCase()] = plug(expr, id);
        else if (expr.op === "value") fields["PICK_" + arg.name.toUpperCase()] = String(expr.value);
        else throw new Error(spec.label + " needs a fixed " + arg.label);
      }
      if (spec.timed) fields.WHEN = statement.when || "now";
      return make("a_" + spec.name, inputs, fields);
    }
    case "if":
      return make("do_if", {
        ...value("TEST", statement.test!),
        ...stacks([
          ["DO", body(statement.body)],
          ["ELSE", body(statement.else)],
        ]),
      });
    case "repeat":
      return make("do_repeat", { ...value("COUNT", statement.count!), ...stacks([["DO", body(statement.body)]]) });
    case "while":
      return make("do_while", { ...value("TEST", statement.test!), ...stacks([["DO", body(statement.body)]]) });
    case "wait": {
      const wait = statement.wait!;
      if (wait.kind === "next_beat" || wait.kind === "next_bar")
        return make("do_wait_boundary", {}, { BOUNDARY: wait.kind });
      if (wait.kind === "hit") {
        const inputs: NonNullable<BlockState["inputs"]> = { WHAT: { block: matchBlock(wait.match ?? {}, id) } };
        if (wait.timeout) inputs.TIMEOUT = plug(wait.timeout, id);
        return make("do_wait_hit", inputs);
      }
      let amount = wait.amount!;
      let unit = wait.kind === "beats" ? "beats" : "ms";
      const times = amount.op === "mul" ? amount.args?.[1] : undefined;
      if (unit === "ms" && times?.op === "value" && times.value === 1000) [unit, amount] = ["seconds", amount.args![0]];
      else if (unit === "ms" && amount.op === "value" && Number(amount.value) % 1000 === 0)
        [unit, amount] = ["seconds", { op: "value", value: Number(amount.value) / 1000 }];
      return make("do_wait", value("AMOUNT", amount), { UNIT: unit });
    }
    case "set":
    case "change":
      return make("do_" + statement.kind, value("VALUE", statement.value!), { NAME: statement.name });
    case "parallel": {
      const lanes = statement.lanes ?? [];
      if (lanes.length > 3) throw new Error("a block can run at most 3 things at once");
      return make("do_parallel", stacks(lanes.map((lane, i): [string, BlockState[]] => ["ABC"[i], body(lane)])));
    }
    case "call": {
      const inputs: NonNullable<BlockState["inputs"]> = {};
      (statement.values ?? []).slice(0, 4).forEach((expr, i) => (inputs["A" + (i + 1)] = plug(expr, id)));
      return make("do_call", inputs, { NAME: statement.name });
    }
    case "stop":
      return make("do_stop", {}, { SCOPE: statement.scope || "this" });
  }
  throw new Error("there is no block for " + statement.kind);
}

export function triggerBlock(trigger: Trigger, id: MakeId): BlockState {
  const make = (type: string, fields: Record<string, unknown>, inputs?: BlockState["inputs"]): BlockState => ({
    type,
    id: id(),
    fields,
    inputs,
  });
  switch (trigger.type) {
    case "pattern":
      return patternBlock(trigger.pattern!, id);
    case "pedal":
      return make("trig_pedal", { WAY: trigger.above ? "above" : "below", NUMBER: trigger.number ?? 64 });
    case "choke":
      return make("trig_choke", {}, { WHAT: { block: matchBlock(trigger.match ?? {}, id) } });
    case "key":
      return make("trig_key", { KEY: trigger.key, EDGE: trigger.edge ?? "down", MILLIS: trigger.millis ?? 800 });
    case "transport":
      return make("trig_event", { EVENT: trigger.event, NUMBER: trigger.number ?? 0, NAME: trigger.name ?? "" });
    case "silence":
    case "timer":
      return make("trig_" + trigger.type, { SECONDS: (trigger.millis ?? 0) / 1000 });
  }
  throw new Error("there is no block for the trigger " + trigger.type);
}

export function scopeValue(scope: RuleScope): string {
  if (scope.kind === "song") return "song|" + (scope.path ?? "") + "|" + (scope.label ?? "");
  if (scope.kind === "playlist") return "playlist|" + (scope.playlistId ?? 0) + "|" + (scope.label ?? "");
  return "all";
}

function fullRuleBlock(rule: Rule, catalog: CatalogShape, id: MakeId): BlockState {
  const block = ruleBlock(
    {
      name: rule.name,
      trigger: triggerBlock(rule.trigger, id),
      condition: rule.condition ? valueBlock(rule.condition, id) : undefined,
      actions: rule.actions.map((s) => statementBlock(s, catalog, id)),
    },
    id,
  );
  block.fields = {
    NAME: rule.name,
    ENABLED: rule.enabled,
    PRIORITY: rule.priority,
    REST: rule.cooldown / 1000,
    RUNNING: rule.whenRunning,
    ALWAYS: rule.always,
    EXCLUSIVE: rule.exclusive,
    SCOPE: scopeValue(rule.scope),
  };
  return block;
}

export function programBlocks(program: Program, catalog: CatalogShape, id: MakeId): BuiltBlocks {
  return {
    variables: program.variables.map((variable) => ({
      type: "variable",
      id: id(),
      fields: { NAME: variable.name },
      inputs: { VALUE: { shadow: literalBlock(variable.initial, id) } },
    })),
    blocks: program.blocks.map((own) => ({
      type: "myblock",
      id: id(),
      fields: {
        NAME: own.name,
        P1: own.params[0] ?? "",
        P2: own.params[1] ?? "",
        P3: own.params[2] ?? "",
        P4: own.params[3] ?? "",
      },
      inputs: stacks([["DO", own.body.map((s) => statementBlock(s, catalog, id))]]),
    })),
    rules: program.rules.map((rule) => fullRuleBlock(rule, catalog, id)),
  };
}
