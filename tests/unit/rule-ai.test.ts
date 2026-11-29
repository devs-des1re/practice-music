import { test } from "node:test";
import assert from "node:assert/strict";
import { compileWorkspace, type Program, type WorkspaceState } from "../../src/lib/rule-compile.ts";
import { exampleRule, programBlocks } from "../../src/lib/rule-build.ts";
import { askText, parseReply, readDraft, rulesForPrompt, systemPrompt, type AiContext } from "../../src/lib/rule-ai.ts";
import { describeProgram } from "../../src/lib/rule-describe.ts";
import type { ActionShape, ArgShape } from "../../src/lib/rule-blocks.ts";

function ids() {
  let n = 0;
  return () => "b" + ++n;
}

const arg = (name: string, kind: string, more: Partial<ArgShape> = {}): ArgShape => ({
  name,
  label: name,
  kind,
  number: 0,
  text: "",
  on: true,
  choices: [],
  source: "",
  ...more,
});

const action = (name: string, timed: boolean, args: ArgShape[] = []): ActionShape => ({
  name,
  label: name.replace("_", " "),
  group: "Song",
  timed,
  args,
});

const context: AiContext = {
  catalog: {
    actions: [
      action("play", true),
      action("speed", true, [arg("percent", "number", { number: 100 })]),
      action("channel_mute", false, [
        arg("channel", "choice", { source: "channels", text: "song" }),
        arg("on", "bool"),
      ]),
      action("message", false, [
        arg("text", "text", { text: "Ready" }),
        arg("tone", "choice", { choices: ["info", "good"], text: "info" }),
      ]),
      action("shortcut", false, [arg("command", "choice", { source: "commands", text: "player.play" })]),
    ],
    reads: [
      { name: "playing", label: "the song is playing", kind: "bool", arg: "" },
      { name: "speed", label: "speed percent", kind: "number", arg: "" },
      { name: "channel_level", label: "level of channel", kind: "number", arg: "channels" },
      { name: "hits", label: "hits on a pad", kind: "number", arg: "pads" },
    ],
    events: ["play", "bar"],
    channels: ["song", "click"],
    parts: ["drums"],
    pads: [
      { id: "kick", label: "Kick" },
      { id: "snare", label: "Snare" },
      { id: "crash1", label: "Crash 1" },
    ],
    playlists: [{ id: "7", label: "Gig set" }],
    songPath: "C:\\Music\\a.mp3",
    songTitle: "Song A",
  },
  shortcuts: [{ id: "player.play", label: "Play or pause" }],
};

const empty: Program = { version: 1, rules: [], blocks: [], variables: [] };

function build(program: Program) {
  const built = programBlocks(program, context.catalog, ids());
  const blocks = [...built.variables, ...built.blocks, ...built.rules];
  return compileWorkspace({ blocks: { blocks } } as WorkspaceState);
}

function comparable(program: Program): unknown {
  return JSON.parse(
    JSON.stringify(program, (key, found) => (key === "id" || (key === "else" && !found?.length) ? undefined : found)),
  );
}

const rich = {
  explanation: "Practice helper.",
  variables: [{ name: "rounds", initial: 0 }],
  blocks: [
    {
      name: "cheer",
      params: ["word"],
      body: [{ kind: "action", action: "message", args: { text: { op: "var", name: "word" }, tone: "good" } }],
    },
  ],
  rules: [
    {
      name: "Speed up",
      scope: { playlist: "gig SET" },
      cooldown: 1500,
      priority: 5,
      exclusive: true,
      whenRunning: "restart",
      trigger: {
        type: "pattern",
        pattern: {
          quietBefore: 1000,
          strict: true,
          steps: [
            { match: { pads: ["kick", "snare"], minVelocity: 80 }, min: 2, max: 2, gap: 500 },
            { together: [{ pads: ["kick"] }, { pads: ["crash1"] }], after: 800 },
            { match: { except: ["kick"] }, after: 900 },
          ],
        },
      },
      condition: {
        op: "and",
        args: [
          { op: "not", args: [{ op: "read", name: "playing" }] },
          { op: "lt", args: [{ op: "read", name: "speed" }, 100] },
          { op: "gt", args: [{ op: "read", name: "hits", value: "kick", args: [3] }, 1] },
          { op: "ge", args: [{ op: "read", name: "channel_level", value: "click" }, -60] },
        ],
      },
      actions: [
        {
          kind: "action",
          action: "speed",
          args: { percent: { op: "add", args: [{ op: "read", name: "speed" }, 5] } },
          when: "bar",
        },
        { kind: "wait", wait: { kind: "ms", amount: 2000 } },
        { kind: "wait", wait: { kind: "ms", amount: 250 } },
        { kind: "wait", wait: { kind: "next_bar" } },
        { kind: "wait", wait: { kind: "hit", match: { pads: ["crash1"] }, timeout: 5 } },
        {
          kind: "if",
          test: { op: "between", args: [{ op: "var", name: "rounds" }, 0, 3] },
          body: [{ kind: "change", name: "rounds", value: 1 }],
          else: [{ kind: "set", name: "rounds", value: 0 }],
        },
        {
          kind: "repeat",
          count: 3,
          body: [{ kind: "call", name: "cheer", values: [{ op: "join", args: ["a", "b", "c", "d"] }] }],
        },
        {
          kind: "parallel",
          lanes: [
            [{ kind: "action", action: "channel_mute", args: { channel: "click", on: false } }],
            [{ kind: "stop", scope: "rule" }],
          ],
        },
        { kind: "action", action: "shortcut", args: { command: "player.play" } },
      ],
    },
    {
      name: "Pedal",
      scope: "this song",
      trigger: { type: "pedal", above: false, number: 20 },
      actions: [{ kind: "action", action: "play" }],
    },
    {
      name: "Bar four",
      trigger: { type: "transport", event: "bar", number: 4 },
      actions: [{ kind: "action", action: "play" }],
    },
    {
      name: "Switch",
      trigger: { type: "key", key: "Page Down", edge: "hold", millis: 900 },
      actions: [{ kind: "action", action: "play" }],
    },
    { name: "Quiet", trigger: { type: "silence", millis: 4500 }, actions: [{ kind: "action", action: "play" }] },
    {
      name: "Choke",
      trigger: { type: "choke", match: { pads: ["crash1"] } },
      actions: [{ kind: "action", action: "play" }],
    },
  ],
};

test("what the AI writes becomes blocks that mean the same thing", () => {
  const draft = readDraft(parseReply(JSON.stringify(rich)), context, empty);
  const compiled = build(draft.program);
  assert.deepEqual(compiled.problems, []);
  const got = comparable(compiled.program) as Program;
  const want = comparable(draft.program) as Program;
  assert.equal(got.rules.length, 6);
  assert.deepEqual(
    got.rules.map((r) => r.scope),
    want.rules.map((r) => r.scope),
  );
  assert.deepEqual(
    got.rules.map((r) => r.trigger.type),
    want.rules.map((r) => r.trigger.type),
  );
  assert.deepEqual(got.variables, want.variables);
  assert.equal(got.rules[0].cooldown, 1500);
  assert.equal(got.rules[0].whenRunning, "restart");
  assert.equal(got.rules[3].trigger.key, "PageDown");
  const again = build(compiled.program);
  assert.deepEqual(comparable(again.program), got);
  const text = describeProgram(compiled.program, context)
    .flatMap((r) => [r.name, ...r.lines])
    .join("\n");
  assert.match(text, /When you play 2 x Kick or Snare \(velocity 80 to 127\) \(repeats within 500 ms\)/);
  assert.match(text, /speed \(percent speed percent plus 5\), on the next bar/);
  assert.match(text, /Only if not \(the song is playing\) and \(speed percent is less than 100\) and /);
  assert.ok(text.includes("  wait 2 s\n  wait 250 ms\n  wait for the next bar"));
  assert.match(text, /Play or pause/);
  assert.match(text, /only for Gig set/);
});

test("the example rule survives going to blocks and back", () => {
  const first = compileWorkspace({ blocks: { blocks: [exampleRule(ids())] } }).program;
  const again = build(first);
  assert.deepEqual(again.problems, []);
  assert.deepEqual(comparable(again.program), comparable(first));
});

test("current rules can be sent back unchanged, without file paths", () => {
  const draft = readDraft(parseReply(JSON.stringify(rich)), context, empty);
  const program = build(draft.program).program;
  const sent = rulesForPrompt(program);
  assert.ok(!sent.includes("a.mp3") && !sent.includes('"id"') && sent.includes('"scope":"rule"'));
  const body = JSON.parse(sent) as { rules: Record<string, unknown>[] };
  const returned = { rules: [{ ...body.rules[1], replaces: "Pedal" }] };
  const changed = readDraft(parseReply(JSON.stringify(returned)), context, program);
  assert.deepEqual(changed.replaces, { ai1: "Pedal" });
  assert.deepEqual(changed.keepScope, ["ai1"]);
  assert.equal(rulesForPrompt(empty), "");
  assert.equal(askText(" go ", ""), "Request:\ngo");
});

test("anything the app does not have is explained instead of dropped", () => {
  const rule = (more: object) =>
    JSON.stringify({
      rules: [
        { name: "R", trigger: { type: "timer", millis: 1000 }, actions: [{ kind: "action", action: "play" }], ...more },
      ],
    });
  const cases: [object, RegExp][] = [
    [{ times: 3 }, /unknown field times/],
    [{ actions: [{ kind: "action", action: "delete_song" }] }, /"delete_song" is not one of/],
    [{ actions: [{ kind: "action", action: "shortcut", args: { command: "library.erase" } }] }, /library.erase/],
    [{ actions: [{ kind: "action", action: "play", args: { loud: true } }] }, /unknown field loud/],
    [{ actions: [{ kind: "action", action: "message", when: "bar" }] }, /cannot be set to the next beat or bar/],
    [{ actions: [] }, /no actions/],
    [{ actions: [{ kind: "run", code: "x" }] }, /"run" is not one of/],
    [{ trigger: { type: "pattern", pattern: { steps: [{ match: { pads: ["cowbell"] } }] } } }, /"cowbell"/],
    [{ trigger: { type: "pattern", pattern: { steps: [{ match: {}, count: 3 }] } } }, /unknown field count/],
    [{ condition: { op: "eval", args: [] } }, /not an operation/],
    [{ condition: { op: "read", name: "password" } }, /"password" is not one of/],
    [{ scope: { playlist: "Nope" } }, /no playlist called/],
    [{ replaces: "Other" }, /no existing rule/],
  ];
  for (const [more, expected] of cases) {
    assert.throws(() => readDraft(parseReply(rule(more)), context, empty), expected, JSON.stringify(more));
  }
  assert.throws(() => readDraft(parseReply('{"rules": []}'), context, empty), /no rules/);
});

test("a reply is found inside fences or chatter, and a question is passed on", () => {
  assert.equal(parseReply('Sure!\n```json\n{"question":"Which drum?"}\n```').question, "Which drum?");
  assert.equal(parseReply('Here: {"explanation":"x","rules":[{}]} done').explanation, "x");
  assert.throws(() => parseReply("I cannot do that"), /did not contain a JSON object/);
  assert.throws(() => parseReply("{bad json}"), /could not be read/);
});

test("the instructions list what the app really has, without file paths", () => {
  const prompt = systemPrompt(context);
  for (const wanted of ["- kick: Kick", "- play: play", "player.play: Play or pause", "- Gig set", "Open song: Song A"])
    assert.ok(prompt.includes(wanted), wanted);
  assert.ok(!prompt.includes("a.mp3"));
});
