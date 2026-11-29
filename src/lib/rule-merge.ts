import type { BlockState, Compiled, Program, WorkspaceState } from "./rule-compile";
import type { BuiltBlocks } from "./rule-build";
import type { Draft } from "./rule-ai";
import type { CatalogShape, Choice } from "./rule-blocks";
import type { RuleSummary } from "./rule-describe";

export interface Snapshot {
  catalog: CatalogShape;
  shortcuts: Choice[];
  state: WorkspaceState;
  newId: () => string;
  armed: boolean;
}

export interface Proposal {
  built: BuiltBlocks;
  draft: Draft;
  explanation: string;
  summary: RuleSummary[];
}

export interface Placement {
  block: BlockState;
  replaces: string;
}

export function topName(block: BlockState): string {
  return String(block.fields?.NAME ?? "").trim();
}

export function placements(existing: BlockState[], draft: Draft, built: BuiltBlocks): Placement[] {
  const named = (type: string, name: string) =>
    existing.find((b) => b.type === type && topName(b) === name && !!name)?.id ?? "";
  const rules = built.rules.map((block, i) => {
    const source = draft.program.rules[i].id;
    const old = draft.replaces[source] ? named("rule", draft.replaces[source]) : "";
    const previous = existing.find((b) => b.id === old);
    if (previous && draft.keepScope.includes(source))
      block.fields = { ...block.fields, SCOPE: previous.fields?.SCOPE ?? "all" };
    return { block, replaces: old };
  });
  const others = [...built.variables, ...built.blocks].map((block) => ({
    block,
    replaces: named(block.type, topName(block)),
  }));
  return [...others, ...rules];
}

export function mergedBlocks(existing: BlockState[], placed: Placement[]): BlockState[] {
  const gone = new Set(placed.map((p) => p.replaces).filter(Boolean));
  return [...existing.filter((b) => !gone.has(b.id)), ...placed.map((p) => p.block)];
}

export interface Merged {
  program: Program;
  problems: string[];
}

export function checkMerged(
  state: WorkspaceState,
  draft: Draft,
  built: BuiltBlocks,
  compile: (state: WorkspaceState) => Compiled,
): Merged {
  const existing = state.blocks?.blocks ?? [];
  const known = new Set(compile(state).problems.map((p) => p.id));
  const compiled = compile({ blocks: { blocks: mergedBlocks(existing, placements(existing, draft, built)) } });
  const problems = compiled.problems.filter((p) => !known.has(p.id)).map((p) => p.text);
  return { program: compiled.program, problems };
}

export function newPart(merged: Merged, built: BuiltBlocks): Program {
  const ids = new Set(built.rules.map((b) => b.id));
  const own = new Set(built.blocks.map(topName));
  const variables = new Set(built.variables.map(topName));
  return {
    version: 1,
    rules: merged.program.rules.filter((rule) => ids.has(rule.id)),
    blocks: merged.program.blocks.filter((block) => own.has(block.name)),
    variables: merged.program.variables.filter((v) => variables.has(v.name)),
  };
}
