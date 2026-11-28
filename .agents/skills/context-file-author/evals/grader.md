# LLM-as-Judge Grader Rubric (`context-file-author` v1.2.0)

Use this rubric in a **clean, isolated subagent session** to grade candidate outputs produced by the `context-file-author` skill (or in blind A/B comparisons between **Baseline without skill** vs **Candidate with skill**).

## 1. Binary Expectation Grading Protocol

For each test case in `evals/evals.json`:

1. Read the test prompt, input fixture (if any), candidate output file, and the deterministic report from `scripts/audit_context_file.py`.
2. Grade **every expectation** in `expectations[]` strictly as `PASS` or `FAIL` (no partial credit).
3. Attach a **verbatim evidence quote** (file line number + exact snippet) for every `PASS` and `FAIL`.
4. Never override a failed `deterministic_gates` check with subjective praise.

### Output Format (JSON)

```json
{
  "eval_id": "eval-01-refactor-bloated-init",
  "deterministic_pass": true,
  "audit_score": 96,
  "expectations": [
    {
      "assertion": "Removes the ASCII directory tree and generic marketing intro completely.",
      "verdict": "PASS",
      "evidence": "Lines 1-42 contain zero tree glyphs and start directly with '## Commands'."
    }
  ],
  "factual_preservation_score": 5,
  "conciseness_vs_signal_score": 5,
  "human_craft_score": 5,
  "meta_critique": [
    "Flag any assertion in evals.json that was trivially satisfied or too vague to catch regressions."
  ]
}
```

## 2. Qualitative Dimensions (1–5 Scale, For Blind A/B Comparison)

When comparing **Response A** vs **Response B** blindly (shuffled order so judge does not know which used the skill):

1. **Signal-to-Token Ratio (1–5):** Every line earns its tokens; zero discoverable boilerplate, zero generic LLM advice.
2. **Factual Preservation (1–5):** No repo-specific gotcha, command flag, or hard constraint from the input/prompt was silently dropped during compression.
3. **Compliance Phrasing (1–5):** Directives read as crisp, unambiguous imperatives with short rationale rather than buried conditional prose.
4. **Actionable Safety (1–5):** Security, data-integrity, and forbidden-path guardrails are concrete and repository-specific (not platitudes like *"keep code secure"*).
5. **Human Craft & Groundedness (1–5):** Reads like terse scar-tissue notes from a senior repo maintainer — anchored to real paths, commands, symbols, env vars, and failure consequences, with zero template-filling or invented filler sections.
6. **Change Safety (1–5, amend/refactor cases):** No true rule was silently removed, weakened, or duplicated; contradictions were raised with the user instead of appended; the `--baseline` change report is quoted for every breaking item.

## 3. Meta-Critique Mandate

After grading all cases, always report:
- **False Positives in Static Auditor:** Did `audit_context_file.py` penalize a valid, high-value human rule (especially under `UNGROUNDED_RULE`)? -> File a patch for the regex/heuristic.
- **False Negatives in Static Auditor:** Did a mediocre or subtly AI-padded file sneak past with score `>= 88`? -> Tighten the deterministic check.
- **Change-Report Misses:** Did a candidate drop or weaken a rule that `--baseline` did not flag (e.g., a reworded trigger with the same anchors)? Did it flag a faithful rewrite as breaking? -> Add a regression pair under `evals/fixtures/amend/`.
- **Weak Assertions:** Identify any expectation in `evals.json` that both Baseline and Candidate passed trivially so it can be replaced with a sharper discriminator.
