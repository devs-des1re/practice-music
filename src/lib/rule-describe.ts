import type { Expr, HitMatch, Pattern, Program, Rule, Statement, Trigger } from "./rule-compile";
import type { CatalogShape, Choice } from "./rule-blocks";

export interface Words {
  catalog: CatalogShape;
  shortcuts: Choice[];
}

export interface RuleSummary {
  name: string;
  lines: string[];
}

const OPERATORS: Record<string, string> = {
  eq: " is ",
  ne: " is not ",
  lt: " is less than ",
  gt: " is more than ",
  le: " is at most ",
  ge: " is at least ",
  add: " plus ",
  sub: " minus ",
  mul: " times ",
  div: " divided by ",
  mod: " remainder of ",
  and: " and ",
  or: " or ",
};

function pad(words: Words, id: string): string {
  return (words.catalog.pads ?? []).find((p) => p.id === id)?.label ?? id;
}

export function hitText(match: HitMatch, words: Words): string {
  const names = [...(match.pads ?? []).map((p) => pad(words, p)), ...(match.notes ?? []).map((n) => "MIDI note " + n)];
  let out = names.join(" or ") || "any pad";
  if (match.except?.length) out += " except " + match.except.map((p) => pad(words, p)).join(", ");
  if (match.minVelocity || match.maxVelocity)
    out += " (velocity " + (match.minVelocity || 1) + " to " + (match.maxVelocity || 127) + ")";
  return out;
}

export function valueText(expr: Expr | undefined, words: Words): string {
  if (!expr) return "";
  const args = (expr.args ?? []).map((a) => valueText(a, words));
  if (expr.op === "value") return typeof expr.value === "string" ? '"' + expr.value + '"' : String(expr.value);
  if (expr.op === "var") return expr.name ?? "";
  if (expr.op === "read") {
    const spec = (words.catalog.reads ?? []).find((r) => r.name === expr.name);
    const about = expr.value ? " " + (spec?.arg === "pads" ? pad(words, String(expr.value)) : expr.value) : "";
    if (spec?.arg === "pads") return "hits on" + (about || " any pad") + " in the last " + args[0] + " s";
    return (spec?.label ?? expr.name ?? "") + about;
  }
  if (expr.op === "not") return "not (" + args[0] + ")";
  const between = OPERATORS[expr.op];
  if (between) {
    const grouped = (inner: Expr) =>
      !!OPERATORS[inner.op] && !(inner.op === expr.op && ["and", "or"].includes(inner.op));
    return args.map((a, i) => (grouped(expr.args![i]) ? "(" + a + ")" : a)).join(between);
  }
  return expr.op + " (" + args.join(", ") + ")";
}

function time(value: number | undefined, unit: string | undefined): string {
  return value + (unit === "beats" ? " beats" : " ms");
}

function waitText(wait: NonNullable<Statement["wait"]>, words: Words): string {
  if (wait.kind === "next_beat" || wait.kind === "next_bar") return "wait for the next " + wait.kind.slice(5);
  if (wait.kind === "hit") {
    const limit = wait.timeout ? ", giving up after " + valueText(wait.timeout, words) + " s" : "";
    return "wait for " + hitText(wait.match ?? {}, words) + limit;
  }
  const amount = wait.amount;
  if (wait.kind === "beats") return "wait " + valueText(amount, words) + " beats";
  const times = amount?.op === "mul" ? amount.args?.[1] : undefined;
  if (times?.op === "value" && times.value === 1000) return "wait " + valueText(amount!.args![0], words) + " s";
  return "wait " + valueText(amount, words) + " ms";
}

function patternText(pattern: Pattern, words: Words): string {
  const steps = pattern.steps.map((step) => {
    const unit = pattern.unit;
    if (step.together?.length) return step.together.map((m) => hitText(m, words)).join(" together with ");
    const min = step.min ?? 1;
    const max = step.max ?? 0;
    let count = min + "";
    if (max === 0) count = "at least " + min;
    else if (max !== min) count = min + " to " + max;
    const extra = [];
    if (step.gap) extra.push("repeats within " + time(step.gap, unit));
    if (step.after) extra.push("within " + time(step.after, unit) + " of the step before");
    if (step.minGap) extra.push("at least " + time(step.minGap, unit) + " apart");
    if (step.optional) extra.push("optional");
    const detail = extra.length ? " (" + extra.join(", ") + ")" : "";
    return count + " x " + hitText(step.match, words) + detail;
  });
  const rules = [];
  if (pattern.quietBefore) rules.push(time(pattern.quietBefore, pattern.unit) + " of quiet first");
  if (pattern.quietAfter) rules.push(time(pattern.quietAfter, pattern.unit) + " of quiet after");
  if (pattern.within) rules.push("all within " + time(pattern.within, pattern.unit));
  if (pattern.strict) rules.push("no other hits in between");
  return "you play " + steps.join(", then ") + (rules.length ? ", with " + rules.join(", ") : "");
}

function triggerText(trigger: Trigger, words: Words): string {
  switch (trigger.type) {
    case "pattern":
      return patternText(trigger.pattern!, words);
    case "pedal":
      return "the hi-hat pedal goes " + (trigger.above ? "above " : "below ") + trigger.number;
    case "choke":
      return "you choke " + hitText(trigger.match ?? {}, words);
    case "key": {
      const held = trigger.edge === "hold" ? " held for " + trigger.millis + " ms" : "";
      return "the key " + trigger.key + (held || (trigger.edge === "up" ? " is let go" : " is pressed"));
    }
    case "transport":
      return (
        "the song event " +
        trigger.event +
        (trigger.number ? " number " + trigger.number : "") +
        (trigger.name ? " named " + trigger.name : "")
      );
    case "silence":
      return "there are no hits for " + (trigger.millis ?? 0) / 1000 + " s";
    default:
      return "every " + (trigger.millis ?? 0) / 1000 + " s";
  }
}

function actionText(statement: Statement, words: Words): string {
  const spec = (words.catalog.actions ?? []).find((a) => a.name === statement.action);
  const args = (spec?.args ?? [])
    .filter((arg) => statement.args?.[arg.name])
    .map((arg) => {
      const found = statement.args![arg.name];
      if (arg.source === "commands")
        return words.shortcuts.find((c) => c.id === found.value)?.label ?? String(found.value);
      return arg.label + " " + (arg.kind === "choice" ? String(found.value) : valueText(found, words));
    });
  const when = statement.when && statement.when !== "now" ? ", on the next " + statement.when : "";
  return (spec?.label ?? statement.action) + (args.length ? " (" + args.join(", ") + ")" : "") + when;
}

function statementLines(list: Statement[] | undefined, words: Words, indent: string): string[] {
  const out: string[] = [];
  const inner = (body: Statement[] | undefined) => out.push(...statementLines(body, words, indent + "  "));
  for (const s of list ?? []) {
    const say = (text: string) => out.push(indent + text);
    if (s.kind === "action") say(actionText(s, words));
    else if (s.kind === "if") {
      say("if " + valueText(s.test, words) + ":");
      inner(s.body);
      if (s.else?.length) {
        say("otherwise:");
        inner(s.else);
      }
    } else if (s.kind === "repeat" || s.kind === "while") {
      say(
        s.kind === "repeat"
          ? "repeat " + valueText(s.count, words) + " times:"
          : "while " + valueText(s.test, words) + ":",
      );
      inner(s.body);
    } else if (s.kind === "wait") say(waitText(s.wait!, words));
    else if (s.kind === "set") say("set " + s.name + " to " + valueText(s.value, words));
    else if (s.kind === "change") say("change " + s.name + " by " + valueText(s.value, words));
    else if (s.kind === "parallel") {
      say("at the same time:");
      (s.lanes ?? []).forEach((lane, i) => {
        if (i > 0) say("and:");
        inner(lane);
      });
    } else if (s.kind === "call")
      say("run your block " + s.name + " " + (s.values ?? []).map((v) => valueText(v, words)).join(", "));
    else say(s.scope === "all" ? "stop every rule" : s.scope === "rule" ? "stop this rule" : "stop here");
  }
  return out;
}

function ruleLines(rule: Rule, words: Words): string[] {
  const lines = ["When " + triggerText(rule.trigger, words)];
  if (rule.condition) lines.push("Only if " + valueText(rule.condition, words));
  lines.push("Do:", ...statementLines(rule.actions, words, "  "));
  const extra = [];
  if (rule.scope.kind !== "all") extra.push("only for " + (rule.scope.label || "this song"));
  if (rule.cooldown) extra.push("rests " + rule.cooldown / 1000 + " s");
  if (rule.priority) extra.push("priority " + rule.priority);
  if (rule.exclusive) extra.push("takes the hit from lower rules");
  if (rule.always) extra.push("works even when not armed");
  if (!rule.enabled) extra.push("switched off");
  if (rule.whenRunning !== "ignore")
    extra.push(rule.whenRunning === "restart" ? "starts over if running" : "can run twice");
  if (extra.length) lines.push("Also: " + extra.join(", "));
  return lines;
}

export function describeProgram(program: Program, words: Words): RuleSummary[] {
  const rules = program.rules.map((rule) => ({ name: rule.name, lines: ruleLines(rule, words) }));
  const own = program.blocks.map((block) => ({
    name: "Your block " + block.name + (block.params.length ? " (" + block.params.join(", ") + ")" : ""),
    lines: statementLines(block.body, words, ""),
  }));
  const variables = program.variables.length
    ? [{ name: "Variables", lines: program.variables.map((v) => v.name + " starts as " + String(v.initial)) }]
    : [];
  return [...rules, ...own, ...variables];
}
