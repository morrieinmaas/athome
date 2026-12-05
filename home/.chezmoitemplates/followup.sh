# shellcheck shell=bash
# Helper: append a manual follow-up note (printed by bootstrap.sh at end).
followup() {
  if [[ -n "${ATHOME_FOLLOWUP_LOG:-}" ]]; then
    printf '  • %s\n' "$*" >> "$ATHOME_FOLLOWUP_LOG"
  fi
}
