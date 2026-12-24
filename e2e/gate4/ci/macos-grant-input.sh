#!/usr/bin/env bash
# Grants the Gate 4 harness binary permission to post synthetic input on a
# disposable macOS CI runner by adding Accessibility and PostEvent rows to the
# TCC databases. GitHub-hosted macOS runners ship with SIP disabled, which makes
# the system TCC.db writable. Never run this on a personal machine.
set -euo pipefail

# This rewrites the system TCC database and grants /bin/bash input control. It
# only runs on a disposable GitHub-hosted runner and refuses anywhere else.
if [ "${CI:-}" != "true" ] || [ "${GITHUB_ACTIONS:-}" != "true" ] || [ "${RUNNER_ENVIRONMENT:-}" != "github-hosted" ]; then
  echo "REFUSED: macos-grant-input.sh only runs on a GitHub-hosted CI runner (needs CI=true, GITHUB_ACTIONS=true, RUNNER_ENVIRONMENT=github-hosted). It never runs on a developer Mac." >&2
  exit 1
fi

BIN="${1:?usage: macos-grant-input.sh <absolute path of the binary that posts events>}"
mkdir -p "$(dirname "$BIN")"

echo "SIP: $(csrutil status 2>&1 || true)"
NOW="$(date +%s)"
grant() {
  local db="$1" service="$2" client="$3"
  # Columns (macOS 12+): service, client, client_type(1=path), auth_value(2=allowed),
  # auth_reason(4=system set), auth_version, csreq, policy_id,
  # indirect_object_identifier_type, indirect_object_identifier,
  # indirect_object_code_identity, flags, last_modified, pid, pid_version,
  # boot_uuid, last_reminded.
  local sql="INSERT OR REPLACE INTO access VALUES('$service','$client',1,2,4,1,NULL,NULL,0,'UNUSED',NULL,0,$NOW,NULL,NULL,'UNUSED',$NOW);"
  if [ "$db" = system ]; then
    sudo sqlite3 "/Library/Application Support/com.apple.TCC/TCC.db" "$sql"
  else
    sqlite3 "$HOME/Library/Application Support/com.apple.TCC/TCC.db" "$sql"
  fi
}

for client in "$BIN" /bin/bash; do
  # GATE4_EXTRA_TCC adds services, for example kTCCServiceScreenCapture for the
  # parity runner's screenshots.
  for service in kTCCServiceAccessibility kTCCServicePostEvent ${GATE4_EXTRA_TCC:-}; do
    if grant system "$service" "$client"; then
      echo "granted $service to $client (system TCC.db)"
    else
      echo "WARN: could not write system TCC.db for $service/$client" >&2
    fi
    grant user "$service" "$client" 2>/dev/null && echo "granted $service to $client (user TCC.db)" || true
  done
done
