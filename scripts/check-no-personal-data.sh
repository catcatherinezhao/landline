#!/usr/bin/env bash
# Pre-commit & CLI scanner to prevent committing personal data, private paths,
# or credentials into this open-source repository.
#
# This script intentionally contains ZERO personal strings. Configure user-local
# personal patterns in:
#   ${LANDLINE_DENYLIST_FILE:-$HOME/.config/landline/personal-denylist.txt}
# (one fixed case-insensitive string per line; prefix with "re:" for regex;
#  blank lines and "#" comments are ignored).
#
# Usage:
#   scripts/check-no-personal-data.sh            # scan git staged files
#   scripts/check-no-personal-data.sh --all      # scan all git-tracked files
#   scripts/check-no-personal-data.sh FILE ...   # scan specific files

set -euo pipefail

MODE="staged"
FILES=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --all)
      MODE="all"
      shift
      ;;
    --staged)
      MODE="staged"
      shift
      ;;
    -h|--help)
      sed -n '2,15p' "$0"
      exit 0
      ;;
    *)
      MODE="files"
      FILES+=("$1")
      shift
      ;;
  esac
done

DENYLIST_FILE="${LANDLINE_DENYLIST_FILE:-$HOME/.config/landline/personal-denylist.txt}"

python3 - "$MODE" "$DENYLIST_FILE" ${FILES[@]+"${FILES[@]}"} <<'PYEOF'
import os
import re
import subprocess
import sys

mode = sys.argv[1]
denylist_path = sys.argv[2]
explicit_files = sys.argv[3:]

# Generic built-in structural rules (zero personal data hardcoded).
GENERIC_USER_PLACEHOLDERS = {
    "alice", "bob", "charlie", "demo", "dev", "example", "foo", "bar",
    "landline", "me", "runner", "runneradmin", "test", "ubuntu", "user",
    "username", "you", "yourname", "your-user", "your_user",
}
GENERIC_VOLUME_PLACEHOLDERS = {
    "backup", "data", "disk", "example", "external", "macintosh hd", "test", "volume",
}
FAKE_SSNS = {"000-00-0000", "111-11-1111", "123-45-6789", "999-99-9999"}

RE_USER_HOME = re.compile(r"(?:/Users|/home)/([A-Za-z0-9._-]+)/")
RE_VOLUME = re.compile(r"/Volumes/([A-Za-z0-9 ._-]+)")
RE_PRIVATE_KEY = re.compile(r"-----BEGIN ([A-Z0-9 ]+ )?PRIVATE KEY-----")
RE_SECRET_TOKEN = re.compile(
    r"\b(?:sk-ant-[A-Za-z0-9_-]{10,}|sk-proj-[A-Za-z0-9_-]{10,}|"
    r"ops_eyJ[A-Za-z0-9_-]{10,}|ghp_[A-Za-z0-9]{20,}|"
    r"xox[baprs]-[A-Za-z0-9-]{10,}|AIza[0-9A-Za-z_-]{30,})\b"
)
RE_SSN = re.compile(r"\b([0-9]{3}-[0-9]{2}-[0-9]{4})\b")

local_literals = []
local_regexes = []

if denylist_path and os.path.isfile(denylist_path):
    with open(denylist_path, "r", encoding="utf-8", errors="ignore") as f:
        for idx, raw in enumerate(f, 1):
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            if line.startswith("re:"):
                pattern = line[3:].strip()
                if pattern:
                    local_regexes.append((idx, re.compile(pattern, re.IGNORECASE)))
            else:
                local_literals.append((idx, line.lower()))

extra_env = os.environ.get("LANDLINE_EXTRA_DENYLIST", "")
for idx, item in enumerate(re.split(r"[\n|]", extra_env), 1):
    item = item.strip()
    if item:
        local_literals.append((f"env-{idx}", item.lower()))


def is_binary(data: bytes) -> bool:
    return b"\x00" in data[:8192]


def get_targets():
    if mode == "files":
        for p in explicit_files:
            if os.path.isfile(p):
                with open(p, "rb") as f:
                    yield p, f.read()
    elif mode == "all":
        out = subprocess.check_output(["git", "ls-files", "-z"])
        for raw in out.split(b"\x00"):
            if not raw:
                continue
            p = raw.decode("utf-8", errors="surrogateescape")
            if os.path.isfile(p):
                with open(p, "rb") as f:
                    yield p, f.read()
    else:
        out = subprocess.check_output(
            ["git", "diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z"]
        )
        for raw in out.split(b"\x00"):
            if not raw:
                continue
            p = raw.decode("utf-8", errors="surrogateescape")
            try:
                blob = subprocess.check_output(["git", "show", f":{p}"])
            except subprocess.CalledProcessError:
                continue
            yield p, blob


violations = []

for path, blob in get_targets():
    if is_binary(blob):
        continue
    text = blob.decode("utf-8", errors="replace")
    for lineno, line in enumerate(text.splitlines(), 1):
        low = line.lower()

        # 1. Local personal denylist (never bypassed by allow comments).
        for rule_id, lit in local_literals:
            if lit in low:
                violations.append((path, lineno, f"local-denylist:{rule_id}"))
        for rule_id, rx in local_regexes:
            if rx.search(line):
                violations.append((path, lineno, f"local-denylist-re:{rule_id}"))

        # 2. Private keys and API secret prefixes (never bypassed).
        if RE_PRIVATE_KEY.search(line):
            violations.append((path, lineno, "generic:private-key"))
        for m in RE_SECRET_TOKEN.finditer(line):
            tok_low = m.group(0).lower()
            if not any(tag in tok_low for tag in ("gotest", "example", "dummy", "fake", "placeholder")):
                violations.append((path, lineno, "generic:secret-token"))

        if "personal-data-ok" in line:
            continue

        # 3. Non-placeholder absolute user home paths.
        for m in RE_USER_HOME.finditer(line):
            user = m.group(1).lower()
            if user not in GENERIC_USER_PLACEHOLDERS:
                violations.append((path, lineno, "generic:user-home-path"))

        # 4. Mounted personal volume paths.
        for m in RE_VOLUME.finditer(line):
            vol = m.group(1).strip().lower()
            if vol not in GENERIC_VOLUME_PLACEHOLDERS:
                violations.append((path, lineno, "generic:mounted-volume-path"))

        # 5. US SSN-shaped numbers.
        for m in RE_SSN.finditer(line):
            if m.group(1) not in FAKE_SSNS:
                violations.append((path, lineno, "generic:ssn-pattern"))

if violations:
    seen = set()
    print("ERROR: Personal data or private path detected; commit blocked.", file=sys.stderr)
    for path, lineno, rule in violations:
        key = (path, lineno, rule)
        if key in seen:
            continue
        seen.add(key)
        print(f"  {path}:{lineno}  [{rule}]", file=sys.stderr)
    print(
        "Fix: remove personal data, private paths, or secrets before committing.",
        file=sys.stderr,
    )
    sys.exit(1)

sys.exit(0)
PYEOF
