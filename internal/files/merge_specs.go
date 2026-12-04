package files

import (
	"errors"
	"reflect"
	"slices"
	"strings"
)

// mergeSpec is one user file athome keeps keys in: the target, the fragment
// chezmoi renders for it, and the file's format.
type mergeSpec struct {
	rel, frag string
	c         codec
}

func mergeTarget(tool, rel string, c codec) mergeSpec {
	return mergeSpec{rel: rel, frag: ".config/athome/files/" + tool + "/" + rel[strings.LastIndex(rel, "/")+1:], c: c}
}

// mergeSpecs are the tools with no include of their own (spec, "Scope").
var mergeSpecs = []mergeSpec{
	mergeTarget("starship", ".config/starship.toml", tomlCodec),
	mergeTarget("bottom", ".config/bottom/bottom.toml", tomlCodec),
	mergeTarget("btm", ".config/btm/btm.toml", tomlCodec),
	mergeTarget("superfile", ".config/superfile/config.toml", tomlCodec),
	mergeTarget("worktrunk", ".config/worktrunk/config.toml", tomlCodec),
	mergeTarget("direnv", ".config/direnv/direnv.toml", tomlCodec),
	mergeTarget("gh", ".config/gh/config.yml", yamlCodec),
	mergeTarget("lazygit", ".config/lazygit/config.yml", yamlCodec),
	mergeTarget("lazydocker", ".config/lazydocker/config.yml", yamlCodec),
	mergeTarget("zed", ".config/zed/settings.json", jsoncCodec),
	mergeTarget("opencode", ".config/opencode/opencode.json", jsoncCodec),
	mergeTarget("opensessions", ".config/opensessions/config.json", jsoncCodec),
	mergeTarget("fastfetch", ".config/fastfetch/config.jsonc", jsoncCodec),
	mergeTarget("matterhorn", ".config/matterhorn/config.ini", iniCodec),
	mergeTarget("bat", ".config/bat/config", batCodec),
	mergeTarget("zed", ".config/zed/keymap.json", wholeCodec),
	mergeTarget("smug", ".config/smug/misc.yaml", wholeCodec),
	mergeTarget("smug", ".config/smug/personal.yaml", wholeCodec),
	mergeTarget("smug", ".config/smug/sidebiz.yaml", wholeCodec),
	mergeTarget("smug", ".config/smug/work.yaml", wholeCodec),
}

// leafValues maps each pointer of a file to its value.
func leafValues(ls []leaf) map[string]any {
	m := make(map[string]any, len(ls))
	for _, l := range ls {
		m[l.ptr] = l.val
	}
	return m
}

// leafLines is the lines each value is written on, by pointer.
func leafLines(ls []leaf) map[string][]string {
	lines := map[string][]string{}
	for _, l := range ls {
		lines[l.ptr] = splitLines([]byte(l.text))
	}
	return lines
}

// adopt is the seeding of a file that was edited before athome gave up writing
// it: a key written exactly as the fragment writes it (the same lines) becomes
// athome's; any other key the user holds, a changed value or the same value with
// a comment on its line, is theirs and is reported.
func adopt(have, want []leaf) (keys map[string]any, lines map[string][]string, notes []string) {
	cur := map[string]leaf{}
	for _, l := range have {
		cur[l.ptr] = l
	}
	keys, lines = map[string]any{}, map[string][]string{}
	for _, w := range want {
		if l, there := cur[w.ptr]; there && reflect.DeepEqual(l.val, w.val) && slices.Equal(splitLines([]byte(l.text)), splitLines([]byte(w.text))) {
			keys[w.ptr], lines[w.ptr] = w.val, splitLines([]byte(l.text))
		} else if there {
			notes = append(notes, noteKept+w.ptr)
		}
	}
	return keys, lines, notes
}

// mergeFailure is the report of a file that could not be merged: unreadable
// (with the cause) or an edit that failed.
func mergeFailure(rel string, err error) string {
	var bad *parseError
	if errors.As(err, &bad) {
		return reportUnparsable + rel + " (" + firstLine(bad.Error()) + ")"
	}
	return reportMerge + rel + ": " + firstLine(err.Error())
}

func firstLine(s string) string { return strings.SplitN(s, "\n", 2)[0] }
