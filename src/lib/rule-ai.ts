import type {
  CustomBlock,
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
import type { ActionShape, ArgShape, CatalogShape, Choice } from "./rule-blocks";

export interface AiContext {
  catalog: CatalogShape;
  shortcuts: Choice[];
}

export interface AiTurn {
  role: string;
  text: string;
}

export interface AiReply {
  question: string;
  explanation: string;
  body: Record<string, unknown>;
}

export interface Draft {
  program: Program;
  replaces: Record<string, string>;
  keepScope: string[];
}

export class AiProblem extends Error {
  constructor(text: string) {
    super(text);
  }
}

type Json = Record<string, unknown>;

function choiceValues(arg: ArgShape, context: AiContext): string[] {
  if (arg.source === "channels") return context.catalog.channels ?? [];
  if (arg.source === "parts") return context.catalog.parts ?? [];
  if (arg.source === "commands") return context.shortcuts.map((c) => c.id);
  return arg.choices ?? [];
}

function argLine(arg: ArgShape, context: AiContext): string {
  if (arg.kind !== "choice") return arg.name + " (" + arg.kind + ", " + arg.label + ")";
  if (arg.source === "channels") return arg.name + " (one of the channels)";
  if (arg.source === "parts") return arg.name + " (one of the parts)";
  if (arg.source === "commands") return arg.name + " (one of the shortcut ids)";
  return arg.name + " (one of " + choiceValues(arg, context).join(", ") + ")";
}

function actionLine(action: ActionShape, context: AiContext): string {
  const args = (action.args ?? []).map((arg) => argLine(arg, context)).join("; ");
  return "- " + action.name + ": " + action.label + (args ? " | args: " + args : "") + (action.timed ? " | timed" : "");
}

const FORMAT = `Answer with one JSON object and nothing else. No markdown.

{
  "explanation": "one to three plain sentences saying what the rules do and any choice you made",
  "rules": [Rule],
  "blocks": [{"name": "text", "params": ["up to 4 names"], "body": [Statement]}],
  "variables": [{"name": "text", "initial": number, text or true/false}]
}

"blocks" are reusable groups of statements. Leave "blocks" and "variables" out unless needed.
If the request cannot be done with what is listed here, or you must ask something first, answer only {"question": "your question or reason"}. Never invent a name that is not listed.

Rule:
{
  "name": "short unique name",
  "replaces": "name of an existing rule this one takes the place of, only when changing it",
  "trigger": Trigger,
  "condition": Value (optional, checked when the trigger happens),
  "actions": [Statement],
  "cooldown": rest time in milliseconds before it can start again (optional),
  "priority": -100 to 100 (optional),
  "exclusive": true to stop lower priority rules using the same hit (optional),
  "always": true to work even while hands-free is not armed (optional, rarely wanted),
  "enabled": true or false (optional, default true),
  "whenRunning": "ignore", "restart" or "again" (optional),
  "scope": "all", "this song" or {"playlist": "playlist name"} (optional, default "all"; leave out when replacing to keep it)
}

Trigger is one of:
{"type": "pattern", "pattern": Pattern}
{"type": "transport", "event": an event name, "number": beat, bar, section or loop number (0 or leave out for any), "name": section name (optional)}
{"type": "silence", "millis": at least 200} (no hits for this long)
{"type": "timer", "millis": at least 200} (again and again while armed)
{"type": "key", "key": "F13" or "Ctrl+Shift+K", "edge": "down", "up" or "hold", "millis": hold time, at least 100}
{"type": "pedal", "above": true or false, "number": 0 to 127}
{"type": "choke", "match": Hit}

Pattern: {"steps": [Step], "unit": "ms" or "beats", "quietBefore": time, "quietAfter": time, "within": time for the whole pattern, "strict": true if no other hits may come between, "flamMillis": how close hits played together must be}
All pattern and step times use "unit". 0 or left out means no limit.
Step: {"match": Hit, "min": at least this many hits, "max": at most this many (0 = no limit), "gap": longest time between repeats inside this step, "after": longest time from the step before, "minGap": shortest time from the step before, "optional": true}
For drums hit at the same moment use {"together": [Hit, Hit], "after": time} with 2 or 3 hits.
The last step cannot be optional.

Hit: {"pads": [pad ids], "notes": [MIDI notes], "except": [pad ids], "minVelocity": 1-127, "maxVelocity": 1-127}
An empty Hit {} means any pad. "Any drum except the kick" is {"except": ["kick"]}.

Statement is one of:
{"kind": "action", "action": action name, "args": {argument name: Value}, "when": "now", "beat" or "bar" (only for timed actions)}
{"kind": "if", "test": Value, "body": [Statement], "else": [Statement]}
{"kind": "repeat", "count": Value, "body": [Statement]}
{"kind": "while", "test": Value, "body": [Statement]}
{"kind": "wait", "wait": {"kind": "ms" or "beats", "amount": Value}}
{"kind": "wait", "wait": {"kind": "next_beat" or "next_bar"}}
{"kind": "wait", "wait": {"kind": "hit", "match": Hit, "timeout": seconds as a Value (optional)}}
{"kind": "set", "name": variable, "value": Value}
{"kind": "change", "name": variable, "value": Value to add}
{"kind": "parallel", "lanes": [[Statement], [Statement]]} (at most 3 lanes)
{"kind": "call", "name": one of your blocks, "values": [Value for each of its params]}
{"kind": "stop", "scope": "this", "rule" or "all"}

Value is a plain number, text or true/false, or one of:
{"op": "var", "name": variable or block param}
{"op": "read", "name": a thing to look up}
{"op": "read", "name": "channel_level", "value": channel} (the same shape for any look up about a channel or part)
{"op": "read", "name": "hits", "value": pad id or "" for any, "args": [seconds]}
{"op": "not", "args": [Value]}
{"op": "and" or "or", "args": [Value, Value, ...]}
{"op": "eq", "ne", "lt", "gt", "le" or "ge", "args": [Value, Value]}
{"op": "add", "sub", "mul", "div", "mod", "min" or "max", "args": [Value, Value]}
{"op": "round", "floor" or "abs", "args": [Value]}
{"op": "between", "args": [Value, low, high]}
{"op": "random", "args": [low, high]}
{"op": "join" or "contains", "args": [Value, Value]}
{"op": "pick", "args": [test, then, otherwise]}`;

const ADVICE = `How rules behave:
- A drum pattern is checked on every hit and starts the rule on the hit that completes it. Ordinary playing contains many patterns, so guard commands against false starts: use "quietBefore" (for example 1000 ms), a condition such as the song not playing, or a distinct pattern.
- Use "when": "bar" to make a change land on the next bar of a playing song.
- Rules cannot delete anything.`;

export function systemPrompt(context: AiContext): string {
  const catalog = context.catalog;
  const list = (title: string, lines: string[]) => title + ":\n" + (lines.join("\n") || "- none");
  return [
    "You write hands-free control rules for PracticeMusic, a practice app for drummers. The drummer controls the app by playing drums, using a footswitch or keys, or through song events.",
    FORMAT,
    ADVICE,
    list(
      "Pads (use the id)",
      (catalog.pads ?? []).map((pad) => "- " + pad.id + ": " + pad.label),
    ),
    list(
      "Actions",
      (catalog.actions ?? []).map((action) => actionLine(action, context)),
    ),
    "Channels: " + (catalog.channels ?? []).join(", "),
    "Parts: " + (catalog.parts ?? []).join(", "),
    list(
      "Things to look up",
      (catalog.reads ?? []).map(
        (read) =>
          "- " +
          read.name +
          " (" +
          read.kind +
          "): " +
          read.label +
          (read.arg ? " [needs a " + read.arg.replace(/s$/, "") + " in value]" : ""),
      ),
    ),
    "Events: " + (catalog.events ?? []).join(", "),
    list(
      "Shortcut ids for the shortcut action",
      context.shortcuts.map((c) => "- " + c.id + ": " + c.label),
    ),
    list(
      "Playlists",
      (catalog.playlists ?? []).map((p) => "- " + p.label),
    ),
    "Open song: " + (catalog.songTitle ? catalog.songTitle : "none"),
  ].join("\n\n");
}

export function rulesForPrompt(program: Program): string {
  if (program.rules.length + program.blocks.length + program.variables.length === 0) return "";
  const body = { rules: program.rules, blocks: program.blocks, variables: program.variables };
  return JSON.stringify(body, (key, value) =>
    key === "id" || (key === "scope" && typeof value === "object") ? undefined : value,
  );
}

export function askText(instruction: string, current: string): string {
  const request = "Request:\n" + instruction.trim();
  return current
    ? "My current rules, for reference. Return only rules you add or change.\n" + current + "\n\n" + request
    : request;
}

export function repairText(problem: string): string {
  return (
    "The app could not use that answer: " +
    problem +
    "\nSend the whole corrected JSON object again, following the format exactly."
  );
}

function isObject(value: unknown): value is Json {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function parseReply(text: string): AiReply {
  const fenced = text.match(/```(?:json)?\s*([\s\S]*?)```/i)?.[1];
  const source = fenced ?? text;
  const start = source.indexOf("{");
  const end = source.lastIndexOf("}");
  if (start < 0 || end <= start) throw new AiProblem("it did not contain a JSON object.");
  let body: unknown;
  try {
    body = JSON.parse(source.slice(start, end + 1));
  } catch {
    throw new AiProblem("the JSON could not be read. Check commas, quotes and brackets.");
  }
  if (!isObject(body)) throw new AiProblem("it did not contain a JSON object.");
  const question = typeof body.question === "string" ? body.question.trim() : "";
  const explanation = typeof body.explanation === "string" ? body.explanation.trim() : "";
  const rules = Array.isArray(body.rules) ? body.rules.length : 0;
  const others = Array.isArray(body.blocks) ? body.blocks.length : 0;
  return { question: rules + others > 0 ? "" : question, explanation, body };
}

function fail(where: string, what: string): never {
  throw new AiProblem(where + ": " + what);
}

function object(value: unknown, where: string, keys: string[]): Json {
  if (!isObject(value)) fail(where, "expected an object.");
  const unknown = Object.keys(value).filter((key) => key !== "id" && !keys.includes(key));
  if (unknown.length) fail(where, "unknown field " + unknown.join(", ") + ". Allowed: " + keys.join(", ") + ".");
  return value;
}

function array(value: unknown, where: string, optional = true): unknown[] {
  if (value === undefined || value === null) {
    if (optional) return [];
    fail(where, "is missing.");
  }
  if (!Array.isArray(value)) fail(where, "expected a list.");
  return value;
}

function words(value: unknown, where: string): string {
  if (typeof value !== "string" || !value.trim()) fail(where, "expected some text.");
  return value.trim();
}

function amount(value: unknown, where: string, fallback = 0): number {
  if (value === undefined || value === null) return fallback;
  if (typeof value !== "number" || !Number.isFinite(value) || value < 0) fail(where, "expected a number of 0 or more.");
  return value;
}

function yes(value: unknown, where: string, fallback = false): boolean {
  if (value === undefined || value === null) return fallback;
  if (typeof value !== "boolean") fail(where, "expected true or false.");
  return value;
}

function oneOf(value: unknown, allowed: string[], where: string): string {
  if (typeof value !== "string" || !allowed.includes(value))
    fail(where, JSON.stringify(value) + " is not one of " + allowed.join(", ") + ".");
  return value;
}

function padList(value: unknown, where: string, context: AiContext): string[] {
  const pads = (context.catalog.pads ?? []).map((p) => p.id);
  return array(value, where).map((pad) => oneOf(pad, pads, where));
}

function hit(value: unknown, where: string, context: AiContext): HitMatch {
  const raw = object(value ?? {}, where, ["pads", "notes", "except", "minVelocity", "maxVelocity"]);
  const out: HitMatch = {};
  const pads = padList(raw.pads, where + " pads", context);
  const except = padList(raw.except, where + " except", context);
  const notes = array(raw.notes, where + " notes").map((note) => {
    const found = amount(note, where + " notes");
    if (!Number.isInteger(found) || found > 127) fail(where, "a MIDI note is a whole number from 0 to 127.");
    return found;
  });
  if (pads.length) out.pads = pads;
  if (notes.length) out.notes = notes;
  if (except.length) out.except = except;
  const low = amount(raw.minVelocity, where + " minVelocity");
  const high = amount(raw.maxVelocity, where + " maxVelocity");
  if (low > 127 || high > 127) fail(where, "velocity goes up to 127.");
  if (low > 0) out.minVelocity = low;
  if (high > 0) out.maxVelocity = high;
  return out;
}

const ARITY: Record<string, number> = {
  not: 1,
  round: 1,
  floor: 1,
  abs: 1,
  eq: 2,
  ne: 2,
  lt: 2,
  gt: 2,
  le: 2,
  ge: 2,
  add: 2,
  sub: 2,
  mul: 2,
  div: 2,
  mod: 2,
  min: 2,
  max: 2,
  random: 2,
  contains: 2,
  between: 3,
  pick: 3,
};

function readValue(raw: Json, where: string, context: AiContext, depth: number): Expr {
  const reads = context.catalog.reads ?? [];
  const name = oneOf(
    raw.name,
    reads.map((r) => r.name),
    where + " look up",
  );
  const spec = reads.find((r) => r.name === name)!;
  const out: Expr = { op: "read", name };
  if (spec.arg === "channels" || spec.arg === "parts") {
    const allowed = (spec.arg === "channels" ? context.catalog.channels : context.catalog.parts) ?? [];
    out.value = oneOf(raw.value, allowed, where + " " + name);
  } else if (spec.arg === "pads") {
    const pads = (context.catalog.pads ?? []).map((p) => p.id);
    out.value = raw.value === undefined || raw.value === "" ? "" : oneOf(raw.value, pads, where + " " + name);
    const window = array(raw.args, where);
    out.args = [value(window[0] ?? 2, where, context, depth + 1)];
  }
  return out;
}

function value(input: unknown, where: string, context: AiContext, depth = 0): Expr {
  if (depth > 20) fail(where, "a value is nested too deeply.");
  if (typeof input === "number" || typeof input === "boolean" || typeof input === "string")
    return { op: "value", value: input };
  const raw = object(input, where + " value", ["op", "args", "value", "name"]);
  const op = words(raw.op, where + " op");
  if (op === "value") {
    if (!["number", "boolean", "string"].includes(typeof raw.value))
      fail(where, "a plain value needs a number, text or true/false.");
    return { op, value: raw.value as number | string | boolean };
  }
  if (op === "var") return { op, name: words(raw.name, where + " variable name") };
  if (op === "read") return readValue(raw, where, context, depth);
  const args = array(raw.args, where + " " + op + " args", false).map((a) => value(a, where, context, depth + 1));
  if (op === "and" || op === "or" || op === "join") {
    if (args.length < 1) fail(where, op + " needs values.");
    return { op, args };
  }
  const wanted = ARITY[op];
  if (wanted === undefined) fail(where, JSON.stringify(op) + " is not an operation.");
  if (args.length !== wanted) fail(where, op + " needs " + wanted + " values.");
  return { op, args };
}

function actionStatement(raw: Json, where: string, context: AiContext): Statement {
  const actions = context.catalog.actions ?? [];
  const name = oneOf(
    raw.action,
    actions.map((a) => a.name),
    where + " action",
  );
  const spec = actions.find((a) => a.name === name)!;
  const specs = spec.args ?? [];
  const given = object(
    raw.args ?? {},
    where + " " + name + " args",
    specs.map((a) => a.name),
  );
  const args: Record<string, Expr> = {};
  for (const arg of specs) {
    const found = given[arg.name];
    if (arg.kind === "choice") {
      const plain = isObject(found) && found.op === "value" ? found.value : found;
      const chosen = plain ?? arg.text;
      args[arg.name] = {
        op: "value",
        value: oneOf(chosen, choiceValues(arg, context), where + " " + name + " " + arg.name),
      };
    } else if (found === undefined) {
      const fallback = arg.kind === "number" ? arg.number : arg.kind === "bool" ? arg.on : arg.text;
      args[arg.name] = { op: "value", value: fallback };
    } else args[arg.name] = value(found, where + " " + name + " " + arg.name, context);
  }
  const out: Statement = { id: "", kind: "action", action: name, args };
  const when = raw.when === undefined ? "now" : oneOf(raw.when, ["now", "beat", "bar"], where + " when");
  if (when !== "now") {
    if (!spec.timed) fail(where, name + " cannot be set to the next beat or bar. Remove when.");
    out.when = when;
  }
  return out;
}

const STATEMENT_KEYS: Record<string, string[]> = {
  action: ["action", "args", "when"],
  if: ["test", "body", "else"],
  repeat: ["count", "body"],
  while: ["test", "body"],
  wait: ["wait"],
  set: ["name", "value"],
  change: ["name", "value"],
  parallel: ["lanes"],
  call: ["name", "values"],
  stop: ["scope"],
};

type OwnBlocks = Map<string, number>;

function statements(input: unknown, where: string, context: AiContext, own: OwnBlocks, depth: number): Statement[] {
  if (depth > 20) fail(where, "statements are nested too deeply.");
  return array(input, where).map((item, i) => statement(item, where + " step " + (i + 1), context, own, depth));
}

function waitStatement(raw: unknown, where: string, context: AiContext): Statement {
  const wait = object(raw, where + " wait", ["kind", "amount", "match", "timeout"]);
  const kind = oneOf(wait.kind, ["ms", "beats", "next_beat", "next_bar", "hit"], where + " wait kind");
  const out: NonNullable<Statement["wait"]> = { kind };
  if (kind === "ms" || kind === "beats") {
    if (wait.amount === undefined) fail(where, "a timed wait needs an amount.");
    out.amount = value(wait.amount, where, context);
  }
  if (kind === "hit") {
    out.match = hit(wait.match, where + " match", context);
    if (wait.timeout !== undefined) out.timeout = value(wait.timeout, where, context);
  }
  return { id: "", kind: "wait", wait: out };
}

function statement(input: unknown, where: string, context: AiContext, own: OwnBlocks, depth: number): Statement {
  if (!isObject(input)) fail(where, "expected a statement object.");
  const kind = oneOf(input.kind, Object.keys(STATEMENT_KEYS), where + " kind");
  const raw = object(input, where, ["kind", ...STATEMENT_KEYS[kind]]);
  const inner = (list: unknown, label: string) => statements(list, where + " " + label, context, own, depth + 1);
  const need = (key: string) => {
    if (raw[key] === undefined) fail(where, kind + " needs " + key + ".");
    return value(raw[key], where + " " + key, context);
  };
  const base = { id: "", kind };
  switch (kind) {
    case "action":
      return actionStatement(raw, where, context);
    case "if":
      return { ...base, test: need("test"), body: inner(raw.body, "body"), else: inner(raw.else, "else") };
    case "repeat":
      return { ...base, count: need("count"), body: inner(raw.body, "body") };
    case "while":
      return { ...base, test: need("test"), body: inner(raw.body, "body") };
    case "wait":
      return waitStatement(raw.wait, where, context);
    case "set":
    case "change":
      return { ...base, name: words(raw.name, where + " name"), value: need("value") };
    case "parallel": {
      const lanes = array(raw.lanes, where + " lanes", false);
      if (lanes.length > 3) fail(where, "at most 3 lanes can run side by side.");
      return { ...base, lanes: lanes.map((lane, i) => inner(lane, "lane " + (i + 1))) };
    }
    case "call": {
      const name = words(raw.name, where + " name");
      const count = own.get(name);
      if (count === undefined) fail(where, "there is no block called " + name + ".");
      const values = array(raw.values, where + " values").map((v) => value(v, where, context));
      if (values.length !== count) fail(where, name + " needs " + count + " values.");
      return { ...base, name, values };
    }
    default:
      return {
        ...base,
        scope: raw.scope === undefined ? "this" : oneOf(raw.scope, ["this", "rule", "all"], where + " scope"),
      };
  }
}

function patternSteps(input: unknown, where: string, context: AiContext): PatternStep[] {
  const steps = array(input, where + " steps", false);
  if (steps.length === 0) fail(where, "a pattern needs at least one step.");
  return steps.map((item, i) => {
    const label = where + " step " + (i + 1);
    const raw = object(item, label, ["match", "together", "min", "max", "gap", "after", "minGap", "optional"]);
    const after = amount(raw.after, label + " after");
    const optional = yes(raw.optional, label + " optional");
    const together = array(raw.together, label + " together");
    if (together.length > 0) {
      if (together.length < 2 || together.length > 3) fail(label, "together needs 2 or 3 hits.");
      const extra = ["min", "max", "gap", "minGap"].filter((k) => Number(raw[k] ?? 0) > (k === "min" ? 1 : 0));
      if (extra.length) fail(label, "a together step cannot use " + extra.join(", ") + ".");
      return { match: {}, together: together.map((m) => hit(m, label, context)), after, optional };
    }
    const min = Math.max(1, Math.round(amount(raw.min, label + " min", 1)));
    const max = Math.round(amount(raw.max, label + " max"));
    if (max > 0 && max < min) fail(label, "max is smaller than min.");
    return {
      match: hit(raw.match, label + " match", context),
      min,
      max,
      gap: amount(raw.gap, label + " gap"),
      after,
      minGap: amount(raw.minGap, label + " minGap"),
      optional,
    };
  });
}

const TRIGGER_KEYS: Record<string, string[]> = {
  pattern: ["pattern"],
  transport: ["event", "number", "name"],
  silence: ["millis"],
  timer: ["millis"],
  key: ["key", "edge", "millis"],
  pedal: ["above", "number"],
  choke: ["match"],
};

function trigger(input: unknown, where: string, context: AiContext): Trigger {
  if (!isObject(input)) fail(where, "expected a trigger object.");
  const type = oneOf(input.type, Object.keys(TRIGGER_KEYS), where + " type");
  const raw = object(input, where, ["type", ...TRIGGER_KEYS[type]]);
  switch (type) {
    case "pattern": {
      const p = object(raw.pattern, where + " pattern", [
        "steps",
        "unit",
        "strict",
        "quietBefore",
        "quietAfter",
        "within",
        "flamMillis",
      ]);
      const pattern: Pattern = {
        steps: patternSteps(p.steps, where, context),
        unit: p.unit === undefined ? "ms" : oneOf(p.unit, ["ms", "beats"], where + " unit"),
        strict: yes(p.strict, where + " strict"),
        quietBefore: amount(p.quietBefore, where + " quietBefore"),
        quietAfter: amount(p.quietAfter, where + " quietAfter"),
        within: amount(p.within, where + " within"),
        flamMillis: amount(p.flamMillis, where + " flamMillis"),
      };
      return { type, pattern };
    }
    case "transport":
      return {
        type,
        event: oneOf(raw.event, context.catalog.events ?? [], where + " event"),
        number: amount(raw.number, where + " number"),
        name: typeof raw.name === "string" ? raw.name : "",
      };
    case "silence":
    case "timer":
      return { type, millis: amount(raw.millis, where + " millis") };
    case "key":
      return {
        type,
        key: words(raw.key, where + " key").replace(/\s+/g, ""),
        edge: raw.edge === undefined ? "down" : oneOf(raw.edge, ["down", "up", "hold"], where + " edge"),
        millis: amount(raw.millis, where + " millis", 800),
      };
    case "pedal":
      return { type, above: yes(raw.above, where + " above", true), number: amount(raw.number, where + " number", 64) };
    default:
      return { type, match: hit(raw.match, where + " match", context) };
  }
}

function scope(input: unknown, where: string, context: AiContext): RuleScope {
  if (input === undefined || input === "all") return { kind: "all" };
  if (input === "this song") {
    const { songPath, songTitle } = context.catalog;
    if (!songPath) fail(where, "no song is open, so a rule cannot be limited to this song.");
    return { kind: "song", path: songPath, label: songTitle };
  }
  const wanted = object(input, where + " scope", ["playlist"]).playlist;
  const lists = context.catalog.playlists ?? [];
  const found = lists.find((list) => list.label.toLowerCase() === String(wanted).trim().toLowerCase());
  if (!found) fail(where, "there is no playlist called " + JSON.stringify(wanted) + ".");
  return { kind: "playlist", playlistId: Number(found.id), label: found.label };
}

const RULE_KEYS = [
  "name",
  "replaces",
  "trigger",
  "condition",
  "actions",
  "cooldown",
  "priority",
  "exclusive",
  "always",
  "enabled",
  "whenRunning",
  "scope",
];

export function readDraft(reply: AiReply, context: AiContext, existing: Program): Draft {
  const body = object(reply.body, "answer", ["explanation", "question", "rules", "blocks", "variables", "version"]);
  const draft: Draft = {
    program: { version: 1, rules: [], blocks: [], variables: [] },
    replaces: {},
    keepScope: [],
  };
  const own: OwnBlocks = new Map(existing.blocks.map((b) => [b.name, b.params.length]));
  const rawBlocks = array(body.blocks, "blocks").map((item, i) => {
    const raw = object(item, "block " + (i + 1), ["name", "params", "body"]);
    const name = words(raw.name, "block " + (i + 1) + " name");
    const params = array(raw.params, name + " params").map((p) => words(p, name + " param"));
    if (params.length > 4) fail(name, "a block can have 4 params at most.");
    own.set(name, params.length);
    return { name, params, body: raw.body };
  });
  draft.program.blocks = rawBlocks.map((b): CustomBlock => ({
    name: b.name,
    params: b.params,
    body: statements(b.body, "block " + b.name, context, own, 1),
  }));
  draft.program.variables = array(body.variables, "variables").map((item, i) => {
    const raw = object(item, "variable " + (i + 1), ["name", "initial"]);
    const initial = raw.initial ?? 0;
    if (!["number", "string", "boolean"].includes(typeof initial))
      fail("variable " + (i + 1), "initial must be plain.");
    return { name: words(raw.name, "variable name"), initial: initial as number | string | boolean };
  });
  const names = new Set<string>();
  draft.program.rules = array(body.rules, "rules").map((item, i) => {
    const raw = object(item, "rule " + (i + 1), RULE_KEYS);
    const name = words(raw.name, "rule " + (i + 1) + " name");
    const where = "rule " + JSON.stringify(name);
    const replaces = typeof raw.replaces === "string" ? raw.replaces.trim() : "";
    const taken = existing.rules.some((r) => r.name === name) && replaces !== name;
    if (names.has(name) || taken) fail(where, "another rule already has this name. To change it, set replaces to it.");
    names.add(name);
    if (replaces && !existing.rules.some((r) => r.name === replaces))
      fail(where, "there is no existing rule called " + JSON.stringify(replaces) + ".");
    if (Object.values(draft.replaces).includes(replaces) && replaces) fail(where, "two rules replace the same rule.");
    const id = "ai" + (i + 1);
    if (replaces) draft.replaces[id] = replaces;
    if (replaces && raw.scope === undefined) draft.keepScope.push(id);
    const actions = statements(raw.actions, where + " actions", context, own, 1);
    if (actions.length === 0) fail(where, "it has no actions, so it would do nothing.");
    const priority = raw.priority === undefined ? 0 : Number(raw.priority);
    if (!Number.isInteger(priority) || priority < -100 || priority > 100) fail(where, "priority is -100 to 100.");
    const rule: Rule = {
      id,
      name,
      enabled: yes(raw.enabled, where + " enabled", true),
      always: yes(raw.always, where + " always"),
      priority,
      exclusive: yes(raw.exclusive, where + " exclusive"),
      cooldown: amount(raw.cooldown, where + " cooldown"),
      whenRunning:
        raw.whenRunning === undefined
          ? "ignore"
          : oneOf(raw.whenRunning, ["ignore", "restart", "again"], where + " whenRunning"),
      scope: scope(raw.scope, where, context),
      trigger: trigger(raw.trigger, where + " trigger", context),
      actions,
    };
    if (raw.condition !== undefined && raw.condition !== null)
      rule.condition = value(raw.condition, where + " condition", context);
    return rule;
  });
  if (draft.program.rules.length + draft.program.blocks.length === 0) fail("answer", "it has no rules.");
  return draft;
}
