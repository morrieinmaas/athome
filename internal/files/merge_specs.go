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

// wholeRecord is the record of a file athome wrote whole: every value, on the
// lines R14 lets athome own, and every other line (comments, headers).
func wholeRecord(file []byte, ls []leaf) record {
	lines, keys := leafLines(ls), leafValues(ls)
	for ptr := range keys {
		if lines[ptr] == nil {
			delete(keys, ptr) // a value with no line of its own is the user's (R14)
		}
	}
	if other := otherLines(file, lines); len(other) > 0 {
		lines[rootPtr] = other
	}
	return record{keys: keys, lines: lines}
}

// leafLines is the lines each value is written on, by pointer. A line that more
// than one value sits on (a JSONC object written on one line) is recorded for
// none: an edit of one of them would change the other's line, and R11 does not
// let athome edit a line that is not wholly its own.
func leafLines(ls []leaf) map[string][]string {
	sitting := map[int]int{}
	for _, l := range ls {
		for i := range splitLines([]byte(l.text)) {
			sitting[l.line+i]++
		}
	}
	lines := map[string][]string{}
	for _, l := range ls {
		own := splitLines([]byte(l.text))
		if !l.shared && soleLines(sitting, l, len(own)) {
			lines[l.ptr] = own
		}
	}
	return lines
}

func soleLines(sitting map[int]int, l leaf, n int) bool {
	for i := 0; i < n; i++ {
		if sitting[l.line+i] != 1 {
			return false
		}
	}
	return true
}

// adopt is the seeding of a file that was edited before athome gave up writing
// it: a key written exactly as the fragment writes it (the same lines, on lines
// of its own) becomes athome's; any other key the user holds, a changed value or
// the same value with a comment on its line, is theirs and is reported.
func adopt(have, want []leaf, key func(string) string) (keys map[string]any, lines map[string][]string, notes []string) {
	cur := map[string]leaf{}
	for _, l := range have {
		cur[l.ptr] = l
	}
	own := leafLines(have)
	keys, lines = map[string]any{}, map[string][]string{}
	for _, w := range want {
		l, there := cur[w.ptr]
		switch {
		case !there:
		case reflect.DeepEqual(l.val, w.val) && slices.EqualFunc(splitLines([]byte(l.text)), splitLines([]byte(w.text)), func(a, b string) bool { return key(a) == key(b) }) && own[w.ptr] != nil:
			keys[w.ptr], lines[w.ptr] = w.val, own[w.ptr]
		default:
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
