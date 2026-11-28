---
name: context-file-author
description: >-
  Author, audit, amend, refactor, and iteratively improve repository-level AI
  coding agent context files (CLAUDE.md, AGENTS.md, GEMINI.md) using
  evidence-backed principles from 2025–2026 empirical papers. Activate when the
  user asks to write, review, trim, fix, standardize, or add/change/remove a
  rule in a project's CLAUDE.md, AGENTS.md, or GEMINI.md, replace an
  auto-generated /init file, or run/improve the context-file evaluation suite.
  Also activate before an agent edits one of these files on its own initiative
  mid-task. Do NOT activate for user-facing README.md docs, linter/CI configs,
  or regular application source edits.
---

# Context File Author (`CLAUDE.md` / `AGENTS.md`)

Author and maintain lean, human-grade repository context files grounded in empirical coding-agent research.

## Core Principles (defaults — tell the user when you deviate and why)

1. **Every edit is a breaking change for every future session.** Agents follow these files closely (`arXiv:2602.11988`), and files grow almost only by addition; median deletion is under 15 words per commit (`arXiv:2511.12884`). Never append, delete, or reword a rule silently: diff it against the previous version and get the user's OK for every removal or weakening (Mode D).
2. **Apply the Inference Filter & Refuse Template-Filling.** Exclude anything discoverable from manifests or directory listings; repository overviews did not help agents (`arXiv:2602.11988`). Omit any template section without verified repo-specific facts.
3. **Write Scar-Tissue Notes, Not AI Summaries.** Anchor every rule to a concrete artifact (path, command, symbol, env var, numeric bound) plus the failure consequence when non-obvious. Delete abstract filler unless it names exact modules and contracts.
4. **Put Exact Commands and Critical Invariants First** (`arXiv:2507.11538`, `arXiv:2601.20404`).
5. **Cap Length and Hierarchy Depth.** Root file `<= 150` lines (ideally 25–100), H1–H2 only (`arXiv:2507.11538`, `arXiv:2509.14744`).
6. **Word rules as "Do Y [instead of X] because Z".** In one study (one policy, one sentence per style), conditional `If you modify X, do Y` was followed ~6–36pp less than prescriptive, and bare `Never X` dropped to 17% on one model vs 72% prescriptive (`arXiv:2611.04367`). When rewriting a conditional, keep its trigger (X) word-for-word: `Run Y after every X change`.
7. **Eliminate the 6 Configuration Smells (`arXiv:2606.15828`).**
   - **Lint Leakage:** delete style prose *only* when the auditor reports it enforced by a real config. `UNENFORCED_STYLE_RULE` means keep it, or add the lint rule first.
   - **Context Bloat:** directory trees, README intros, tech-stack lists.
   - **Skill Leakage:** generic truisms (*"write clean code"*), and task-specific rules that belong in a skill.
   - **Conflicting Instructions:** mixed package managers, contradictory rules on the same artifact.
   - **Blind Reference:** scripts, make targets, or paths that do not exist.
   - **Init Fossilization:** an `/init` file never revised since; review it against real agent mistakes.
8. **Close the Guardrail Gap (`arXiv:2511.12884`).** State repo-specific security, data-integrity, and forbidden-path boundaries, phrased with the safe alternative.
9. **Use Single-Level Progressive Disclosure (`arXiv:2607.17598`).** Move long runbooks into leaf docs or skills linked directly from the root; no `root -> A -> B` chains.
10. **Respect Human-Owned Rules.** A line or section marked `<!-- keep: reason -->` holds knowledge the code cannot show (incidents, team decisions, drafts). Never reword, move, or delete it; the auditor skips style deductions there and reports any change as breaking `PINNED_RULE_CHANGED`. Suggest improvements to its owner instead. For an unmarked vague rule, ask the owner what it refers to before cutting it.
11. **Evolve via Error-Driven Patching.** Add a rule only for a concrete, observed mistake or an explicit user request. Prefer, in order: editing an existing rule, a mechanical check (lint rule, hook, test, CI), a leaf doc, and only then a new root bullet.

## Workflows

### Mode A: Author a New Context File from Scratch

1. **Verify real tooling:** read `Makefile`, `package.json`, `go.mod`, `pyproject.toml`, linter configs, CI configs.
2. **Mine scar tissue:** inspect recent `fix`/`revert`/`hotfix` commits (`git log --oneline -n 40`).
3. **Interview the owner (3–5 questions)** about what code cannot show: what broke before, what agents keep getting wrong, what must never be touched, which docs are drafts or outdated. Write each answer as a rule and mark it `<!-- keep: <source> -->` when the user wants it protected.
4. **Draft terse, artifact-anchored rules** from [template-minimal.md](./resources/template-minimal.md); delete sections without verified facts.
5. **Audit** until score `>= 85` with `0` criticals:
   ```bash
   python3 .agents/skills/context-file-author/scripts/audit_context_file.py <path> --strict --min-score 85
   ```

### Mode B: Audit & Refactor an Existing (or `/init`-Generated) File

1. **Snapshot first:** note the git revision (`HEAD`), or copy an untracked file to a scratch path.
2. Ask the same interview questions as Mode A step 3 when the file has no human-owned (`<!-- keep -->`) rules yet.
3. Run the auditor; strip each flagged smell, but obey the verdict on style rules (`SMELL_LINT_LEAKAGE` = delete, `UNENFORCED_STYLE_RULE` = keep).
4. Fact-check what the auditor cannot: every count, route/entity list, and "does / does not" claim against the code, and every feature added since `STALE_CONTEXT`'s date. Fix a stale claim in place; ask the owner when the code and the file disagree on purpose.
5. Rewrite conditional bullets per Principle 6, keeping every trigger.
6. Offload runbooks longer than ~15 lines into leaf docs linked one level from the root.
7. Run the change report and walk the user through every breaking item before finishing:
   ```bash
   python3 .agents/skills/context-file-author/scripts/audit_context_file.py <path> --strict --min-score 85 --baseline HEAD
   ```
   The score is a lint signal, not a goal: never delete a true, unenforced rule or a human-owned rule to raise it.

### Mode D: Amend an Existing File (add / change / remove one rule)

Use this for every mid-task edit, including edits you were about to make on your own initiative.

1. **Justify before editing.** Tell the user:
   - **Source:** the observed incident or the user's request (*"might help"* is not a source).
   - **Overlap:** `rg` the file for the rule's artifacts; quote each existing rule that touches them.
   - **Blast radius:** which future tasks behave differently.
   - **Placement:** why it cannot be an edit to an existing rule, a lint/hook/test, or a leaf doc.
2. **Stop and ask the user** if the new rule contradicts an existing one or touches a `<!-- keep -->` rule; do not append both.
3. **Edit minimally:** change the existing rule in place rather than adding a near-duplicate; keep unrelated lines byte-identical.
4. **Run the change report** (`--baseline HEAD` or the scratch copy). Resolve every `POSSIBLE_CONFLICT` and `DUPLICATE_RULE`; list every `RULE_REMOVED`, `RULE_WEAKENED`, and `ANCHOR_DROPPED` to the user. Pass `--accept-breaking` only after the user approves them.
5. **Show the diff and stop.** Do not commit unless the user asks.

### Mode C: Evaluate & Continuously Improve This Skill

1. Read [IMPROVEMENT_LOOP.md](./evals/IMPROVEMENT_LOOP.md) and [evals.json](./evals/evals.json).
2. Run the self-test first:
   ```bash
   python3 .agents/skills/context-file-author/evals/run_eval.py --self-test
   ```
3. Run clean-context A/B benchmarks (Baseline vs Skill), grade with [grader.md](./evals/grader.md), record iterations in `evals/history.jsonl`.

## References (Single-Level Only)

- Research basis, caveats & paper-to-rule traceability: [research-evidence.md](./references/research-evidence.md)
- Copy-ready minimal template & human-vs-AI examples: [template-minimal.md](./resources/template-minimal.md)
- Deterministic auditor, scorer & change report: [audit_context_file.py](./scripts/audit_context_file.py)
- Eval cases & trigger tests: [evals.json](./evals/evals.json)
- LLM-as-judge grading rubric: [grader.md](./evals/grader.md)
- Continuous improvement SOP: [IMPROVEMENT_LOOP.md](./evals/IMPROVEMENT_LOOP.md)
