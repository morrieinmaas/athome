# shellcheck shell=bash
# Helper: append a manual follow-up note (printed by bootstrap.sh at end).
# Scripts whose rerun has side effects keep an inline copy, since switching
# would rerun them: run_onchange_03, run_once_08, run_once_after_20.
followup() {
  if [[ -n "${ATHOME_FOLLOWUP_LOG:-}" ]]; then
    printf '  • %s\n' "$*" >> "$ATHOME_FOLLOWUP_LOG"
  fi
}
