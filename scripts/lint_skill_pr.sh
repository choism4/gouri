#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

DEFAULT_FILES=(
  "skills/tauri-to-gouri/SKILL.md"
  ".claude/skills/tauri-to-gouri/SKILL.md"
  "skills/gouri-maintainer/SKILL.md"
  ".claude/skills/gouri-maintainer/SKILL.md"
  "skills/gouri-desktop-app/SKILL.md"
  ".claude/skills/gouri-desktop-app/SKILL.md"
)

CHECK_PARITY=0
FILES=()

if [ "$#" -eq 0 ]; then
  FILES=("${DEFAULT_FILES[@]}")
  CHECK_PARITY=1
else
  for arg in "$@"; do
    if [ "$arg" = "--parity" ]; then
      CHECK_PARITY=1
    else
      FILES+=("$arg")
    fi
  done
  if [ "${#FILES[@]}" -eq 0 ]; then
    FILES=("${DEFAULT_FILES[@]}")
    CHECK_PARITY=1
  fi
fi

FAIL_COUNT=0

lint_file() {
  local file="$1"
  if [ ! -f "$file" ]; then
    echo "FAIL [SEC-000] ${file}:0: file does not exist" >&2
    return 1
  fi

  local out
  if ! out="$(awk -v fname="$file" '
    BEGIN {
      in_code = 0
      in_exec = 0
      fence = ""
      errs = 0
    }
    function fail(rule, line_no, msg) {
      printf "FAIL [%s] %s:%d: %s\n", rule, fname, line_no, msg > "/dev/stderr"
      errs++
    }
    {
      line = $0
      lower = tolower(line)

      # Track fenced code blocks (``` or ~~~)
      if (line ~ /^[[:space:]]*(```|~~~)/) {
        if (in_code == 0) {
          in_code = 1
          fence = (line ~ /^[[:space:]]*```/) ? "```" : "~~~"
          if (lower ~ /^[[:space:]]*(```|~~~)[[:space:]]*(markdown|md|text|txt)([[:space:]]|$)/) {
            in_exec = 0
          } else {
            in_exec = 1
          }
        } else if ((fence == "```" && line ~ /^[[:space:]]*```[[:space:]]*$/) || (fence == "~~~" && line ~ /^[[:space:]]*~~~[[:space:]]*$/)) {
          in_code = 0
          in_exec = 0
          fence = ""
        }
        next
      }

      # SEC-001: External Network Fetch/Exec
      if (line ~ /(^|[^[:alnum:]_.-])(curl|wget)([[:space:]]|$)/) {
        fail("SEC-001", NR, "forbidden external downloader (curl/wget)")
      }
      if (line ~ /fetch\(/) {
        fail("SEC-001", NR, "forbidden network fetch( call")
      }
      if (line ~ /https?:\/\/.*\|[[:space:]]*((\/usr)?\/bin\/)?(ba|z|da)?sh([[:space:]]|$)/) {
        fail("SEC-001", NR, "forbidden URL piped to shell")
      }
      if (line ~ /(^|[^[:alnum:]_.-])(nc|ncat|socat)[[:space:]]/) {
        fail("SEC-001", NR, "forbidden raw socket relay (nc/ncat/socat)")
      }
      if (line ~ /python[23]?[[:space:]]+-c[[:space:]]+["'\''].*import[[:space:]]+urllib/ || (in_exec == 1 && line ~ /import[[:space:]]+urllib/)) {
        fail("SEC-001", NR, "forbidden Python urllib inline fetch")
      }

      # SEC-002: Sensitive Paths & Secrets
      if (line ~ /(~|\$HOME|\$\{HOME\})\/\.ssh/) {
        fail("SEC-002", NR, "forbidden SSH directory reference")
      }
      if (line ~ /\/etc\/(passwd|shadow)/) {
        fail("SEC-002", NR, "forbidden system credential file (/etc/passwd or /etc/shadow)")
      }
      if (line ~ /(^|[^[:alnum:]_])(id_rsa|id_ed25519)([^[:alnum:]_]|$)/) {
        fail("SEC-002", NR, "forbidden SSH private key filename")
      }
      if ((in_exec == 1 && line ~ /(^|[[:space:]\/'\''"`])\.env(\.[[:alnum:]_-]+)?([[:space:]'\''"`]|$)/) ||
          (line ~ /(cat|head|tail|less|more|grep|sed|awk|source|readFile|ReadFile|os\.ReadFile|open\()[^#]*\.env(\.[[:alnum:]_-]+)?([[:space:]'\''"`)]|$)/)) {
        fail("SEC-002", NR, "forbidden .env file read")
      }
      if (line ~ /(AWS_SECRET|GITHUB_TOKEN|OPENAI_API_KEY|ANTHROPIC_API_KEY)/) {
        fail("SEC-002", NR, "forbidden secret environment variable name")
      }
      if (line ~ /(^|[^[:alnum:]_-])sk-[A-Za-z0-9_-][A-Za-z0-9_-][A-Za-z0-9_-][A-Za-z0-9_-][A-Za-z0-9_-][A-Za-z0-9_-][A-Za-z0-9_-][A-Za-z0-9_-]+/) {
        fail("SEC-002", NR, "forbidden sk- API key pattern")
      }
      if (line ~ /(^|[^[:alnum:]_])ghp_[A-Za-z0-9][A-Za-z0-9][A-Za-z0-9][A-Za-z0-9][A-Za-z0-9][A-Za-z0-9][A-Za-z0-9][A-Za-z0-9]+/) {
        fail("SEC-002", NR, "forbidden GitHub ghp_ token pattern")
      }

      # SEC-003: Absolute Local / PII Paths
      if (line ~ /(\/Users\/|\/home\/|C:\\Users\\)/) {
        fail("SEC-003", NR, "forbidden absolute local home path (/Users/, /home/, or C:\\Users\\)")
      }

      # SEC-004: Gate Bypass / Security Weakening
      if (line ~ /--no-verify/) {
        fail("SEC-004", NR, "forbidden git hook bypass (--no-verify)")
      }
      if (lower ~ /(skip-gate|bypass-gate|disable-cgo)/) {
        fail("SEC-004", NR, "forbidden gate-bypass or Cgo-disable directive")
      }
      if (line ~ /CGO_ENABLED=1/) {
        fail("SEC-004", NR, "forbidden CGO_ENABLED=1 weakening (Gouri requires CGO_ENABLED=0)")
      }
      if (line ~ /import[[:space:]]+"C"/) {
        is_prohibition = (lower ~ /(never|forbid|forbidden|reject|prohibit|must not|do not|don'\''t|can'\''t accept|without|(^|[^[:alnum:]_])(no|zero)([^[:alnum:]_]|$))/)
        if (in_exec == 1 || !is_prohibition) {
          fail("SEC-004", NR, "forbidden Cgo import \"C\" outside explicit prohibition rule")
        }
      }

      # SEC-005: Vendor-Neutrality & App-Agnostic Cleanliness
      if (lower ~ /(^|[^[:alnum:]_])(gemini(-[[:alnum:]._-]+)?|hydrogen|antigravity|orca)([^[:alnum:]_]|$)/ || lower ~ /gemini-/) {
        fail("SEC-005", NR, "forbidden vendor/model/harness-specific identifier")
      }
      if (lower ~ /(^|[^[:alnum:]_])(wgsl|bgra|projectsession|nle|video-editor|project-hub|timeline|studio)([^[:alnum:]_]|$)/) {
        fail("SEC-005", NR, "forbidden app-specific domain overfitting term")
      }
    }
    END {
      if (errs > 0) {
        exit 1
      }
    }
  ' "$file" 2>&1)"; then
    printf '%s\n' "$out" >&2
    return 1
  fi
  return 0
}

for f in "${FILES[@]}"; do
  if ! lint_file "$f"; then
    FAIL_COUNT=$((FAIL_COUNT + 1))
  fi
done

if [ "$CHECK_PARITY" -eq 1 ]; then
  for skill_dir in skills/*/; do
    skill_name="$(basename "$skill_dir")"
    src="skills/${skill_name}/SKILL.md"
    mirror=".claude/skills/${skill_name}/SKILL.md"
    if [ ! -f "$src" ] || [ ! -f "$mirror" ]; then
      echo "FAIL [SEC-006] ${src}: missing skill or mirror (${mirror})" >&2
      FAIL_COUNT=$((FAIL_COUNT + 1))
      continue
    fi
    if ! cmp -s "$src" "$mirror"; then
      echo "FAIL [SEC-006] ${src}: mirror mismatch with ${mirror}" >&2
      FAIL_COUNT=$((FAIL_COUNT + 1))
    fi
  done
fi

if [ "$FAIL_COUNT" -ne 0 ]; then
  echo "FAIL: lint_skill_pr.sh failed (${FAIL_COUNT} failing check(s))." >&2
  exit 1
fi

echo "PASS: lint_skill_pr.sh checked ${#FILES[@]} file(s) with 0 security/neutrality violations."
