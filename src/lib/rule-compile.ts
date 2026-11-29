export interface BlockLink {
  block?: BlockState;
  shadow?: BlockState;
}

export interface BlockState {
  type: string;
  id: string;
  fields?: Record<string, unknown>;
  inputs?: Record<string, BlockLink>;
  next?: BlockLink;
  disabledReasons?: string[];
  enabled?: boolean;
  x?: number;
  y?: number;
}

export interface WorkspaceState {
  blocks?: { blocks?: BlockState[] };
}

export interface Expr {
  op: string;
  args?: Expr[];
  value?: number | string | boolean;
  name?: string;
}

export interface HitMatch {
  pads?: string[];
  notes?: number[];
  except?: string[];
  minVelocity?: number;
  maxVelocity?: number;
}

export interface PatternStep {
  match: HitMatch;
  together?: HitMatch[];
  min?: number;
  max?: number;
  optional?: boolean;
  gap?: number;
  after?: number;
  minGap?: number;
}

export interface Pattern {
  steps: PatternStep[];
  unit?: string;
  strict?: boolean;
  quietBefore?: number;
  quietAfter?: number;
  within?: number;
  flamMillis?: number;
}

export interface Trigger {
  type: string;
  pattern?: Pattern;
  event?: string;
  number?: number;
  name?: string;
  key?: string;
  edge?: string;
  millis?: number;
  above?: boolean;
  match?: HitMatch;
}

export interface Statement {
  kind: string;
  id: string;
  action?: string;
  args?: Record<string, Expr>;
  when?: string;
  test?: Expr;
  body?: Statement[];
  else?: Statement[];
  count?: Expr;
  wait?: { kind: string; amount?: Expr; match?: HitMatch; timeout?: Expr };
  name?: string;
  value?: Expr;
  lanes?: Statement[][];
  values?: Expr[];
  scope?: string;
}

export interface RuleScope {
  kind: string;
  path?: string;
  label?: string;
  playlistId?: number;
}

export interface Rule {
  id: string;
  name: string;
  enabled: boolean;
  always: boolean;
  priority: number;
  exclusive: boolean;
  cooldown: number;
  whenRunning: string;
  scope: RuleScope;
  trigger: Trigger;
  condition?: Expr;
  actions: Statement[];
}

export interface CustomBlock {
  name: string;
  params: string[];
  body: Statement[];
}

export interface Program {
  version: number;
  rules: Rule[];
  blocks: CustomBlock[];
  variables: { name: string; initial: number | string | boolean }[];
}

export interface BlockProblem {
  id: string;
  text: string;
}

export interface Compiled {
  program: Program;
  problems: BlockProblem[];
  order: { ruleId: string; steps: string[] }[];
}

class Problem extends Error {
  blockId: string;
  constructor(blockId: string, text: string) {
    super(text);
    this.blockId = blockId;
  }
}

function active(block: BlockState | undefined): boolean {
  return !!block && block.enabled !== false && !(block.disabledReasons && block.disabledReasons.length > 0);
}

function child(block: BlockState, input: string): BlockState | undefined {
  const link = block.inputs?.[input];
  const found = link?.block ?? link?.shadow;
  return active(found) ? found : undefined;
}

export function chain(first: BlockState | undefined): BlockState[] {
  const out: BlockState[] = [];
  let current = first;
  while (current) {
    if (active(current)) out.push(current);
    current = current.next?.block ?? current.next?.shadow;
  }
  return out;
}

function stack(block: BlockState, input: string): BlockState[] {
  const link = block.inputs?.[input];
  return chain(link?.block ?? link?.shadow);
}

function text(block: BlockState, field: string, fallback = ""): string {
  const value = block.fields?.[field];
  return value === undefined || value === null ? fallback : String(value);
}

function num(block: BlockState, field: string, fallback = 0): number {
  const value = Number(block.fields?.[field]);
  return Number.isFinite(value) ? value : fallback;
}

function flag(block: BlockState, field: string): boolean {
  const value = block.fields?.[field];
  return value === true || value === "TRUE";
}

const literal = (value: number | string | boolean): Expr => ({ op: "value", value });

const BINARY: Record<string, string[]> = {
  v_math: ["add", "sub", "mul", "div", "mod", "min", "max"],
  v_compare: ["eq", "ne", "lt", "gt", "le", "ge"],
  v_logic: ["and", "or"],
};

export function compileValue(block: BlockState | undefined, fallback: Expr = literal(0)): Expr {
  if (!block) return fallback;
  const at = (input: string, other: Expr = literal(0)) => compileValue(child(block, input), other);
  const allowed = BINARY[block.type];
  if (allowed) {
    const op = text(block, "OP", allowed[0]);
    if (!allowed.includes(op)) throw new Problem(block.id, "That operation is not known.");
    const empty = block.type === "v_logic" ? literal(op === "and") : literal(0);
    return { op, args: [at("A", empty), at("B", empty)] };
  }
  switch (block.type) {
    case "v_number":
      return literal(num(block, "NUM"));
    case "v_text":
      return literal(text(block, "TEXT"));
    case "v_bool":
      return literal(text(block, "BOOL") === "true");
    case "v_unary":
      return { op: text(block, "OP", "round"), args: [at("A")] };
    case "v_not":
      return { op: "not", args: [at("A", literal(false))] };
    case "v_between":
      return { op: "between", args: [at("X"), at("LOW"), at("HIGH")] };
    case "v_random":
      return { op: "random", args: [at("LOW"), at("HIGH")] };
    case "v_contains":
      return { op: "contains", args: [at("TEXT", literal("")), at("PART", literal(""))] };
    case "v_pick":
      return { op: "pick", args: [at("IF", literal(false)), at("A"), at("B")] };
    case "v_join":
      return {
        op: "join",
        args: ["A", "B", "C"].filter((i) => child(block, i)).map((i) => at(i, literal(""))),
      };
    case "v_var": {
      const name = text(block, "NAME").trim();
      if (!name) throw new Problem(block.id, "Give the variable a name.");
      return { op: "var", name };
    }
  }
  if (block.type.startsWith("v_read_")) {
    const out: Expr = { op: "read", name: block.type.slice(7) };
    const arg = text(block, "ARG");
    if (arg) out.value = arg === "any" ? "" : arg;
    if (child(block, "WINDOW")) out.args = [at("WINDOW", literal(2))];
    return out;
  }
  throw new Problem(block.id, "That block cannot be used as a value.");
}

function unique(list: string[]): string[] {
  return Array.from(new Set(list));
}

export function compileMatch(block: BlockState | undefined): HitMatch {
  if (!block) return {};
  const part = (input: string) => compileMatch(child(block, input));
  switch (block.type) {
    case "hit_pad": {
      const pad = text(block, "PAD", "any");
      return pad === "any" ? {} : { pads: [pad] };
    }
    case "hit_note":
      return { notes: [Math.round(num(block, "NOTE", 38))] };
    case "hit_either": {
      const a = part("A");
      const b = part("B");
      if (a.minVelocity !== b.minVelocity || a.maxVelocity !== b.maxVelocity)
        throw new Problem(
          block.id,
          "Both sides of either need the same velocity. Put the velocity block around the whole.",
        );
      const anything = (m: HitMatch) => !m.pads && !m.notes;
      const out: HitMatch = { ...a };
      delete out.pads;
      delete out.notes;
      if (!anything(a) && !anything(b)) {
        const pads = unique([...(a.pads ?? []), ...(b.pads ?? [])]);
        const notes = Array.from(new Set([...(a.notes ?? []), ...(b.notes ?? [])]));
        if (pads.length) out.pads = pads;
        if (notes.length) out.notes = notes;
      }
      const except = unique([...(a.except ?? []), ...(b.except ?? [])]);
      if (except.length) out.except = except;
      return out;
    }
    case "hit_except": {
      const a = part("A");
      const b = part("B");
      if (!b.pads) throw new Problem(block.id, "The part after except must name pads.");
      return { ...a, except: unique([...(a.except ?? []), ...b.pads]) };
    }
    case "hit_velocity": {
      const out = { ...part("A") };
      const low = Math.round(num(block, "MIN", 0));
      const high = Math.round(num(block, "MAX", 0));
      if (low > 0) out.minVelocity = low;
      if (high > 0 && high < 127) out.maxVelocity = high;
      return out;
    }
  }
  throw new Problem(block.id, "That block does not describe a hit.");
}

function compileSteps(blocks: BlockState[]): PatternStep[] {
  return blocks.map((block) => {
    if (block.type === "step_together") {
      const together = ["A", "B", "C"].filter((i) => child(block, i)).map((i) => compileMatch(child(block, i)));
      if (together.length < 2) throw new Problem(block.id, "Add at least two hits that are played together.");
      return { match: {}, together, after: num(block, "AFTER"), optional: flag(block, "OPTIONAL") };
    }
    if (block.type !== "step_hit") throw new Problem(block.id, "Only drum steps go inside a drum pattern.");
    return {
      match: compileMatch(child(block, "WHAT")),
      min: Math.max(1, Math.round(num(block, "MIN", 1))),
      max: Math.max(0, Math.round(num(block, "MAX", 0))),
      gap: num(block, "GAP"),
      after: num(block, "AFTER"),
      minGap: num(block, "MINGAP"),
      optional: flag(block, "OPTIONAL"),
    };
  });
}

export function compileTrigger(block: BlockState): { trigger: Trigger; steps: string[] } {
  switch (block.type) {
    case "trig_pattern": {
      const steps = stack(block, "STEPS");
      if (steps.length === 0) throw new Problem(block.id, "Put at least one drum step in the pattern.");
      const pattern: Pattern = {
        steps: compileSteps(steps),
        unit: text(block, "UNIT", "ms"),
        strict: flag(block, "STRICT"),
        quietBefore: num(block, "QUIET_BEFORE"),
        quietAfter: num(block, "QUIET_AFTER"),
        within: num(block, "WITHIN"),
        flamMillis: num(block, "FLAM"),
      };
      return { trigger: { type: "pattern", pattern }, steps: steps.map((s) => s.id) };
    }
    case "trig_pedal":
      return {
        trigger: { type: "pedal", above: text(block, "WAY", "above") === "above", number: num(block, "NUMBER", 64) },
        steps: [],
      };
    case "trig_choke":
      return { trigger: { type: "choke", match: compileMatch(child(block, "WHAT")) }, steps: [] };
    case "trig_key":
      return {
        trigger: {
          type: "key",
          key: text(block, "KEY").replace(/\s+/g, ""),
          edge: text(block, "EDGE", "down"),
          millis: num(block, "MILLIS", 800),
        },
        steps: [],
      };
    case "trig_event":
      return {
        trigger: {
          type: "transport",
          event: text(block, "EVENT", "play"),
          number: num(block, "NUMBER"),
          name: text(block, "NAME").trim(),
        },
        steps: [],
      };
    case "trig_silence":
      return { trigger: { type: "silence", millis: Math.round(num(block, "SECONDS", 5) * 1000) }, steps: [] };
    case "trig_timer":
      return { trigger: { type: "timer", millis: Math.round(num(block, "SECONDS", 60) * 1000) }, steps: [] };
  }
  throw new Problem(block.id, "That block cannot start a rule.");
}

type Params = Map<string, number>;

export function compileStatements(blocks: BlockState[], params: Params): Statement[] {
  return blocks.map((block) => compileStatement(block, params));
}

function compileStatement(block: BlockState, params: Params): Statement {
  const value = (input: string, fallback: Expr = literal(0)) => compileValue(child(block, input), fallback);
  const body = (input: string) => compileStatements(stack(block, input), params);
  const named = () => {
    const name = text(block, "NAME").trim();
    if (!name) throw new Problem(block.id, "Give it a name.");
    return name;
  };
  const base = { id: block.id };
  if (block.type.startsWith("a_")) {
    const out: Statement = { ...base, kind: "action", action: block.type.slice(2), args: {} };
    for (const [key, link] of Object.entries(block.inputs ?? {})) {
      const found = link.block ?? link.shadow;
      if (key.startsWith("ARG_") && active(found)) out.args![key.slice(4).toLowerCase()] = compileValue(found);
    }
    for (const [key, field] of Object.entries(block.fields ?? {})) {
      if (key.startsWith("PICK_")) out.args![key.slice(5).toLowerCase()] = literal(String(field));
    }
    const when = text(block, "WHEN", "now");
    if (when !== "now") out.when = when;
    return out;
  }
  switch (block.type) {
    case "do_if":
      return { ...base, kind: "if", test: value("TEST", literal(false)), body: body("DO"), else: body("ELSE") };
    case "do_repeat":
      return { ...base, kind: "repeat", count: value("COUNT", literal(1)), body: body("DO") };
    case "do_while":
      return { ...base, kind: "while", test: value("TEST", literal(false)), body: body("DO") };
    case "do_wait": {
      const unit = text(block, "UNIT", "seconds");
      const amount = value("AMOUNT", literal(1));
      if (unit === "beats") return { ...base, kind: "wait", wait: { kind: "beats", amount } };
      const millis = unit === "ms" ? amount : { op: "mul", args: [amount, literal(1000)] };
      return { ...base, kind: "wait", wait: { kind: "ms", amount: millis } };
    }
    case "do_wait_boundary":
      return { ...base, kind: "wait", wait: { kind: text(block, "BOUNDARY", "next_bar") } };
    case "do_wait_hit": {
      const wait: Statement["wait"] = { kind: "hit", match: compileMatch(child(block, "WHAT")) };
      if (child(block, "TIMEOUT")) wait.timeout = value("TIMEOUT");
      return { ...base, kind: "wait", wait };
    }
    case "do_set":
      return { ...base, kind: "set", name: named(), value: value("VALUE") };
    case "do_change":
      return { ...base, kind: "change", name: named(), value: value("VALUE", literal(1)) };
    case "do_parallel":
      return { ...base, kind: "parallel", lanes: [body("A"), body("B"), body("C")].filter((l) => l.length > 0) };
    case "do_stop":
      return { ...base, kind: "stop", scope: text(block, "SCOPE", "this") };
    case "do_call": {
      const name = named();
      const count = params.get(name);
      if (count === undefined) throw new Problem(block.id, "There is no block of your own called " + name + ".");
      return {
        ...base,
        kind: "call",
        name,
        values: Array.from({ length: count }, (_, i) => value("A" + (i + 1))),
      };
    }
  }
  throw new Problem(block.id, "That block cannot go here.");
}

export function parseScope(value: string): RuleScope {
  const [kind, key, ...rest] = value.split("|");
  const label = rest.join("|");
  if (kind === "song" && key) return { kind, path: key, label };
  if (kind === "playlist" && Number(key) > 0) return { kind, playlistId: Number(key), label };
  return { kind: "all" };
}

function ownParams(block: BlockState): string[] {
  return ["P1", "P2", "P3", "P4"].map((f) => text(block, f).trim()).filter(Boolean);
}

export function compileWorkspace(state: WorkspaceState): Compiled {
  const tops = (state.blocks?.blocks ?? []).filter(active);
  const problems: BlockProblem[] = [];
  const program: Program = { version: 1, rules: [], blocks: [], variables: [] };
  const order: Compiled["order"] = [];
  const params: Params = new Map();
  const attempt = (block: BlockState, label: string, work: () => void) => {
    try {
      work();
    } catch (e) {
      if (!(e instanceof Problem)) throw e;
      problems.push({ id: e.blockId, text: label + ": " + e.message });
    }
  };
  for (const block of tops.filter((b) => b.type === "myblock")) {
    const name = text(block, "NAME").trim();
    if (!name) problems.push({ id: block.id, text: "A block of your own needs a name." });
    else if (params.has(name)) problems.push({ id: block.id, text: "Two of your own blocks are called " + name + "." });
    else params.set(name, ownParams(block).length);
  }
  for (const block of tops) {
    if (block.type === "variable") {
      attempt(block, "A variable", () => {
        const name = text(block, "NAME").trim();
        if (!name) throw new Problem(block.id, "Give the variable a name.");
        if (program.variables.some((v) => v.name === name))
          throw new Problem(block.id, "There are two variables called " + name + ".");
        const start = compileValue(child(block, "VALUE"));
        if (start.op !== "value") throw new Problem(block.id, "A variable must start as a plain value.");
        program.variables.push({ name, initial: start.value ?? 0 });
      });
    }
  }
  for (const block of tops.filter((b) => b.type === "myblock")) {
    const name = text(block, "NAME").trim();
    if (!name || program.blocks.some((b) => b.name === name)) continue;
    attempt(block, "Your block " + name, () => {
      program.blocks.push({ name, params: ownParams(block), body: compileStatements(stack(block, "DO"), params) });
    });
  }
  const broken = new Set(Array.from(params.keys()).filter((name) => !program.blocks.some((b) => b.name === name)));
  for (const block of tops.filter((b) => b.type === "rule")) {
    const name = text(block, "NAME").trim() || "Unnamed rule";
    attempt(block, name, () => {
      const when = child(block, "TRIGGER");
      if (!when) throw new Problem(block.id, "It needs a block in when.");
      const { trigger, steps } = compileTrigger(when);
      const actions = compileStatements(stack(block, "DO"), params);
      const usesBroken = JSON.stringify(actions).match(/"kind":"call","name":"([^"]*)"/g) ?? [];
      if (usesBroken.some((call) => broken.has(call.slice(call.lastIndexOf(':"') + 2, -1))))
        throw new Problem(block.id, "It uses a block of your own that has a problem.");
      const rule: Rule = {
        id: block.id,
        name,
        enabled: flag(block, "ENABLED"),
        always: flag(block, "ALWAYS"),
        priority: Math.round(num(block, "PRIORITY")),
        exclusive: flag(block, "EXCLUSIVE"),
        cooldown: Math.round(num(block, "REST") * 1000),
        whenRunning: text(block, "RUNNING", "ignore"),
        scope: parseScope(text(block, "SCOPE", "all")),
        trigger,
        actions,
      };
      const condition = child(block, "IF");
      if (condition) rule.condition = compileValue(condition);
      program.rules.push(rule);
      order.push({ ruleId: block.id, steps });
    });
  }
  const loose = tops.filter((b) => b.type !== "rule" && b.type !== "myblock" && b.type !== "variable");
  for (const block of loose)
    problems.push({ id: block.id, text: "A block is not inside any rule, so it does nothing." });
  return { program, problems, order };
}
