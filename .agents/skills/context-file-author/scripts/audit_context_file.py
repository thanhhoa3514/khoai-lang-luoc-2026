#!/usr/bin/env python3
"""Deterministic static auditor & scorer for CLAUDE.md / AGENTS.md / GEMINI.md.

Implements evidence-backed checks distilled from 2025-2026 empirical papers:
  - Gloaguen et al. (arXiv:2602.11988): Minimal context, human-authored specificity
  - Li et al. (arXiv:2602.12670): Curated procedural specificity vs LLM-generated filler
  - Lulla et al. (arXiv:2601.20404): Explicit commands reduce runtime & tokens
  - dos Santos et al. (arXiv:2606.15828): 4 Configuration Smells
  - Tsuchida et al. (arXiv:2611.04367): Conditional wording compliance drop
  - Chatlatanagulchai et al. (arXiv:2511.12884): files grow by additions, rarely deletions
  - Gloaguen et al. (arXiv:2602.11988): agents follow context files closely -> every edit changes behavior
  - IFScale (arXiv:2507.11538): Instruction budget & Primacy Bias
  - He et al. (arXiv:2607.17598): Single-level progressive disclosure
  - Chatlatanagulchai et al. (arXiv:2511.12884): Guardrail Gap (security / safety / boundaries)
  - Chatlatanagulchai et al. (arXiv:2509.14744): Shallow heading hierarchy
"""

from __future__ import annotations

import argparse
import difflib
import json
import re
import subprocess
import sys
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Iterable

VERSION = "1.3.0"


@dataclass
class Finding:
    rule_id: str
    severity: str  # "critical" | "warning" | "info"
    line: int
    message: str
    paper: str
    suggestion: str
    deduction: int = 0


COMMAND_RUNNERS_RE = re.compile(
    r"(?:^|\s|`)(?:pnpm|npm|yarn|bun|go\s+(?:test|build|vet|run|generate)|"
    r"pytest|python3?|uv\s+run|cargo|make|just|mvn|gradle|golangci-lint|"
    r"ruff|eslint|tsc|vitest|jest|playwright|docker\s+compose|sqlc|\./[\w.-]+)\b",
    re.IGNORECASE,
)

LINT_LEAKAGE_PATTERNS: list[tuple[re.Pattern[str], str]] = [
    (re.compile(r"\b(?:2|4|two|four)[\s-]*spaces?\b.*\b(?:indent|indentation)\b|\bindent(?:ation)?\b.*\b(?:2|4|two|four)[\s-]*spaces?\b|\buse\s+tabs?\s+for\s+indent", re.I), "indentation rule"),
    (re.compile(r"\b(?:use|prefer|always\s+use)\s+(?:single|double)\s+quotes?\b", re.I), "quote style rule"),
    (re.compile(r"\b(?:always|never|omit|require|no)\s+(?:use\s+)?semicolons?\b", re.I), "semicolon style rule"),
    (re.compile(r"\btrailing\s+commas?\b", re.I), "trailing comma style rule"),
    (re.compile(r"\b(?:max(?:imum)?|limit)\s+line\s+length\b|\b(?:80|100|120)\s+characters?\s+per\s+line\b", re.I), "line-length rule"),
    (re.compile(r"\b(?:sort|alphabetize|group)\s+imports?\b", re.I), "import-sorting rule"),
    (re.compile(r"\buse\s+(?:camelCase|PascalCase|snake_case|kebab-case)\s+for\s+(?:variables?|functions?|files?|components?)\b", re.I), "naming-casing rule"),
]

SKILL_LEAKAGE_PATTERNS: list[tuple[re.Pattern[str], str]] = [
    (re.compile(r"\bwrite\s+(?:clean|readable|maintainable|modular|production-ready|idiomatic)\s+code\b", re.I), "generic clean-code truism"),
    (re.compile(r"\bfollow\s+(?:SOLID|DRY|KISS|YAGNI|industry\s+best\s+practices|best\s+practices)\b", re.I), "generic engineering principle"),
    (re.compile(r"\b(?:use|choose)\s+(?:meaningful|descriptive)\s+(?:variable|function)\s+names?\b", re.I), "basic naming truism"),
    (re.compile(r"\bkeep\s+functions?\s+(?:small|short|concise|focused)\b", re.I), "basic modularity truism"),
    (re.compile(r"\b(?:add|include|ensure)\s+(?:proper|appropriate|comprehensive)\s+error\s+handling\b", re.I), "generic error-handling advice"),
    (re.compile(r"\bwrite\s+(?:comprehensive\s+)?unit\s+tests?\s+for\s+(?:all\s+)?new\s+(?:code|features?)\b", re.I), "generic testing truism"),
    (re.compile(r"\bdocument\s+(?:all\s+)?(?:public\s+)?(?:functions?|classes?|methods?)\s+with\s+(?:comments?|docstrings?|JSDoc)\b", re.I), "generic commenting truism"),
]

GENERIC_INTRO_RE = re.compile(
    r"^(?:welcome\s+to\b|this\s+(?:project|repository|repo|codebase)\s+is\s+(?:a|an)\b)",
    re.IGNORECASE,
)

TREE_LINE_RE = re.compile(r"(?:├──|└──|│\s{2,})")

CONDITIONAL_BULLET_RE = re.compile(
    r"^\s*(?:[-*+]|\d+\.)\s+(?:"
    r"if\s+you\s+(?:modify|edit|change|add|update|touch|create|delete|refactor|work\s+on|need\s+to)\b|"
    r"if\s+(?:a|an|the|any)\s+[\w\s/-]+?\s+(?:is\s+)?(?:modified|edited|changed|added|updated)\b|"
    r"when(?:ever)?\s+(?:you\s+)?(?:modifying|editing|changing|adding|updating|touching|working\s+on|modify|edit|change|add|update)\b"
    r")",
    re.IGNORECASE,
)

GUARDRAIL_RE = re.compile(
    r"\b(?:never|do\s+not|don't|forbid(?:den)?|prohibit(?:ed)?|must\s+not|cannot)\b.*"
    r"\b(?:secret|token|password|credential|pii|auth|sql|migration|generated|prod(?:uction)?|"
    r"env|\.env|key|log|client|database|db|schema|vendor|lockfile|force[\s-]*push|drop|delete|security|rate[\s-]*limit|n\+1|latency)\b"
    r"|\binstead\s+of\b.*\b(?:edit\w*|updat\w*|delet\w*|alter\w*|log\w*|writ\w*|commit\w*|push\w*)\b"
    r"|\b(?:append[\s-]*only|read[\s-]*only|immutable)\b"
    r"|\b(?:security|guardrail|data\s+integrity|forbidden\s+paths?|do[\s-]*not[\s-]*touch)\b",
    re.IGNORECASE,
)

PROHIBITION_LINE_RE = re.compile(
    r"\b(?:never|do\s+not|don't|instead\s+of|avoid|not\s+npm|not\s+yarn|not\s+pnpm)\b",
    re.IGNORECASE,
)

MD_LINK_RE = re.compile(r"\[[^\]]+\]\(([^)]+)\)")

# Concrete technical anchors that distinguish human scar-tissue rules from ungrounded AI prose
GROUNDING_ANCHOR_RE = re.compile(
    r"`[^`]+`"  # inline code literal (path, symbol, env var, flag, command)
    r"|\[[^\]]+\]\([^)]+\)"  # markdown link
    r"|(?:^|[\s(])(?:\.{0,2}/)?[\w.-]+/[\w./-]+"  # relative/directory path
    r"|\b[\w-]+\.(?:go|ts|tsx|js|jsx|py|rs|sql|yaml|yml|json|toml|md|proto|sh|env)\b"  # filename with extension
    r"|\b[A-Z][A-Z0-9_]{2,}\b"  # ENV_VAR or concrete constant
    r"|\b\d+(?:ms|s|m|h|d|kb|mb|gb|%|px|\.\d+)\b"  # numeric threshold/version
    r"|:\d{2,5}\b",  # explicit port number
)


LINT_CONFIG_GLOBS = (
    ".prettierrc*",
    "prettier.config.*",
    "eslint.config.*",
    ".eslintrc*",
    ".editorconfig",
    "biome.json*",
    "dprint.json",
    "ruff.toml",
    ".ruff.toml",
    ".golangci.y*ml",
    "rustfmt.toml",
    ".rustfmt.toml",
    ".stylelintrc*",
)

FORMATTER_GLOBS = (".prettierrc*", "prettier.config.*", "biome.json*", "dprint.json", "rustfmt.toml", ".rustfmt.toml")

FORMATTER_COVERED_LABELS = {
    "indentation rule",
    "quote style rule",
    "semicolon style rule",
    "trailing comma style rule",
    "line-length rule",
}

LINT_LABEL_EVIDENCE: dict[str, re.Pattern[str]] = {
    "indentation rule": re.compile(r"\bindent\b|tabWidth|useTabs|indent_size|indent_style|indent-width", re.I),
    "quote style rule": re.compile(r"\bquotes\b|singleQuote|quote-style|quoteStyle", re.I),
    "semicolon style rule": re.compile(r"\bsemi\b|semicolons", re.I),
    "trailing comma style rule": re.compile(r"trailingComma|comma-dangle|trailing-comma", re.I),
    "line-length rule": re.compile(r"printWidth|max-len|line-length|line_length|lineWidth", re.I),
    "import-sorting rule": re.compile(r"import/order|sort-imports|simple-import-sort|isort|organizeImports|perfectionist", re.I),
    "naming-casing rule": re.compile(r"naming-convention|camelcase|pep8-naming", re.I),
}

SCRIPT_REF_RE = re.compile(r"(?:^|[\s`(])(?:npm|pnpm|yarn|bun)\s+run\s+([\w:.-]+)")
MAKE_REF_RE = re.compile(r"(?:^|[\s`(])make\s+([A-Za-z_][\w.-]*)")
INLINE_CODE_RE = re.compile(r"`([^`\n]+)`")
PATH_TOKEN_RE = re.compile(r"^(?:\.{1,2}/)?[\w.-]+(?:/[\w.-]+)+/?$")

PROHIBITIVE_BULLET_RE = re.compile(r"^\s*(?:[-*+]|\d+\.)\s+(?:\*\*)?(?:never|do\s+not|don't|must\s+not)\b", re.I)
ALTERNATIVE_RE = re.compile(r"\binstead\b|;|\buse\b|\brun\b|\bthrough\b|\bvia\b|\bthen\b|->|→", re.I)

STRONG_MODAL_RE = re.compile(
    r"\b(?:never|must|always|only|do\s+not|don't|cannot|required?|forbidden|mandatory|instead\s+of)\b"
    r"|không\s+(?:được|bao\s+giờ)|bắt\s+buộc|\bcấm\b|\bluôn\b",
    re.I,
)
SOFT_MODAL_RE = re.compile(
    r"\b(?:should|prefer|consider|try\s+to|ideally|may|might|if\s+possible|where\s+possible|when\s+practical)\b|\bnên\b",
    re.I,
)
NEGATION_RE = re.compile(r"\b(?:never|not|no|don't|cannot|avoid|forbid\w*|instead\s+of)\b|\bkhông\b|\bcấm\b", re.I)


def find_repo_root(start: Path) -> Path | None:
    for d in [start, *start.parents]:
        if (d / ".git").exists():
            return d
    return None


def walk_up(start: Path) -> list[Path]:
    root = find_repo_root(start)
    dirs: list[Path] = []
    for d in [start, *start.parents]:
        dirs.append(d)
        if root is not None and d == root:
            break
    return dirs


def discover_lint_configs(start: Path) -> tuple[list[Path], bool]:
    """Nearest directory (walking up to the repo root) that holds linter/formatter config wins."""
    for d in walk_up(start):
        found = [p for g in LINT_CONFIG_GLOBS for p in sorted(d.glob(g)) if p.is_file()]
        has_formatter = any(p for g in FORMATTER_GLOBS for p in d.glob(g) if p.is_file())
        pkg = d / "package.json"
        if pkg.is_file():
            try:
                pkg_json = json.loads(pkg.read_text(encoding="utf-8"))
            except (ValueError, OSError):
                pkg_json = {}
            if "prettier" in pkg_json or "eslintConfig" in pkg_json:
                found.append(pkg)
                has_formatter = has_formatter or "prettier" in pkg_json
        pyproject = d / "pyproject.toml"
        if pyproject.is_file():
            py_text = pyproject.read_text(encoding="utf-8", errors="ignore")
            if re.search(r"^\[tool\.(?:ruff|black|isort)", py_text, re.M):
                found.append(pyproject)
                has_formatter = has_formatter or bool(re.search(r"^\[tool\.(?:black|ruff\.format)", py_text, re.M))
        if (d / "go.mod").is_file():
            has_formatter = True
            found.append(d / "go.mod")
        if found:
            text = " ".join(p.read_text(encoding="utf-8", errors="ignore") for p in found if p.name != "go.mod")
            has_formatter = has_formatter or bool(re.search(r"prettier", text, re.I))
            return found, has_formatter
    return [], False


def lint_label_enforced(label: str, configs: list[Path], has_formatter: bool) -> bool:
    if has_formatter and label in FORMATTER_COVERED_LABELS:
        return True
    text = " ".join(p.read_text(encoding="utf-8", errors="ignore") for p in configs if p.name != "go.mod")
    return bool(LINT_LABEL_EVIDENCE[label].search(text))


def nearest_file(start: Path, name: str) -> Path | None:
    for d in walk_up(start):
        if (d / name).is_file():
            return d / name
    return None


def strip_code_fences_map(lines: list[str]) -> list[bool]:
    """Return a boolean mask where True means line is inside a fenced code block."""
    in_fence = False
    mask: list[bool] = []
    for line in lines:
        stripped = line.strip()
        if stripped.startswith("```"):
            in_fence = not in_fence
            mask.append(True)
            continue
        mask.append(in_fence)
    return mask


KEEP_RE = re.compile(r"<!--\s*keep\b[^>]*-->", re.IGNORECASE)
PIN_HEADING_RE = re.compile(r"^(#{1,6})\s")
PIN_EXEMPT = {
    "UNGROUNDED_RULE",
    "CONDITIONAL_WORDING",
    "PROHIBITIVE_WORDING",
    "SMELL_LINT_LEAKAGE",
    "UNENFORCED_STYLE_RULE",
    "SMELL_SKILL_LEAKAGE",
    "PROSE_BLOCK",
}


def pinned_lines(lines: list[str]) -> set[int]:
    mask = strip_code_fences_map(lines)
    pinned: set[int] = set()
    total = len(lines)
    for idx, ln in enumerate(lines):
        if mask[idx] or not KEEP_RE.search(ln):
            continue
        pinned.add(idx + 1)
        if KEEP_RE.sub("", ln).strip():
            continue
        prev = idx - 1
        while prev >= 0 and not lines[prev].strip():
            prev -= 1
        heading = PIN_HEADING_RE.match(lines[prev].strip()) if prev >= 0 else None
        j = idx + 1
        if heading:
            level = len(heading.group(1))
            while j < total:
                nxt = PIN_HEADING_RE.match(lines[j].strip())
                if nxt and not mask[j] and len(nxt.group(1)) <= level:
                    break
                pinned.add(j + 1)
                j += 1
            continue
        while j < total and not lines[j].strip():
            j += 1
        if j < total:
            pinned.add(j + 1)
            j += 1
        while j < total and lines[j].strip() and not re.match(r"^\s*(?:[-*+]|\d+\.)\s", lines[j]) and not PIN_HEADING_RE.match(lines[j].strip()):
            pinned.add(j + 1)
            j += 1
    return pinned


GENERIC_DIRS = {
    "src", "app", "apps", "lib", "libs", "components", "common", "utils", "test", "tests", "unit", "e2e",
    "service", "services", "features", "pages", "hooks", "dto", "dtos", "entities", "modules", "api", "web",
    "packages", "shared", "migrations", "docs", "scripts", "assets", "public", "i18n", "types", "config",
    "controllers", "interfaces", "constants", "mappers", "builders", "ui", "contexts", "store", "styles",
    "database", "repository", "repositories", "locales", "mutations", "queries", "models", "schemas", "dist",
}
DIR_CONTEXT_RE = re.compile(r"\bunder\s+\x60([a-z0-9_-]+)/?\x60|\x60([a-z0-9_-]+)/?\x60\s+(?:directory|folder|dir)\b")
SKIP_WALK = {".git", "node_modules", "dist", "build", ".venv", "__pycache__", "coverage"}


def run_git(cwd: Path, *args: str) -> str | None:
    try:
        out = subprocess.run(["git", "-C", str(cwd), *args], capture_output=True, text=True, timeout=20)
    except (OSError, subprocess.SubprocessError):
        return None
    return out.stdout if out.returncode == 0 else None


def is_git_ignored(repo_root: Path | None, candidate: Path) -> bool:
    if repo_root is None:
        return False
    try:
        out = subprocess.run(["git", "-C", str(repo_root), "check-ignore", "-q", "--no-index", str(candidate)], capture_output=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return False
    return out.returncode == 0


def dir_exists_anywhere(start: Path, name: str, depth: int = 4) -> bool:
    frontier = [start]
    for _ in range(depth):
        nxt: list[Path] = []
        for d in frontier:
            try:
                children = [c for c in d.iterdir() if c.is_dir() and c.name not in SKIP_WALK]
            except OSError:
                continue
            if any(c.name == name for c in children):
                return True
            nxt.extend(children)
        frontier = nxt
    return False


def staleness(path: Path, text: str) -> tuple[int, str, list[str]] | None:
    last = run_git(path.parent, "log", "-1", "--format=%H %ad", "--date=short", "--", path.name)
    if not last or not last.strip():
        return None
    sha, date = last.split()[:2]
    scope = find_repo_root(path.parent) or path.parent
    log = run_git(scope, "log", "--format=tformat:@@", "--name-only", f"{sha}..HEAD", "--", str(path.parent))
    if log is None:
        return None
    commits = log.count("@@")
    counts: dict[str, int] = {}
    low = text.lower()
    for name in log.splitlines():
        if not name.strip() or name == "@@":
            continue
        for part in Path(name).parts[:-1]:
            key = part.lower()
            if key in GENERIC_DIRS or key.startswith(".") or len(key) < 3 or key in low:
                continue
            counts[key] = counts.get(key, 0) + 1
    unmentioned = [k for k, _ in sorted(counts.items(), key=lambda kv: -kv[1])[:5]]
    return commits, date, unmentioned



def audit_file(path: Path, check_links: bool = True, check_refs: bool = True, check_lint_config: bool = True) -> dict:
    text = path.read_text(encoding="utf-8")
    lines = text.splitlines()
    total_lines = len(lines)
    words = len(re.findall(r"\S+", text))
    est_tokens = int(round(words * 1.33))
    fence_mask = strip_code_fences_map(lines)
    pinned = pinned_lines(lines)

    findings: list[Finding] = []
    deductions_by_cat: dict[str, int] = {
        "budget": 0,
        "hierarchy": 0,
        "primacy": 0,
        "lint_leakage": 0,
        "context_bloat": 0,
        "skill_leakage": 0,
        "conflict": 0,
        "wording": 0,
        "grounding": 0,
        "guardrail": 0,
        "reference": 0,
        "freshness": 0,
    }

    def add_finding(cat: str, cap: int, finding: Finding) -> None:
        if finding.rule_id in PIN_EXEMPT and finding.line in pinned:
            finding.deduction = 0
            finding.severity = "info"
            finding.message = "[human-owned] " + finding.message
            finding.suggestion = "Human-owned rule (<!-- keep -->): suggest the change to its owner; do not edit, move, or delete it yourself."
        remaining = max(0, cap - deductions_by_cat[cat])
        applied = min(finding.deduction, remaining)
        finding.deduction = applied
        deductions_by_cat[cat] += applied
        findings.append(finding)

    # 1. Budget & density checks (arXiv:2602.11988, arXiv:2507.11538)
    if total_lines > 250:
        add_finding(
            "budget",
            35,
            Finding(
                rule_id="LINE_BUDGET",
                severity="critical",
                line=total_lines,
                message=f"File has {total_lines} lines (hard cap: 150, severe bloat > 250).",
                paper="arXiv:2602.11988, arXiv:2507.11538",
                suggestion="Prune discoverable info and offload long runbooks into 1-level linked docs/skills.",
                deduction=20,
            ),
        )
    elif total_lines > 150:
        add_finding(
            "budget",
            35,
            Finding(
                rule_id="LINE_BUDGET",
                severity="warning",
                line=total_lines,
                message=f"File has {total_lines} lines (recommended cap: <= 150 lines).",
                paper="arXiv:2602.11988, arXiv:2507.11538",
                suggestion="Trim verbose explanations to keep root file between 25 and 150 lines.",
                deduction=10,
            ),
        )

    if est_tokens > 3000:
        add_finding(
            "budget",
            35,
            Finding(
                rule_id="TOKEN_BUDGET",
                severity="critical",
                line=1,
                message=f"Estimated ~{est_tokens} tokens ({words} words); high risk of context pollution & >20% cost inflation.",
                paper="arXiv:2602.11988",
                suggestion="Keep root context file under ~1,800 tokens (~1,350 words).",
                deduction=15,
            ),
        )
    elif est_tokens > 1800:
        add_finding(
            "budget",
            35,
            Finding(
                rule_id="TOKEN_BUDGET",
                severity="warning",
                line=1,
                message=f"Estimated ~{est_tokens} tokens ({words} words); approaching context-bloat threshold.",
                paper="arXiv:2602.11988",
                suggestion="Compress prose into terse bullet points under ~1,800 tokens.",
                deduction=8,
            ),
        )

    bullet_lines = [
        i + 1
        for i, (ln, in_f) in enumerate(zip(lines, fence_mask))
        if not in_f and re.match(r"^\s*(?:[-*+]|\d+\.)\s+\S", ln)
    ]
    if len(bullet_lines) > 45:
        add_finding(
            "budget",
            35,
            Finding(
                rule_id="BULLET_DENSITY",
                severity="warning",
                line=bullet_lines[45],
                message=f"Found {len(bullet_lines)} rule bullets (> 45); instruction adherence degrades as rule count scales.",
                paper="arXiv:2507.11538",
                suggestion="Keep only high-impact non-obvious rules; move task-specific checklists to linked skills.",
                deduction=5,
            ),
        )

    # 2. Hierarchy depth & progressive disclosure (arXiv:2509.14744, arXiv:2607.17598)
    h3_count = 0
    for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        if in_f:
            continue
        m = re.match(r"^(#{1,6})\s+", ln)
        if not m:
            continue
        depth = len(m.group(1))
        if depth >= 4:
            add_finding(
                "hierarchy",
                12,
                Finding(
                    rule_id="DEEP_HIERARCHY",
                    severity="warning",
                    line=idx,
                    message=f"Heading level H{depth} found ('{ln.strip()[:50]}'); effective manifests stay shallow (H1–H2).",
                    paper="arXiv:2509.14744",
                    suggestion="Flatten subsections or offload deep sections to a 1-level linked runbook.",
                    deduction=3,
                ),
            )
        elif depth == 3:
            h3_count += 1
    if h3_count > 6:
        add_finding(
            "hierarchy",
            12,
            Finding(
                rule_id="DEEP_HIERARCHY",
                severity="warning",
                line=1,
                message=f"Found {h3_count} H3 headings; overly segmented hierarchy suggests over-specification.",
                paper="arXiv:2509.14744",
                suggestion="Consolidate into 2–5 concise H2 sections.",
                deduction=3,
            ),
        )

    if check_links:
        for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
            if in_f:
                continue
            for raw_target in MD_LINK_RE.findall(ln):
                target = raw_target.split("#", 1)[0].strip()
                if not target or target.startswith(("http://", "https://", "mailto:")):
                    continue
                resolved = (path.parent / target).resolve()
                if not resolved.exists():
                    add_finding(
                        "hierarchy",
                        12,
                        Finding(
                            rule_id="BROKEN_LOCAL_LINK",
                            severity="warning",
                            line=idx,
                            message=f"Local progressive-disclosure link '{target}' does not exist.",
                            paper="arXiv:2607.17598",
                            suggestion="Fix or remove stale link; stale pointers waste agent turns.",
                            deduction=3,
                        ),
                    )
                elif resolved.is_file() and resolved.suffix.lower() == ".md":
                    sub_text = resolved.read_text(encoding="utf-8", errors="ignore")
                    sub_md_links = [
                        t
                        for t in MD_LINK_RE.findall(sub_text)
                        if t.split("#", 1)[0].strip().endswith(".md")
                        and not t.startswith(("http://", "https://"))
                    ]
                    if len(sub_md_links) >= 2:
                        add_finding(
                            "hierarchy",
                            12,
                            Finding(
                                rule_id="MULTI_HOP_DISCLOSURE",
                                severity="warning",
                                line=idx,
                                message=f"Linked doc '{target}' chains to {len(sub_md_links)} further markdown docs (multi-level routing).",
                                paper="arXiv:2607.17598",
                                suggestion="Keep progressive disclosure single-level (root -> leaf doc) to preserve retrieval accuracy.",
                                deduction=4,
                            ),
                        )

    # 3. Primacy placement of executable commands (arXiv:2507.11538, arXiv:2601.20404)
    first_cmd_line: int | None = None
    for idx, ln in enumerate(lines, start=1):
        if COMMAND_RUNNERS_RE.search(ln):
            first_cmd_line = idx
            break

    primacy_cutoff = max(40, int(total_lines * 0.4)) if total_lines else 40
    if first_cmd_line is None:
        add_finding(
            "primacy",
            15,
            Finding(
                rule_id="PRIMACY_COMMANDS",
                severity="critical",
                line=1,
                message="No copy-pasteable build/test/lint commands found.",
                paper="arXiv:2601.20404, arXiv:2507.11538",
                suggestion="Add a '## Commands' section at the very top with exact build, targeted test, and lint commands.",
                deduction=15,
            ),
        )
    elif first_cmd_line > primacy_cutoff:
        add_finding(
            "primacy",
            15,
            Finding(
                rule_id="PRIMACY_COMMANDS",
                severity="warning",
                line=first_cmd_line,
                message=f"First executable command appears late (line {first_cmd_line}/{total_lines}, >40% into file).",
                paper="arXiv:2507.11538",
                suggestion="Move '## Commands' near the top of the file to leverage LLM Primacy Bias.",
                deduction=8,
            ),
        )

    # 4. Configuration Smells (arXiv:2606.15828)
    flagged_smell_lines: set[int] = set()

    # 4a. Lint Leakage — verified against the nearest linter/formatter config, never assumed
    lint_configs, has_formatter = discover_lint_configs(path.parent.resolve()) if check_lint_config else ([], False)
    config_names = ", ".join(p.name for p in lint_configs)
    lint_hits = 0
    for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        if in_f:
            continue
        for pat, label in LINT_LEAKAGE_PATTERNS:
            if not pat.search(ln):
                continue
            flagged_smell_lines.add(idx)
            if lint_configs and not lint_label_enforced(label, lint_configs, has_formatter):
                add_finding(
                    "lint_leakage",
                    18,
                    Finding(
                        rule_id="UNENFORCED_STYLE_RULE",
                        severity="info",
                        line=idx,
                        message=f"House style rule ({label}) is NOT enforced by {config_names}: '{ln.strip()[:75]}'",
                        paper="arXiv:2606.15828",
                        suggestion="Keep it. Deleting it silently drops a rule; promote it to a lint rule first, then delete the prose.",
                        deduction=0,
                    ),
                )
                break
            lint_hits += 1
            verified = f"enforced by {config_names}" if lint_configs else "unverified: no linter/formatter config found"
            add_finding(
                "lint_leakage",
                18,
                Finding(
                    rule_id="SMELL_LINT_LEAKAGE",
                    severity="critical" if lint_hits >= 2 else "warning",
                    line=idx,
                    message=f"Lint Leakage ({label}, {verified}): '{ln.strip()[:75]}'",
                    paper="arXiv:2606.15828",
                    suggestion=(
                        "Remove the prose; the linter/formatter already enforces it."
                        if lint_configs
                        else "Confirm a formatter/linter enforces this before deleting; otherwise keep it or add the lint rule."
                    ),
                    deduction=6,
                ),
            )
            break

    # 4b. Context Bloat (ASCII trees, generic intros, obvious tech-stack dumps)
    tree_lines = [i + 1 for i, ln in enumerate(lines) if TREE_LINE_RE.search(ln)]
    if len(tree_lines) >= 3:
        add_finding(
            "context_bloat",
            18,
            Finding(
                rule_id="SMELL_CONTEXT_BLOAT",
                severity="critical",
                line=tree_lines[0],
                message=f"Context Bloat: ASCII directory tree detected ({len(tree_lines)} lines).",
                paper="arXiv:2606.15828, arXiv:2602.11988",
                suggestion="Delete directory trees; agents inspect file layouts organically and static trees rot quickly.",
                deduction=10,
            ),
        )

    for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        if in_f:
            continue
        stripped = ln.strip()
        if GENERIC_INTRO_RE.search(stripped):
            add_finding(
                "context_bloat",
                18,
                Finding(
                    rule_id="SMELL_CONTEXT_BLOAT",
                    severity="warning",
                    line=idx,
                    message=f"Context Bloat: generic project intro ('{stripped[:70]}').",
                    paper="arXiv:2606.15828, arXiv:2602.11988",
                    suggestion="Drop generic marketing/README intros; start directly with commands and constraints.",
                    deduction=5,
                ),
            )
            break

    for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        if in_f:
            continue
        if re.match(r"^#{1,3}\s+(?:tech\s+stack|technology\s+stack|project\s+overview|directory\s+structure|folder\s+structure)\b", ln.strip(), re.I):
            add_finding(
                "context_bloat",
                18,
                Finding(
                    rule_id="SMELL_CONTEXT_BLOAT",
                    severity="warning",
                    line=idx,
                    message=f"Context Bloat: discoverable section heading '{ln.strip()}'.",
                    paper="arXiv:2606.15828, arXiv:2602.11988",
                    suggestion="Remove sections that repeat manifest files (package.json/go.mod/pyproject.toml) or folder trees.",
                    deduction=5,
                ),
            )

    # 4c. Skill Leakage
    skill_hits = 0
    for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        if in_f:
            continue
        for pat, label in SKILL_LEAKAGE_PATTERNS:
            if pat.search(ln):
                skill_hits += 1
                flagged_smell_lines.add(idx)
                add_finding(
                    "skill_leakage",
                    15,
                    Finding(
                        rule_id="SMELL_SKILL_LEAKAGE",
                        severity="critical" if skill_hits >= 3 else "warning",
                        line=idx,
                        message=f"Skill Leakage ({label}): '{ln.strip()[:75]}'",
                        paper="arXiv:2606.15828",
                        suggestion="Delete generic programming advice that LLMs already know; keep only repo-specific rules.",
                        deduction=5,
                    ),
                )
                break

    # 4d. Conflicting Instructions (e.g. mixed JS package managers in active commands)
    js_pms: dict[str, int] = {}
    for idx, ln in enumerate(lines, start=1):
        if PROHIBITION_LINE_RE.search(ln):
            continue
        for pm in ("pnpm", "yarn", "npm", "bun"):
            if re.search(rf"(?:^|\s|`){pm}\s+(?:install|run|test|exec|dlx|build|lint)\b", ln):
                js_pms.setdefault(pm, idx)
    if len(js_pms) >= 2:
        pm_list = ", ".join(f"{k} (L{v})" for k, v in js_pms.items())
        add_finding(
            "conflict",
            10,
            Finding(
                rule_id="SMELL_CONFLICTING_TOOLING",
                severity="critical",
                line=min(js_pms.values()),
                message=f"Conflicting JS package managers used in active commands: {pm_list}.",
                paper="arXiv:2606.15828",
                suggestion="Standardize on one package manager or scope explicitly per package directory.",
                deduction=10,
            ),
        )

    # 5. Conditional Policy Wording (arXiv:2611.04367)
    conditional_lines: list[tuple[int, str]] = []
    for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        if in_f:
            continue
        if CONDITIONAL_BULLET_RE.search(ln):
            conditional_lines.append((idx, ln.strip()))

    cond_ratio = (len(conditional_lines) / len(bullet_lines)) if bullet_lines else 0.0
    for ln_no, preview in conditional_lines:
        sev = "critical" if (len(conditional_lines) >= 3 and cond_ratio >= 0.25) else "warning"
        add_finding(
            "wording",
            16,
            Finding(
                rule_id="CONDITIONAL_WORDING",
                severity=sev,
                line=ln_no,
                message=f"Conditional phrasing ('{preview[:75]}') was followed ~6–36pp less than prescriptive wording in one study.",
                paper="arXiv:2611.04367",
                suggestion="Rewrite as 'Run X after every Y change because Z' and keep the trigger (Y) word-for-word.",
                deduction=4,
            ),
        )

    # 5b. Bare prohibitive wording (arXiv:2611.04367: 'Never ...' scored 17.3% vs 71.6% prescriptive on one model)
    for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        if in_f or not PROHIBITIVE_BULLET_RE.search(ln):
            continue
        if ALTERNATIVE_RE.search(ln):
            continue
        add_finding(
            "wording",
            16,
            Finding(
                rule_id="PROHIBITIVE_WORDING",
                severity="info",
                line=idx,
                message=f"Bare prohibition with no alternative ('{ln.strip()[:75]}').",
                paper="arXiv:2611.04367",
                suggestion="Say what to do instead: 'Do Y instead of X because Z'.",
                deduction=0,
            ),
        )

    # 6. Anti-AI-Slop / Artifact Grounding Check (arXiv:2602.11988, arXiv:2602.12670)
    ungrounded_lines: list[tuple[int, str]] = []
    evaluated_bullets = 0
    for ln_no in bullet_lines:
        if ln_no in flagged_smell_lines or ln_no in pinned:
            continue
        ln = lines[ln_no - 1]
        evaluated_bullets += 1
        if not (GROUNDING_ANCHOR_RE.search(ln) or COMMAND_RUNNERS_RE.search(ln)):
            ungrounded_lines.append((ln_no, ln.strip()))

    ungrounded_ratio = (len(ungrounded_lines) / evaluated_bullets) if evaluated_bullets else 0.0
    grounding_ratio = 1.0 - ungrounded_ratio
    if len(ungrounded_lines) >= 2:
        sev = "critical" if (len(ungrounded_lines) >= 4 or (len(ungrounded_lines) >= 3 and ungrounded_ratio >= 0.45)) else "warning"
        for idx_hit, (ln_no, preview) in enumerate(ungrounded_lines):
            ded = 0 if idx_hit == 0 else 4
            add_finding(
                "grounding",
                16,
                Finding(
                    rule_id="UNGROUNDED_RULE",
                    severity=sev,
                    line=ln_no,
                    message=f"Ungrounded prose ('{preview[:75]}'): no concrete path, command, symbol, env var, or numeric bound.",
                    paper="arXiv:2602.11988, arXiv:2602.12670",
                    suggestion="Ask the owner which path, command, or incident this rule refers to and anchor it; delete it only if the user confirms it is generic filler.",
                    deduction=ded,
                ),
            )

    # 6b. Blind Reference (arXiv:2606.15828): scripts, make targets and repo paths that do not exist
    if check_refs:
        base_dir = path.parent.resolve()
        repo_root = find_repo_root(base_dir)
        package_json = nearest_file(base_dir, "package.json")
        scripts: set[str] | None = None
        if package_json is not None:
            try:
                scripts = set(json.loads(package_json.read_text(encoding="utf-8")).get("scripts", {}))
            except (ValueError, OSError):
                scripts = None
        makefile = nearest_file(base_dir, "Makefile")
        make_targets: set[str] | None = None
        if makefile is not None:
            make_targets = set(re.findall(r"^([A-Za-z_][\w.-]*)\s*:", makefile.read_text(encoding="utf-8", errors="ignore"), re.M))
        reported: set[str] = set()

        def report_ref(idx: int, ref: str, why: str) -> None:
            if ref in reported:
                return
            reported.add(ref)
            add_finding(
                "reference",
                12,
                Finding(
                    rule_id="BLIND_REFERENCE",
                    severity="warning",
                    line=idx,
                    message=f"Blind Reference: '{ref}' {why}.",
                    paper="arXiv:2606.15828",
                    suggestion="Fix the reference or delete the rule; agents follow it and fail at runtime.",
                    deduction=4,
                ),
            )

        bases = [base_dir] + ([repo_root] if repo_root is not None and repo_root != base_dir else [])
        for idx, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
            if scripts is not None:
                for script in SCRIPT_REF_RE.findall(ln):
                    if script not in scripts:
                        report_ref(idx, f"run {script}", f"is not a script in {package_json.name}")
            if make_targets is not None:
                for target in MAKE_REF_RE.findall(ln):
                    if target not in make_targets:
                        report_ref(idx, f"make {target}", "is not a Makefile target")
            if in_f:
                continue
            for token in INLINE_CODE_RE.findall(ln):
                token = token.strip()
                if "://" in token or not PATH_TOKEN_RE.match(token):
                    continue
                if token.startswith(("./", "../")):
                    if not (base_dir / token).exists() and not is_git_ignored(repo_root, base_dir / token):
                        report_ref(idx, token, "does not exist")
                    continue
                first = token.split("/", 1)[0]
                owners = [b for b in bases if (b / first).exists()]
                if owners and not any((b / token).exists() for b in owners):
                    if any(is_git_ignored(repo_root, b / token) for b in owners):
                        continue
                    report_ref(idx, token, "does not exist")
            for m in DIR_CONTEXT_RE.finditer(ln):
                name = m.group(1) or m.group(2)
                if any((b / name).exists() for b in bases) or dir_exists_anywhere(repo_root or base_dir, name):
                    continue
                if any(is_git_ignored(repo_root, b / name) for b in bases):
                    continue
                report_ref(idx, name + "/", "is named as a directory but no such directory exists")

        stale = staleness(path, text)
        if stale is not None and stale[0] >= 40:
            commits, date, unmentioned = stale
            areas = f"; busy areas never mentioned: {', '.join(unmentioned)}" if unmentioned else ""
            add_finding(
                "freshness",
                8,
                Finding(
                    rule_id="STALE_CONTEXT",
                    severity="warning",
                    line=1,
                    message=f"Init Fossilization: last edited {date}, {commits} commits have touched this tree since{areas}.",
                    paper="arXiv:2606.15828",
                    suggestion="Re-verify every count, list, and 'does/does not' claim against the code, and ask the owner which new features agents now get wrong.",
                    deduction=5,
                ),
            )

    # 6c. Sibling divergence: CLAUDE.md and AGENTS.md side by side, neither pointing at the other
    if path.name in CONTEXT_FILE_NAMES:
        for other in CONTEXT_FILE_NAMES:
            sibling = path.parent / other
            if other == path.name or not sibling.is_file():
                continue
            sibling_text = sibling.read_text(encoding="utf-8", errors="ignore")
            if other not in text and path.name not in sibling_text:
                add_finding(
                    "conflict",
                    20,
                    Finding(
                        rule_id="SIBLING_DIVERGENCE",
                        severity="warning",
                        line=1,
                        message=f"{other} sits next to this file and neither references the other; each agent sees only half of the rules.",
                        paper="arXiv:2606.15828",
                        suggestion=f"Make one file canonical and have the other point to it, then reconcile rules that disagree (safety boundaries first).",
                        deduction=6,
                    ),
                )

    # 6d. Prose blocks: long paragraphs read as overview, not rules (arXiv:2602.11988)
    para: list[int] = []

    def flush_para() -> None:
        if not para or any(n in pinned for n in para):
            return
        para_words = sum(len(re.findall(r"\S+", lines[n - 1])) for n in para)
        if para_words > 80:
            add_finding(
                "context_bloat",
                25,
                Finding(
                    rule_id="PROSE_BLOCK",
                    severity="warning",
                    line=para[0],
                    message=f"{para_words}-word paragraph (L{para[0]}-L{para[-1]}); overviews and history narratives did not help agents.",
                    paper="arXiv:2602.11988",
                    suggestion="Keep only the rules and gotchas inside it as bullets; drop history and anything readable from the code.",
                    deduction=3,
                ),
            )

    for n, (ln, in_f) in enumerate(zip(lines, fence_mask), start=1):
        s = ln.strip()
        if in_f or not s or s.startswith(("#", "|", "\x60\x60\x60")) or re.match(r"^(?:[-*+]|\d+\.)\s", s):
            flush_para()
            para = []
            continue
        para.append(n)
    flush_para()

    # 7. Guardrail Gap (arXiv:2511.12884)
    has_guardrail = any(
        GUARDRAIL_RE.search(ln)
        for ln, in_f in zip(lines, fence_mask)
        if not in_f
    )
    if not has_guardrail and any(GUARDRAIL_RE.search(ln) for ln in referenced_sibling_text(path, text).splitlines()):
        has_guardrail = True
    if not has_guardrail:
        add_finding(
            "guardrail",
            8,
            Finding(
                rule_id="GUARDRAIL_GAP",
                severity="warning",
                line=1,
                message="Guardrail Gap: no explicit security, data-safety, or forbidden-boundary constraints detected.",
                paper="arXiv:2511.12884",
                suggestion="Add concrete hard boundaries (e.g., forbidden generated/migration paths, secrets/PII, prod safety).",
                deduction=8,
            ),
        )

    total_deduction = sum(deductions_by_cat.values())
    score = max(0, 100 - total_deduction)
    critical_count = sum(1 for f in findings if f.severity == "critical")
    warning_count = sum(1 for f in findings if f.severity == "warning")
    info_count = sum(1 for f in findings if f.severity == "info")

    return {
        "auditor_version": VERSION,
        "file": str(path),
        "score": score,
        "grade": (
            "A" if score >= 90 and critical_count == 0
            else "B" if score >= 80 and critical_count == 0
            else "C" if score >= 65
            else "D" if score >= 50
            else "F"
        ),
        "metrics": {
            "lines": total_lines,
            "words": words,
            "est_tokens": est_tokens,
            "rule_bullets": len(bullet_lines),
            "first_command_line": first_cmd_line,
            "conditional_bullets": len(conditional_lines),
            "conditional_ratio": round(cond_ratio, 3),
            "ungrounded_bullets": len(ungrounded_lines),
            "grounding_ratio": round(grounding_ratio, 3),
            "has_guardrail": has_guardrail,
            "pinned_lines": len(pinned),
            "critical_count": critical_count,
            "warning_count": warning_count,
            "info_count": info_count,
        },
        "deductions": deductions_by_cat,
        "findings": [asdict(f) for f in findings],
    }


# 8. Change safety: diff a context file against its previous version (arXiv:2511.12884, arXiv:2602.11988)
BREAKING_RULES = {"RULE_REMOVED", "RULE_WEAKENED", "ANCHOR_DROPPED", "PINNED_RULE_CHANGED"}


def normalize_rule(text: str) -> str:
    text = re.sub(r"^\s*(?:[-*+]|\d+\.)\s+", "", text)
    text = re.sub(r"[*_]{1,3}", "", text)
    return re.sub(r"\s+", " ", text).strip().lower()


def extract_rule_units(text: str) -> list[dict]:
    lines = text.splitlines()
    mask = strip_code_fences_map(lines)
    units: list[dict] = []
    for idx, (ln, in_f) in enumerate(zip(lines, mask), start=1):
        stripped = ln.strip()
        if not stripped or stripped.startswith("\x60\x60\x60") or re.match(r"^#{1,6}\s", stripped):
            continue
        if re.match(r"^\|?[\s:|-]+\|?$", stripped) or not re.search(r"\w", stripped):
            continue
        anchors = {stripped} if in_f else {t.strip() for t in INLINE_CODE_RE.findall(ln)}
        units.append({"line": idx, "raw": stripped, "norm": normalize_rule(stripped), "anchors": anchors})
    return units


def pair_score(old: dict, new: dict) -> float:
    ratio = difflib.SequenceMatcher(None, old["norm"], new["norm"]).ratio()
    if old["anchors"] and new["anchors"]:
        overlap = len(old["anchors"] & new["anchors"]) / len(old["anchors"] | new["anchors"])
        ratio = max(ratio, overlap)
    return ratio


CONTEXT_FILE_NAMES = ("CLAUDE.md", "AGENTS.md", "GEMINI.md")


def referenced_sibling_text(path: Path, text: str) -> str:
    chunks: list[str] = []
    for name in CONTEXT_FILE_NAMES:
        sibling = path.parent / name
        if name != path.name and name in text and sibling.is_file():
            chunks.append(sibling.read_text(encoding="utf-8", errors="ignore"))
    return "\n".join(chunks)


def linked_leaf_text(path: Path, text: str) -> str:
    chunks: list[str] = [referenced_sibling_text(path, text)]
    for raw_target in MD_LINK_RE.findall(text):
        target = raw_target.split("#", 1)[0].strip()
        if not target or target.startswith(("http://", "https://", "mailto:")):
            continue
        leaf = (path.parent / target).resolve()
        if leaf.is_file():
            chunks.append(leaf.read_text(encoding="utf-8", errors="ignore"))
    return "\n".join(chunks)


BOUND_RE = re.compile(r"\b(?:every|all|always|zero|only|each|any|must)\b|\b\d+(?:\.\d+)?\b")


def weakening_reason(old: str, new: str) -> str | None:
    strong_old, strong_new = len(STRONG_MODAL_RE.findall(old)), len(STRONG_MODAL_RE.findall(new))
    soft_old, soft_new = len(SOFT_MODAL_RE.findall(old)), len(SOFT_MODAL_RE.findall(new))
    if strong_new < strong_old:
        return f"strong modal words dropped ({strong_old} -> {strong_new})"
    if soft_new > soft_old:
        return f"hedging words added ({soft_old} -> {soft_new})"
    universal = {"every", "all", "always", "each", "any"}

    def bounds(text: str) -> set[str]:
        found = set(BOUND_RE.findall(text.lower()))
        return (found - universal) | ({"every/all/any"} if found & universal else set())

    bound_old, bound_new = bounds(old), bounds(new)
    if bound_old - bound_new:
        return f"scope/bound words dropped ({', '.join(sorted(bound_old - bound_new))})"
    if NEGATION_RE.search(old) and not NEGATION_RE.search(new):
        return "negation removed"
    return None


def diff_context_files(old_text: str, new_text: str, new_path: Path | None = None) -> dict:
    old_units, new_units = extract_rule_units(old_text), extract_rule_units(new_text)
    new_by_norm: dict[str, list[int]] = {}
    for i, unit in enumerate(new_units):
        new_by_norm.setdefault(unit["norm"], []).append(i)
    matched_new: set[int] = set()
    unmatched_old: list[int] = []
    for i, unit in enumerate(old_units):
        slots = [j for j in new_by_norm.get(unit["norm"], []) if j not in matched_new]
        if slots:
            matched_new.add(slots[0])
        else:
            unmatched_old.append(i)
    unmatched_new = [j for j in range(len(new_units)) if j not in matched_new]

    candidates = sorted(
        ((pair_score(old_units[i], new_units[j]), i, j) for i in unmatched_old for j in unmatched_new),
        reverse=True,
    )
    paired_old: set[int] = set()
    paired_new: set[int] = set()
    modified: list[tuple[int, int]] = []
    for score, i, j in candidates:
        if score < 0.6:
            break
        if i in paired_old or j in paired_new:
            continue
        paired_old.add(i)
        paired_new.add(j)
        modified.append((i, j))
    removed = [i for i in unmatched_old if i not in paired_old]
    added = [j for j in unmatched_new if j not in paired_new]

    leaf_text = linked_leaf_text(new_path, new_text) if new_path is not None else ""
    leaf_norm = normalize_rule(leaf_text)
    findings: list[Finding] = []

    def emit(rule_id: str, severity: str, line: int, message: str, suggestion: str) -> None:
        findings.append(Finding(rule_id, severity, line, message, "arXiv:2511.12884, arXiv:2602.11988", suggestion))

    old_pinned = pinned_lines(old_text.splitlines())
    pinned_hits: set[int] = set()
    for i in removed:
        unit = old_units[i]
        if unit["line"] in old_pinned:
            pinned_hits.add(i)
            emit("PINNED_RULE_CHANGED", "critical", unit["line"], f"Human-owned rule removed or moved (old L{unit['line']}): '{unit['raw'][:80]}'", "Restore it; only its owner may remove, move, or unmark a <!-- keep --> rule.")
            continue
        if leaf_norm and (unit["norm"] in leaf_norm or (unit["anchors"] and all(a in leaf_text for a in unit["anchors"]))):
            emit("RULE_MOVED", "info", unit["line"], f"Moved to a linked leaf doc: '{unit['raw'][:80]}'", "OK if the leaf doc is linked one level from the root.")
            continue
        strong = bool(STRONG_MODAL_RE.search(unit["raw"]) or unit["anchors"])
        gone = sorted(a for a in unit["anchors"] if len(a) >= 3 and a not in new_text and a not in leaf_text)
        gone_note = f" — artifacts gone: {', '.join(gone[:4])}" if gone else ""
        emit(
            "RULE_REMOVED",
            "critical" if strong else "warning",
            unit["line"],
            f"Removed (old L{unit['line']}): '{unit['raw'][:80]}'{gone_note}",
            "Every future session loses this rule. Confirm with the user it is obsolete, enforced elsewhere, or moved.",
        )

    for i, j in modified:
        old_unit, new_unit = old_units[i], new_units[j]
        if old_unit["line"] in old_pinned:
            pinned_hits.add(i)
            emit("PINNED_RULE_CHANGED", "critical", new_unit["line"], f"Human-owned rule reworded: '{old_unit['raw'][:60]}' -> '{new_unit['raw'][:60]}'", "Restore the owner's wording; propose the rewrite to them instead.")
            continue
        reason = weakening_reason(old_unit["raw"], new_unit["raw"])
        if reason:
            emit(
                "RULE_WEAKENED",
                "critical",
                new_unit["line"],
                f"Weakened ({reason}): '{old_unit['raw'][:60]}' -> '{new_unit['raw'][:60]}'",
                "Keep the original force unless the user agreed to relax the rule.",
            )
        else:
            emit("RULE_MODIFIED", "info", new_unit["line"], f"Reworded: '{old_unit['raw'][:60]}' -> '{new_unit['raw'][:60]}'", "Check the trigger and target action are unchanged.")

    for i, j in modified:
        old_unit = old_units[i]
        for anchor in sorted(old_unit["anchors"]):
            if len(anchor) < 3 or anchor in new_text or anchor in leaf_text:
                continue
            line = new_units[j]["line"]
            emit("ANCHOR_DROPPED", "warning", line, f"Reworded rule lost artifact '{anchor[:60]}'; it no longer appears anywhere in the file.", "A command, path or symbol the agent relied on is gone; confirm it was renamed or retired.")

    existing = [new_units[j] for j in range(len(new_units)) if j not in set(added)]
    for j in added:
        unit = new_units[j]
        emit("RULE_ADDED", "info", unit["line"], f"Added: '{unit['raw'][:80]}'", "State the source (incident or user request) for this rule to the user.")
        for other in existing:
            if difflib.SequenceMatcher(None, unit["norm"], other["norm"]).ratio() >= 0.75:
                emit("DUPLICATE_RULE", "warning", unit["line"], f"Near-duplicate of L{other['line']}: '{other['raw'][:70]}'", "Edit the existing rule instead of adding a second one.")
                break
        for other in existing:
            shared = unit["anchors"] & other["anchors"]
            if shared and bool(NEGATION_RE.search(unit["raw"])) != bool(NEGATION_RE.search(other["raw"])):
                emit(
                    "POSSIBLE_CONFLICT",
                    "warning",
                    unit["line"],
                    f"Shares {sorted(shared)[0]!r} with L{other['line']} but with opposite polarity: '{other['raw'][:70]}'",
                    "Contradictory rules make the agent pick one arbitrarily; reconcile them or ask the user.",
                )
                break

    old_lines, new_lines = len(old_text.splitlines()), len(new_text.splitlines())
    breaking = [f for f in findings if f.rule_id in BREAKING_RULES]
    return {
        "metrics": {
            "old_lines": old_lines,
            "new_lines": new_lines,
            "net_lines": new_lines - old_lines,
            "added": len(added),
            "removed": len(removed),
            "modified": len(modified),
            "breaking_count": len(breaking),
        },
        "findings": [asdict(f) for f in findings],
    }


def load_baseline(target: Path, baseline: str) -> str:
    candidate = Path(baseline)
    if candidate.is_file():
        return candidate.read_text(encoding="utf-8")
    proc = subprocess.run(
        ["git", "-C", str(target.parent.resolve()), "show", f"{baseline}:./{target.name}"],
        capture_output=True,
        text=True,
    )
    if proc.returncode != 0:
        print(f"Error: baseline '{baseline}' is neither a file nor a git revision holding {target.name}: {proc.stderr.strip()}", file=sys.stderr)
        sys.exit(2)
    return proc.stdout


def render_change_report(change: dict) -> str:
    m = change["metrics"]
    lines = [
        "",
        "### Change Report vs Baseline",
        f"- **Lines:** {m['old_lines']} -> {m['new_lines']} ({m['net_lines']:+d}) | added {m['added']} | removed {m['removed']} | reworded {m['modified']}",
        f"- **Breaking changes:** {m['breaking_count']}" + (" — each needs the user's explicit OK (re-run with --accept-breaking)" if m["breaking_count"] else ""),
    ]
    if change["findings"]:
        lines += ["", "| Sev | Rule | Line | Change | Action |", "| :--- | :--- | ---: | :--- | :--- |"]
        order = {"critical": 0, "warning": 1, "info": 2}
        for f in sorted(change["findings"], key=lambda f: (order[f["severity"]], f["line"])):
            sev = {"critical": "CRIT", "warning": "WARN", "info": "INFO"}[f["severity"]]
            msg = f["message"].replace("|", "\\|")
            sug = f["suggestion"].replace("|", "\\|")
            lines.append(f"| \x60{sev}\x60 | \x60{f['rule_id']}\x60 | L{f['line']} | {msg} | {sug} |")
    return "\n".join(lines)


def render_markdown_report(result: dict) -> str:
    m = result["metrics"]
    lines = [
        f"## Context File Audit: `{result['file']}`",
        f"- **Score:** **{result['score']}/100** (Grade `{result['grade']}`)",
        f"- **Stats:** {m['lines']} lines | ~{m['est_tokens']} est. tokens | {m['rule_bullets']} rule bullets | "
        f"first cmd: L{m['first_command_line'] or 'NONE'} | conditionals: {m['conditional_bullets']} ({m['conditional_ratio']*100:.1f}%) | "
        f"grounded: {m['grounding_ratio']*100:.0f}% ({m['ungrounded_bullets']} ungrounded) | "
        f"guardrails: {'yes' if m['has_guardrail'] else 'NO'} | human-owned lines: {m.get('pinned_lines', 0)}",
        f"- **Issues:** {m['critical_count']} critical, {m['warning_count']} warning, {m['info_count']} info",
    ]
    if not result["findings"]:
        lines.append("- **Findings:** None — clean, research-aligned context file.")
    else:
        lines.append("")
        lines.append("| Sev | Rule | Line | Finding | Fix |")
        lines.append("| :--- | :--- | ---: | :--- | :--- |")
        for f in result["findings"]:
            sev = {"critical": "CRIT", "warning": "WARN", "info": "INFO"}[f["severity"]]
            msg = f["message"].replace("|", "\\|")
            sug = f["suggestion"].replace("|", "\\|")
            lines.append(f"| `{sev}` | `{f['rule_id']}` | L{f['line']} | {msg} (`{f['paper']}`) | {sug} |")
    return "\n".join(lines)


def expand_targets(raw_targets: Iterable[str]) -> list[Path]:
    paths: list[Path] = []
    for raw in raw_targets:
        p = Path(raw)
        if p.is_dir():
            for name in ("CLAUDE.md", "AGENTS.md", "GEMINI.md"):
                paths.extend(sorted(p.rglob(name)))
        elif p.is_file():
            paths.append(p)
        else:
            print(f"Error: target not found: {raw}", file=sys.stderr)
            sys.exit(2)
    return paths


def main() -> int:
    parser = argparse.ArgumentParser(description="Audit CLAUDE.md / AGENTS.md / GEMINI.md against research-backed rules.")
    parser.add_argument("targets", nargs="*", help="File(s) or directory(ies) to audit.")
    parser.add_argument("--version", action="version", version=f"audit_context_file {VERSION}")
    parser.add_argument("--json", action="store_true", help="Output JSON instead of Markdown.")
    parser.add_argument("--min-score", type=int, default=0, help="Fail (exit 1) if any file scores below this threshold.")
    parser.add_argument("--strict", action="store_true", help="Fail (exit 1) if any critical issue exists.")
    parser.add_argument("--no-link-check", action="store_true", help="Skip checking local markdown links.")
    parser.add_argument("--no-ref-check", action="store_true", help="Skip Blind Reference checks (scripts, make targets, repo paths).")
    parser.add_argument("--no-lint-config", action="store_true", help="Do not read linter/formatter config to verify Lint Leakage.")
    parser.add_argument("--baseline", help="Previous version to diff against: a file path or a git revision (e.g. HEAD). Single target only.")
    parser.add_argument("--accept-breaking", action="store_true", help="Do not fail on breaking changes (use only after the user approved them).")
    args = parser.parse_args()

    if not args.targets:
        parser.print_help()
        return 2

    files = expand_targets(args.targets)
    if not files:
        print("No context files found.", file=sys.stderr)
        return 2

    if args.baseline and len(files) != 1:
        print("Error: --baseline needs exactly one target file.", file=sys.stderr)
        return 2

    results = [
        audit_file(f, check_links=not args.no_link_check, check_refs=not args.no_ref_check, check_lint_config=not args.no_lint_config)
        for f in files
    ]
    if args.baseline:
        target = files[0]
        results[0]["change"] = diff_context_files(load_baseline(target, args.baseline), target.read_text(encoding="utf-8"), target)

    if args.json:
        print(json.dumps(results if len(results) > 1 else results[0], indent=2))
    else:
        print("\n\n".join(render_markdown_report(r) + ("\n" + render_change_report(r["change"]) if "change" in r else "") for r in results))

    failed = False
    for r in results:
        if r["score"] < args.min_score:
            failed = True
        if args.strict and r["metrics"]["critical_count"] > 0:
            failed = True
        if "change" in r and r["change"]["metrics"]["breaking_count"] > 0 and not args.accept_breaking:
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
