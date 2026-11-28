# Research Evidence & Paper-to-Rule Traceability

Maps every rule in `SKILL.md` and every check in `scripts/audit_context_file.py` to 2025–2026 empirical work. Most entries are **arXiv preprints**, several still under review; treat numbers as directional, not law. Re-verified against the papers on 2026-11-26.

## Core Papers Summary

| Paper | Venue / Date | arXiv ID | Finding used here (and its caveats) |
| :--- | :--- | :--- | :--- |
| **Evaluating AGENTS.md: Are Repository-Level Context Files Helpful for Coding Agents?** (Gloaguen, Mündler, Müller, Raychev, Vechev) | ICLR 2026 | `2602.11988` | Context files do **not** generally raise success and add **>20%** inference cost. LLM-generated files: −0.5% (SWE-bench), −2% (CTXbench). Developer files beat LLM files by ~7% (only significant pair, p=0.038); developer vs none is **not significant** (p=0.21). Instructions in the files are **well followed** (e.g., `uv` used 1.6×/instance when mentioned vs <0.01 otherwise), and repository overviews do not help. Authors: include only non-standard requirements and **"rigorously evaluate before adoption."** |
| **Agent READMEs: An Empirical Study of Context Files for Agentic Coding** (Chatlatanagulchai, Li, Kashiwa, … Adams, Hassan, Iida) | Nov 2025 (v2 Aug 2026) | `2511.12884` | 2,303 files / 1,925 repos. Files "evolve like configuration code through frequent, small additions"; deletions are negligible (median <15 words per commit). Functional content dominates (testing 75.9%, implementation 70.8%, architecture 68.1%); **security 14.8%**, **performance 14.5%** (the Guardrail Gap). |
| **Configuration Smells in AGENTS.md Files** (dos Santos, Costa, Montandon, Silva, Valente) | SCAM 2026 | `2606.15828` | **6 smells** across 100 repos, 91% with at least one: **Lint Leakage** (62%), **Context Bloat** (42%, detected at a **200-line** threshold), **Skill Leakage** (35%), **Conflicting Instructions** (28 instances, 57% detector precision), **Init Fossilization** (24, file never revised after `/init`), **Blind Reference** (16, points to things that don't exist). Prescribed fix: periodic review and moving task-specific rules into skills. |
| **Do Coding Agents Follow AGENTS.md? The Effect of Policy Wording on Instruction Compliance** (Tsuchida et al., NAIST) | Nov 2026, 4-page preprint under review | `2611.04367` | One policy, one sentence per style, 86 tasks / 10 repos. Compliance % (prescriptive / explanatory / conditional / prohibitive): claude-opus-5 78.0 / 77.2 / 64.2 / 70.7; claude-sonnet-5 71.6 / 49.4 / 35.6 / **17.3**; gpt-oss-120b 6.7 / 20.4 / 0.8 / 0.4; Qwen3-Coder-Next ≤1.5% for all styles (**no effect**, p=0.34). Conditional is consistently penalised (~6–36pp vs prescriptive); the best style varies by agent. Style is confounded with the specific sentence. |
| **On the Impact of AGENTS.md Files on the Efficiency of AI Coding Agents** (Lulla et al.) | ICSE JAWs 2026 | `2601.20404` | Targeted files cut median runtime ~28.6% and output tokens ~16.6% on real PRs by reducing blind exploration. |
| **Do Context Files Help Coding Agents? A Two-Agent Ablation Study** (Khatri) | REALM 2026 | `2607.27250` | 288 runs (Claude Code, Codex): context files cannot fix core design limits; keep them to repo-specific operational guidance. |
| **SkillsBench** (Li et al.) | Feb 2026 | `2602.12670` | Human-curated skills +16pp; self-generated skills ~0. Focused modules beat exhaustive docs. |
| **How Many Instructions Can LLMs Follow at Once? (IFScale)** | Jul 2025 | `2507.11538` | Compliance degrades as instruction count grows; earlier instructions are followed more reliably (primacy). |
| **HANDBOOK.md** (Surge AI) | Jul 2026 | `2607.25398` | Over long policies, plausible workspace requests override standing rules and negative constraints get dropped. |
| **Is Progressive Disclosure All You Need for Long-Context Agents?** (He et al.) | REALM 2026 | `2607.17598` | Benefit grows with corpus size; one-level disclosure holds up better than raw navigation. |
| **On the Use of Agentic Coding Manifests** (Chatlatanagulchai et al.) & **Decoding the Configuration of AI Coding Agents** (Santos et al.) | 2025 / 2026 | `2509.14744`, `2511.09268` | Shallow heading hierarchies; manifests act as living config evolved in small commits. |

## Why Edits Need a Change Report

Three findings combine into the main maintenance risk:
- Agents **follow** what the file says (`2602.11988`), so a wrong or contradictory rule is executed, not ignored.
- Files grow **by addition only** (`2511.12884`), so stale and conflicting rules accumulate; contradictions make the agent "pick one arbitrarily" (`2606.15828`).
- Refactors chasing a lint score delete true rules: a style rule is only "leakage" if a real config enforces it.

Hence Mode D and `--baseline`: a removal, a weakening, a lost artifact, a near-duplicate, or an opposite-polarity rule on the same artifact is surfaced to the user before the edit lands.

## Why Human-Authored Files Beat LLM-Generated Files

LLM-generated files summarize visible structure the agent can already inspect; human files capture tacit scar tissue (failed deploys, flaky environments, forbidden paths) anchored to artifacts and consequences (`2602.11988`, `2602.12670`). The measured gain over *no file* is small and not significant, so the case for any file rests on non-discoverable content.

## Rule-to-Check Traceability Matrix

| Principle in `SKILL.md` | Check in `audit_context_file.py` | Source |
| :--- | :--- | :--- |
| 1. Every edit is breaking | `--baseline`: `RULE_REMOVED`, `RULE_WEAKENED`, `ANCHOR_DROPPED`, `DUPLICATE_RULE`, `POSSIBLE_CONFLICT`, `RULE_MOVED` | `2511.12884`, `2602.11988`, `2606.15828` |
| 2–3. Inference filter, artifact grounding | `UNGROUNDED_RULE`, `SMELL_CONTEXT_BLOAT` | `2602.11988`, `2602.12670` |
| 4. Commands first | `PRIMACY_COMMANDS` | `2507.11538`, `2601.20404` |
| 5. Length & hierarchy | `LINE_BUDGET`, `TOKEN_BUDGET`, `BULLET_DENSITY`, `DEEP_HIERARCHY` | `2507.11538`, `2509.14744`, `2606.15828` |
| 6. Wording | `CONDITIONAL_WORDING`, `PROHIBITIVE_WORDING` (info) | `2611.04367` |
| 7. Six smells | `SMELL_LINT_LEAKAGE` / `UNENFORCED_STYLE_RULE`, `SMELL_CONTEXT_BLOAT`, `SMELL_SKILL_LEAKAGE`, `SMELL_CONFLICTING_TOOLING`, `BLIND_REFERENCE`; Init Fossilization is a manual review step | `2606.15828` |
| 8. Guardrail Gap | `GUARDRAIL_GAP` | `2511.12884` |
| 9. Single-level disclosure | `MULTI_HOP_DISCLOSURE`, `BROKEN_LOCAL_LINK` | `2607.17598` |
