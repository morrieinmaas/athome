package files

import (
	"fmt"
	"strings"
)

// ghosttyKeys lists the keys a ghostty file sets, in order, without the includes.
// repeatable keys take several values, so one in config does not replace athome's.
var repeatable = map[string]bool{"keybind": true, "palette": true, "font-family": true, "font-feature": true, "font-variation": true, "env": true, "link": true}

func ghosttyKeys(lines []string) []string {
	var keys []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		k, _, ok := strings.Cut(l, "=")
		k = strings.TrimSpace(k)
		if !ok || strings.HasPrefix(l, "#") || k == "config-file" || repeatable[k] {
			continue
		}
		keys = append(keys, k)
	}
	return keys
}

// ghosttyOverrides reports each key of the user's config that athome's file sets
// too: ghostty loads config-file includes after the whole file, so athome wins.
func ghosttyOverrides(config, athome []string) []string {
	set := map[string]bool{}
	for _, k := range ghosttyKeys(athome) {
		set[k] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, k := range ghosttyKeys(config) {
		if set[k] && !seen[k] {
			seen[k] = true
			out = append(out, fmt.Sprintf("ghostty: %s in config is overridden by athome; move it to ~/.config/ghostty/local", k))
		}
	}
	return out
}
