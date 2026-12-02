package steps

// Interface stub for the TUI revision (build B). The implementation gives
// reexecEnviron a fromHome parameter (or keeps this name) and deletes this file.

// reexecEnvironFrom is reexecEnviron plus ATHOME_FROM_HOME=1 when fromHome is set.
func reexecEnvironFrom(base []string, fromHome bool) []string { return reexecEnviron(base) }
