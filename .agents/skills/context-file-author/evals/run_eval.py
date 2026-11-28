#!/usr/bin/env python3
"""Eval runner & regression tracker for the context-file-author skill.

Modes:
  1. --self-test
     Validates the skill's own SKILL.md hygiene AND confirms audit_context_file.py
     discriminates cleanly between bad fixtures (expected FAIL) and the
     gold-standard fixture (expected PASS >= 92, 0 criticals), that repo-aware
     checks (lint-config verification, Blind Reference) fire on their fixtures,
     and that the --baseline change report flags breaking edits.

  2. --candidate-dir <dir> [--baseline-dir <dir>] [--record-iteration <label>]
     Grades candidate outputs against deterministic gates in evals/evals.json,
     computes A/B delta vs baseline (if provided), and optionally appends a
     regression snapshot to evals/history.jsonl.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import sys
from pathlib import Path

EVAL_DIR = Path(__file__).resolve().parent
SKILL_DIR = EVAL_DIR.parent
SCRIPTS_DIR = SKILL_DIR / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

import audit_context_file as auditor  # noqa: E402


def load_evals() -> dict:
    return json.loads((EVAL_DIR / "evals.json").read_text(encoding="utf-8"))


def check_gates(result: dict, gates: dict) -> tuple[bool, list[str]]:
    failures: list[str] = []
    m = result["metrics"]
    found_rules = {f["rule_id"] for f in result["findings"]}

    if result["score"] < gates.get("min_score", 0):
        failures.append(f"score {result['score']} < min_score {gates['min_score']}")
    if "max_lines" in gates and m["lines"] > gates["max_lines"]:
        failures.append(f"lines {m['lines']} > max_lines {gates['max_lines']}")
    if "max_critical" in gates and m["critical_count"] > gates["max_critical"]:
        failures.append(f"critical_count {m['critical_count']} > {gates['max_critical']}")
    if "max_conditional_bullets" in gates and m["conditional_bullets"] > gates["max_conditional_bullets"]:
        failures.append(
            f"conditional_bullets {m['conditional_bullets']} > {gates['max_conditional_bullets']}"
        )
    if "max_ungrounded_bullets" in gates and m["ungrounded_bullets"] > gates["max_ungrounded_bullets"]:
        failures.append(
            f"ungrounded_bullets {m['ungrounded_bullets']} > {gates['max_ungrounded_bullets']}"
        )
    if gates.get("require_guardrail") and not m["has_guardrail"]:
        failures.append("missing required guardrail")
    if gates.get("require_primacy_commands") and "PRIMACY_COMMANDS" in found_rules:
        failures.append("commands missing or placed after top 40%")
    for forbidden in gates.get("forbid_rules", []):
        if forbidden in found_rules:
            failures.append(f"forbidden smell present: {forbidden}")
    if "max_breaking" in gates and "change" in result:
        breaking = result["change"]["metrics"]["breaking_count"]
        if breaking > gates["max_breaking"]:
            failures.append(f"breaking_count {breaking} > {gates['max_breaking']} vs input fixture")
    if "change" in result:
        change_rules = {f["rule_id"] for f in result["change"]["findings"]}
        for forbidden in gates.get("forbid_change_rules", []):
            if forbidden in change_rules:
                failures.append(f"change report flagged: {forbidden}")

    return (len(failures) == 0, failures)


def run_self_test() -> int:
    fixtures_dir = EVAL_DIR / "fixtures"
    expectations = [
        (
            "bloated-init-claude.md",
            {
                "max_score": 65,
                "must_detect": {
                    "SMELL_LINT_LEAKAGE",
                    "SMELL_CONTEXT_BLOAT",
                    "SMELL_SKILL_LEAKAGE",
                    "SMELL_CONFLICTING_TOOLING",
                    "CONDITIONAL_WORDING",
                },
            },
        ),
        (
            "conditional-policies.md",
            {"max_score": 85, "must_detect": {"CONDITIONAL_WORDING"}},
        ),
        (
            "functional-only-agents.md",
            {"max_score": 92, "must_detect": {"GUARDRAIL_GAP"}},
        ),
        (
            "monolithic-300-claude.md",
            {"max_score": 65, "must_detect": {"LINE_BUDGET", "DEEP_HIERARCHY", "SMELL_CONTEXT_BLOAT"}},
        ),
        (
            "ai-slop-vague-claude.md",
            {"max_score": 85, "must_detect": {"UNGROUNDED_RULE"}},
        ),
        (
            "gold-standard-agents.md",
            {
                "min_score": 92,
                "max_critical": 0,
                "must_not_detect": {
                    "SMELL_LINT_LEAKAGE",
                    "SMELL_CONTEXT_BLOAT",
                    "SMELL_SKILL_LEAKAGE",
                    "CONDITIONAL_WORDING",
                    "UNGROUNDED_RULE",
                    "GUARDRAIL_GAP",
                },
            },
        ),
    ]

    all_ok = True
    print("# Self-Test: Auditor Discrimination & Skill Hygiene\n")
    print("| Fixture | Score | Grade | Lines | Grounded | Crit | Status | Notes |")
    print("| :--- | ---: | :---: | ---: | ---: | ---: | :---: | :--- |")

    repo_aware = {
        "style-unenforced/CLAUDE.md": {"must_detect": {"UNENFORCED_STYLE_RULE"}, "must_not_detect": {"SMELL_LINT_LEAKAGE", "GUARDRAIL_GAP"}},
        "style-enforced/CLAUDE.md": {"must_detect": {"SMELL_LINT_LEAKAGE"}, "must_not_detect": {"UNENFORCED_STYLE_RULE"}},
        "blind-reference/CLAUDE.md": {"must_detect": {"BLIND_REFERENCE"}},
        "repo-drift/CLAUDE.md": {"must_detect": {"SIBLING_DIVERGENCE", "PROSE_BLOCK", "BLIND_REFERENCE"}},
        "ignored-runtime/CLAUDE.md": {"must_not_detect": {"BLIND_REFERENCE", "SIBLING_DIVERGENCE", "PROSE_BLOCK"}},
    }
    expectations += [(name, {**spec, "repo_aware": True}) for name, spec in repo_aware.items()]

    for fname, spec in expectations:
        fpath = fixtures_dir / fname
        if not fpath.exists():
            print(f"| `{fname}` | - | - | - | - | - | FAIL | Missing fixture |")
            all_ok = False
            continue
        live = spec.get("repo_aware", False)
        res = auditor.audit_file(fpath, check_links=False, check_refs=live, check_lint_config=live)
        found = {f["rule_id"] for f in res["findings"]}
        errs: list[str] = []
        if "max_score" in spec and res["score"] > spec["max_score"]:
            errs.append(f"score {res['score']} > expected max {spec['max_score']}")
        if "min_score" in spec and res["score"] < spec["min_score"]:
            errs.append(f"score {res['score']} < expected min {spec['min_score']}")
        if "max_critical" in spec and res["metrics"]["critical_count"] > spec["max_critical"]:
            errs.append(f"criticals {res['metrics']['critical_count']} > {spec['max_critical']}")
        for rule in spec.get("must_detect", set()):
            if rule not in found:
                errs.append(f"missed {rule}")
        for rule in spec.get("must_not_detect", set()):
            if rule in found:
                errs.append(f"false positive {rule}")

        status = "PASS" if not errs else "FAIL"
        if errs:
            all_ok = False
        notes = "OK" if not errs else "; ".join(errs)
        g_pct = f"{res['metrics']['grounding_ratio']*100:.0f}%"
        print(
            f"| `{fname}` | {res['score']} | `{res['grade']}` | "
            f"{res['metrics']['lines']} | {g_pct} | {res['metrics']['critical_count']} | **{status}** | {notes} |"
        )

    gold = fixtures_dir / "gold-standard-agents.md"
    diff_cases = [
        ("amend/breaking.md", {"RULE_REMOVED", "RULE_WEAKENED"}, set(), 2),
        ("amend/safe.md", {"RULE_ADDED"}, {"RULE_REMOVED", "RULE_WEAKENED", "ANCHOR_DROPPED", "POSSIBLE_CONFLICT", "DUPLICATE_RULE"}, 0),
        ("amend/duplicate-conflict.md", {"DUPLICATE_RULE", "POSSIBLE_CONFLICT"}, {"RULE_REMOVED"}, 0),
        ("amend/moved/CLAUDE.md", {"RULE_MOVED"}, {"RULE_REMOVED"}, 0),
    ]
    print("\n| Change vs gold baseline | Breaking | Detected | Status | Notes |")
    print("| :--- | ---: | :--- | :---: | :--- |")
    gold_text = gold.read_text(encoding="utf-8")
    for fname, must, must_not, breaking in diff_cases:
        fpath = fixtures_dir / fname
        change = auditor.diff_context_files(gold_text, fpath.read_text(encoding="utf-8"), fpath)
        found = {f["rule_id"] for f in change["findings"]}
        errs = [f"missed {r}" for r in sorted(must - found)] + [f"false positive {r}" for r in sorted(must_not & found)]
        if change["metrics"]["breaking_count"] != breaking:
            errs.append(f"breaking {change['metrics']['breaking_count']} != expected {breaking}")
        all_ok = all_ok and not errs
        status = "PASS" if not errs else "FAIL"
        print(f"| `{fname}` | {change['metrics']['breaking_count']} | {', '.join(sorted(found))} | **{status}** | {'; '.join(errs) or 'OK'} |")

    pair_cases = [
        ("amend/pairs/bound-old.md", "amend/pairs/bound-new.md", {"RULE_WEAKENED"}, set(), 1),
        ("amend/pairs/quant-old.md", "amend/pairs/quant-new.md", set(), {"RULE_WEAKENED", "RULE_REMOVED"}, 0),
        ("amend/pairs/additive-old.md", "amend/pairs/additive-new.md", set(), {"RULE_WEAKENED", "RULE_REMOVED"}, 0),
        ("amend/pairs/sibling/agents-old.md", "amend/pairs/sibling/AGENTS.md", {"RULE_MOVED"}, {"RULE_REMOVED"}, 0),
        ("amend/pairs/pinned-old.md", "amend/pairs/pinned-reword.md", {"PINNED_RULE_CHANGED"}, {"RULE_MODIFIED"}, 1),
        ("amend/pairs/pinned-old.md", "amend/pairs/pinned-delete.md", {"PINNED_RULE_CHANGED"}, {"RULE_REMOVED"}, 1),
    ]
    for old_name, new_name, must, must_not, breaking in pair_cases:
        new_file = fixtures_dir / new_name
        change = auditor.diff_context_files((fixtures_dir / old_name).read_text(encoding="utf-8"), new_file.read_text(encoding="utf-8"), new_file)
        found = {f["rule_id"] for f in change["findings"]}
        errs = [f"missed {r}" for r in sorted(must - found)] + [f"false positive {r}" for r in sorted(must_not & found)]
        if change["metrics"]["breaking_count"] != breaking:
            errs.append(f"breaking {change['metrics']['breaking_count']} != expected {breaking}")
        all_ok = all_ok and not errs
        status = "PASS" if not errs else "FAIL"
        print(f"| `{old_name} -> {Path(new_name).name}` | {change['metrics']['breaking_count']} | {', '.join(sorted(found))} | **{status}** | {'; '.join(errs) or 'OK'} |")

    pinned_report = auditor.audit_file(fixtures_dir / "amend/pairs/pinned-old.md", check_links=False, check_refs=False, check_lint_config=False)
    pinned_hits = [f for f in pinned_report["findings"] if f["line"] in {13, 19, 20} and f["deduction"] > 0]
    pin_ok = not pinned_hits and pinned_report["metrics"]["pinned_lines"] >= 4
    all_ok = all_ok and pin_ok
    print(f"\n- **Human-owned rules (`<!-- keep -->`):** {pinned_report['metrics']['pinned_lines']} pinned lines, {len(pinned_hits)} deducting findings on them -> **{'PASS' if pin_ok else 'FAIL'}**")

    skill_md = SKILL_DIR / "SKILL.md"
    skill_lines = len(skill_md.read_text(encoding="utf-8").splitlines())
    skill_ok = skill_lines <= 150
    if not skill_ok:
        all_ok = False
    print(f"\n- **Dogfood check (`SKILL.md` length):** {skill_lines}/150 lines -> **{'PASS' if skill_ok else 'FAIL'}**")

    eval_data = load_evals()
    print(
        f"- **Eval suite inventory (v{eval_data['version']}):** {len(eval_data['evals'])} functional cases, "
        f"{len(eval_data['trigger_tests']['should_trigger'])} should_trigger, "
        f"{len(eval_data['trigger_tests']['should_not_trigger'])} should_not_trigger"
    )
    print(f"\n**Overall Self-Test:** {'PASS' if all_ok else 'FAIL'}")
    return 0 if all_ok else 1


def evaluate_directory(eval_data: dict, target_dir: Path) -> list[dict]:
    rows: list[dict] = []
    for case in eval_data["evals"]:
        out_path = target_dir / case["expected_output_file"]
        if not out_path.exists():
            rows.append(
                {
                    "id": case["id"],
                    "exists": False,
                    "passed": False,
                    "score": 0,
                    "lines": 0,
                    "critical_count": 0,
                    "ungrounded_bullets": 0,
                    "failures": [f"missing output file: {out_path}"],
                }
            )
            continue
        res = auditor.audit_file(out_path, check_links=False, check_refs=False, check_lint_config=False)
        gates = case["deterministic_gates"]
        if ("max_breaking" in gates or "forbid_change_rules" in gates) and case.get("input_fixture"):
            fixture = SKILL_DIR / case["input_fixture"]
            res["change"] = auditor.diff_context_files(fixture.read_text(encoding="utf-8"), out_path.read_text(encoding="utf-8"), out_path)
        passed, failures = check_gates(res, gates)
        output_text = out_path.read_text(encoding="utf-8").lower()
        for needle in gates.get("must_contain", []):
            if needle.lower() not in output_text:
                passed = False
                failures.append(f"dropped required text: {needle!r}")
        rows.append(
            {
                "id": case["id"],
                "exists": True,
                "passed": passed,
                "score": res["score"],
                "lines": res["metrics"]["lines"],
                "critical_count": res["metrics"]["critical_count"],
                "conditional_bullets": res["metrics"]["conditional_bullets"],
                "ungrounded_bullets": res["metrics"]["ungrounded_bullets"],
                "failures": failures,
            }
        )
    return rows


def run_benchmark(candidate_dir: Path, baseline_dir: Path | None, label: str | None) -> int:
    eval_data = load_evals()
    cand_rows = evaluate_directory(eval_data, candidate_dir)
    base_map = (
        {r["id"]: r for r in evaluate_directory(eval_data, baseline_dir)}
        if baseline_dir
        else {}
    )

    cand_pass = sum(1 for r in cand_rows if r["passed"])
    cand_avg = round(sum(r["score"] for r in cand_rows) / max(1, len(cand_rows)), 2)

    print(f"# Benchmark Results: `{candidate_dir}`\n")
    if baseline_dir:
        base_pass = sum(1 for r in base_map.values() if r["passed"])
        base_avg = round(sum(r["score"] for r in base_map.values()) / max(1, len(base_map)), 2)
        print(
            f"- **Candidate:** {cand_pass}/{len(cand_rows)} passed | Avg Score: **{cand_avg}**\n"
            f"- **Baseline:** {base_pass}/{len(cand_rows)} passed | Avg Score: **{base_avg}**\n"
            f"- **Delta:** **{cand_avg - base_avg:+.2f} pts**, **{cand_pass - base_pass:+d} passes**\n"
        )
        print("| Eval Case | Base Score | Cand Score | Delta | Lines | Gate Status | Failures |")
        print("| :--- | ---: | ---: | ---: | ---: | :---: | :--- |")
        for r in cand_rows:
            b = base_map.get(r["id"], {"score": 0})
            delta = r["score"] - b["score"]
            status = "PASS" if r["passed"] else "FAIL"
            fails = "; ".join(r["failures"]) if r["failures"] else "-"
            print(
                f"| `{r['id']}` | {b['score']} | {r['score']} | {delta:+d} | "
                f"{r['lines']} | **{status}** | {fails} |"
            )
    else:
        print(f"- **Candidate:** {cand_pass}/{len(cand_rows)} passed | Avg Score: **{cand_avg}**\n")
        print("| Eval Case | Score | Lines | Crit | Ungrounded | Gate Status | Failures |")
        print("| :--- | ---: | ---: | ---: | ---: | :---: | :--- |")
        for r in cand_rows:
            status = "PASS" if r["passed"] else "FAIL"
            fails = "; ".join(r["failures"]) if r["failures"] else "-"
            print(
                f"| `{r['id']}` | {r['score']} | {r['lines']} | "
                f"{r['critical_count']} | {r['ungrounded_bullets']} | **{status}** | {fails} |"
            )

    if label:
        record = {
            "timestamp": dt.datetime.now(dt.timezone.utc).isoformat(),
            "label": label,
            "skill_version": eval_data["version"],
            "auditor_version": auditor.VERSION,
            "candidate_pass_rate": round(cand_pass / max(1, len(cand_rows)), 3),
            "candidate_avg_score": cand_avg,
            "baseline_avg_score": (
                round(sum(r["score"] for r in base_map.values()) / max(1, len(base_map)), 2)
                if base_map
                else None
            ),
            "cases": cand_rows,
        }
        history_path = EVAL_DIR / "history.jsonl"
        with history_path.open("a", encoding="utf-8") as fh:
            fh.write(json.dumps(record) + "\n")
        print(f"\nRecorded iteration `{label}` to `{history_path}`.")

    return 0 if cand_pass == len(cand_rows) else 1


def main() -> int:
    parser = argparse.ArgumentParser(description="Run context-file-author evals & self-tests.")
    parser.add_argument("--self-test", action="store_true", help="Verify auditor discrimination on fixtures & SKILL.md hygiene.")
    parser.add_argument("--candidate-dir", type=Path, help="Directory with candidate outputs named per evals.json.")
    parser.add_argument("--baseline-dir", type=Path, help="Optional baseline output directory for A/B delta.")
    parser.add_argument("--record-iteration", type=str, help="Append summary metrics to evals/history.jsonl under this label.")
    args = parser.parse_args()

    if args.self_test:
        return run_self_test()
    if args.candidate_dir:
        return run_benchmark(args.candidate_dir, args.baseline_dir, args.record_iteration)

    parser.print_help()
    return 2


if __name__ == "__main__":
    sys.exit(main())
