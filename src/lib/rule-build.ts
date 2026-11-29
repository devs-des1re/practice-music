import type { BlockState, HitMatch, Pattern, PatternStep } from "./rule-compile";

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
