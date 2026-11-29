import { test } from "node:test";
import assert from "node:assert/strict";
import { compileMatch, compileWorkspace, parseScope, type BlockState } from "../../src/lib/rule-compile.ts";
import { exampleRule, matchBlock, patternBlock, recordedRule, ruleBlock } from "../../src/lib/rule-build.ts";
import { safeShortcut } from "../../src/lib/rule-blocks.ts";
import { KEYMAP } from "../../src/lib/keymap.ts";

function ids() {
  let n = 0;
  return () => "b" + ++n;
}

const workspace = (...blocks: BlockState[]) => ({ blocks: { blocks } });

test("the example rule compiles to three kicks, then anything else, starting on the next bar", () => {
  const { program, problems, order } = compileWorkspace(workspace(exampleRule(ids())));
  assert.deepEqual(problems, []);
  const [rule] = program.rules;
  assert.equal(rule.trigger.type, "pattern");
  assert.deepEqual(rule.trigger.pattern?.steps, [
    { match: { pads: ["kick"] }, min: 3, max: 3, gap: 600, after: 0, minGap: 0, optional: false },
    { match: { except: ["kick"] }, min: 1, max: 0, gap: 0, after: 1000, minGap: 0, optional: false },
  ]);
  assert.equal(rule.trigger.pattern?.quietBefore, 1000);
  assert.deepEqual(rule.condition, { op: "not", args: [{ op: "read", name: "playing" }] });
  assert.deepEqual(rule.actions[0], { id: rule.actions[0].id, kind: "action", action: "play", args: {}, when: "bar" });
  assert.equal(order[0].steps.length, 2);
});

test("hit blocks survive a round trip", () => {
  for (const match of [
    {},
    { pads: ["snare"] },
    { pads: ["tom1", "tom2"], notes: [60] },
    { except: ["kick", "hh_closed"] },
    { pads: ["snare"], minVelocity: 90 },
    { notes: [38], maxVelocity: 60 },
  ]) {
    const got = compileMatch(matchBlock(match, ids()));
    assert.deepEqual(got, match, JSON.stringify(match));
  }
});

test("either with different velocities and except without pads are explained", () => {
  const id = ids();
  const either: BlockState = {
    type: "hit_either",
    id: "e",
    inputs: {
      A: { block: matchBlock({ pads: ["snare"], minVelocity: 90 }, id) },
      B: { block: matchBlock({ pads: ["kick"] }, id) },
    },
  };
  assert.throws(() => compileMatch(either), /same velocity/);
  const except: BlockState = {
    type: "hit_except",
    id: "x",
    inputs: { A: { block: matchBlock({}, id) }, B: { block: matchBlock({ notes: [40] }, id) } },
  };
  assert.throws(() => compileMatch(except), /must name pads/);
});

test("a rule with a problem is left out and the others keep working", () => {
  const id = ids();
  const empty = ruleBlock({ name: "No steps", trigger: patternBlock({ steps: [] }, id), actions: [] }, id);
  const good = recordedRule({ steps: [{ match: { pads: ["ride"] } }] }, 1, 40, id);
  const loose: BlockState = { type: "a_play", id: "loose" };
  const noWhen: BlockState = { type: "rule", id: "nw", fields: { NAME: "Half made" } };
  const { program, problems } = compileWorkspace(workspace(empty, good, loose, noWhen));
  assert.deepEqual(
    program.rules.map((r) => r.name),
    ["Played pattern 1"],
  );
  assert.equal(problems.length, 3);
  assert.ok(problems.some((p) => /Half made: It needs a block in when/.test(p.text)));
  assert.ok(problems.some((p) => p.id === "loose"));
});

test("switched off blocks are ignored", () => {
  const rule = exampleRule(ids());
  rule.inputs!.DO.block!.disabledReasons = ["MANUALLY_DISABLED"];
  rule.inputs!.IF.block!.enabled = false;
  const { program } = compileWorkspace(workspace(rule));
  assert.deepEqual(program.rules[0].actions, []);
  assert.equal(program.rules[0].condition, undefined);
});

test("logic, waits, variables and blocks of your own compile", () => {
  const id = ids();
  const number = (n: number): BlockState => ({ type: "v_number", id: id(), fields: { NUM: n } });
  const own: BlockState = {
    type: "myblock",
    id: "own",
    fields: { NAME: "cheer", P1: "word", P2: "" },
    inputs: {
      DO: {
        block: {
          type: "a_message",
          id: "m",
          inputs: { ARG_TEXT: { block: { type: "v_var", id: id(), fields: { NAME: "word" } } } },
          fields: { PICK_TONE: "good" },
        },
      },
    },
  };
  const variable: BlockState = {
    type: "variable",
    id: "v",
    fields: { NAME: "rounds" },
    inputs: { VALUE: { shadow: number(2) } },
  };
  const wait: BlockState = {
    type: "do_wait",
    id: "w",
    fields: { UNIT: "seconds" },
    inputs: { AMOUNT: { shadow: number(2) } },
  };
  const call: BlockState = {
    type: "do_call",
    id: "c",
    fields: { NAME: "cheer" },
    inputs: { A1: { block: { type: "v_read_song_title", id: id() } } },
  };
  wait.next = { block: call };
  const loop: BlockState = {
    type: "do_repeat",
    id: "r",
    inputs: { COUNT: { shadow: number(3) }, DO: { block: wait } },
  };
  const mute: BlockState = {
    type: "a_channel_mute",
    id: "cm",
    fields: { PICK_CHANNEL: "click", WHEN: "now" },
    inputs: { ARG_ON: { shadow: { type: "v_bool", id: id(), fields: { BOOL: "false" } } } },
  };
  loop.next = { block: mute };
  const rule = ruleBlock(
    { name: "Practice", trigger: { type: "trig_timer", id: "t", fields: { SECONDS: 30 } }, actions: [loop] },
    id,
  );
  rule.fields = { ...rule.fields, SCOPE: "playlist|4|Gig | set", REST: 1.5 };
  const { program, problems } = compileWorkspace(workspace(rule, own, variable));
  assert.deepEqual(problems, []);
  assert.deepEqual(program.variables, [{ name: "rounds", initial: 2 }]);
  assert.deepEqual(program.blocks[0].params, ["word"]);
  const [repeat, muted] = program.rules[0].actions;
  assert.equal(repeat.kind, "repeat");
  assert.equal(repeat.body?.[0].wait?.kind, "ms");
  assert.equal(repeat.body?.[0].wait?.amount?.op, "mul");
  assert.deepEqual(repeat.body?.[1].values, [{ op: "read", name: "song_title" }]);
  assert.deepEqual(muted.args, { on: { op: "value", value: false }, channel: { op: "value", value: "click" } });
  assert.equal(muted.when, undefined);
  assert.equal(program.rules[0].cooldown, 1500);
  assert.deepEqual(program.rules[0].scope, { kind: "playlist", playlistId: 4, label: "Gig | set" });
  assert.deepEqual(program.rules[0].trigger, { type: "timer", millis: 30000 });
});

test("calling a block that does not exist or is broken is reported", () => {
  const id = ids();
  const call: BlockState = { type: "do_call", id: "c", fields: { NAME: "ghost" } };
  const rule = ruleBlock(
    { name: "Calls", trigger: { type: "trig_silence", id: "s", fields: { SECONDS: 3 } }, actions: [call] },
    id,
  );
  const { program, problems } = compileWorkspace(workspace(rule));
  assert.equal(program.rules.length, 0);
  assert.match(problems[0].text, /no block of your own called ghost/);
});

test("scopes", () => {
  assert.deepEqual(parseScope("all"), { kind: "all" });
  assert.deepEqual(parseScope("song|C:\\a.mp3|A"), { kind: "song", path: "C:\\a.mp3", label: "A" });
  assert.deepEqual(parseScope("playlist|x|y"), { kind: "all" });
});

test("rules are never offered a shortcut that deletes or replaces something", () => {
  const harmful = /\b(delete|remove|recycle|trash|clear|reset|import|export|download|update|restart the audio)\b/i;
  const allowed = KEYMAP.filter((command) => safeShortcut(command.id));
  assert.deepEqual(
    allowed.filter((command) => harmful.test(command.label)).map((command) => command.id),
    [],
  );
  assert.ok(!safeShortcut("library.erase") && !safeShortcut("mixer.scene-update") && safeShortcut("player.play"));
});
