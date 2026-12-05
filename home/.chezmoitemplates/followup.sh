# shellcheck shell=bash
# Helper: append a manual follow-up note (printed by bootstrap.sh at end).
# A run_once script keeps an inline copy when switching would rerun it with side effects.
followup() {
  if [[ -n "${ATHOME_FOLLOWUP_LOG:-}" ]]; then
    printf '  • %s\n' "$*" >> "$ATHOME_FOLLOWUP_LOG"
  fi
}
