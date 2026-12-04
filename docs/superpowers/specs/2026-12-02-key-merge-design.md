# Key merge for tools without an include (A2)

Status: draft, 2026-12-02. Issue: to be linked. Starts after A1 (`2026-12-02-nondestructive-config-design.md`) merges.

## Goal

- The configs of tools with no include mechanism become user files; athome keeps only the keys it wants in them, through a tracked 3-way key merge in `internal/files`.

## Decisions

### Scope

- Targets, with format:
  - TOML: starship, bottom, btm, superfile, worktrunk, `direnv.toml`;
  - YAML: gh `config.yml`, lazygit, lazydocker;
  - JSONC: zed `settings.json`, opencode, opensessions, fastfetch;
  - INI: matterhorn `config.ini`;
  - bat flags: bat `config`;
  - whole-file: zed `keymap.json` and the smug project files `~/.config/smug/{misc,personal,sidebiz,work}.yaml`.
- The whole-file list is explicit; nothing is detected from content.
- athome's desired content is a fragment chezmoi renders to `~/.config/athome/files/<tool>/<name>`.
- The targets leave A1's owned list and its safety net; chezmoi no longer writes them.

### State

- A1's `state.json` target entry gains, for a merge target: `keys`, a JSON Pointer into the parsed file mapped to athome's last-written value (`""` is the whole file); `lines`, the exact lines athome wrote by pointer (R11); `replace`, the sha256 of a file untouched since athome wrote it (R16); `kept`, the keys adoption left the user's, reported until the fragment drops them or athome takes them over (the user deleted the key and a sync wrote it); `adopt`, set by `files-migrate` for a file edited before the upgrade, so the next sync seeds `keys` from what matches the fragment; and `backedUp`, true once the original is in a backup folder.

### Merge rule per key path

- Values are compared whole; an array or a list of objects is one value.
- Missing and never recorded: added and recorded.
- Equal to its recorded value: updated to the new desired value.
- Different from its recorded value: kept; reported `kept your value: <pointer>`.
- Recorded but deleted by the user: stays deleted; reported `removed by you: <pointer>`.
- Recorded, still as athome wrote it (value and line), and no longer desired: its own lines are removed, and its record dropped. A container (a TOML/INI section header, a YAML parent map line, JSONC braces) is never removed (R12).
- Present but never recorded: never touched. A value the user changed before the upgrade is not recorded either and is reported `kept your value: <pointer>` on every sync, from the target's `kept` list, until the fragment drops the key or athome takes it over (the user deleted it and a sync wrote it).
- A file in which one pointer appears twice, or an object or map holds a repeated key at any depth, is unparsable; the check is part of each codec's parse.
- Type clash: where the user has a container and athome wants a value (or the reverse), the key is reported `kept your value: <pointer>` and nothing is touched; edits act only on a value at the exact pointer, never on a container.
- A failed teardown of a file reports it and keeps that file's state entry.
- YAML flow style is never scanned or edited: a flow value is the user's (`kept your value` when it differs), and a key whose ancestor or target map is flow is a clash. Keep-chomping block scalars (`|+`, `>+`) make the file unparsable.
- A lone CR is not a line ending athome edits (unparsable). A file that ends without a line ending keeps ending without one when a key is removed again.
- Guards, for every codec, before anything is written: R11 is the primary guard and R10 the backstop. A merge that fails either writes nothing, keeps the state and reports `could not merge: <path>: <cause>`. An edit a codec refuses for the file's shape (`errClash`) leaves that key the user's; the file and the record change only when an edit worked. Values are compared with their digits and bytes kept (`json.Number`, raw strings).
- R11, the line guard (primary, independent of every codec): the state records the exact lines athome wrote, per pointer (`lines`; the lines of a container athome made, a header or braces, under the container's own pointer; a seeded file records each value's lines, an adopted key the lines it was found on, and only when they equal the fragment's lines for that key: a key with a comment on its line is the user's, `kept your value`). Each edit is diffed by lines. Every original line it removes or changes must be blank or equal, byte for byte, to a line recorded for the pointer being edited (and, for a value, lie on that value's own lines); the line then leaves the record. For JSONC a line that only gained or lost a trailing comma is the user's line still. Anything else writes nothing and reports `could not merge: <path>: line N is not one athome wrote for <pointer>`. A pointer's lines are dropped once it is reported `kept your value` or `removed by you`, and a user value that happens to equal the wanted one is not adopted. Consequences: a key whose line the user edited (a comment appended, `2` changed to `2.0` or `0x2`) is the user's, `kept your value`, never deleted and never overwritten; a line of the user's is never athome's because its text matches a line athome wrote for another pointer; a JSONC object with its members or closing brace on one line is not edited (`kept your value`).
- R12: athome never removes a container (a TOML/INI section header, a YAML parent map line, JSONC object braces). Drop and teardown delete only a key's own lines, and an emptied container it made stays in the file (an empty `[a]`, a bare `a:` or a JSONC `"a": {` followed by a line `}` is the cost). A file athome created is moved to backup at teardown when what is left is only blank lines and lines athome recorded for its containers; otherwise it stays. A repeated INI section header makes the file unparsable. A YAML list/scalar flip rewrites the entry in place.
- R13: in YAML a key with no value text at all (`n:`, not `null` or `~`) is an empty map, as `{}` is in JSONC and `[n]` in TOML: it can be filled (a JSONC object can be filled only when it spans lines, `{\n}`; a one-line `{}` is the user's line and a clash), and a value wanted where the user has one is a clash (`kept your value`). A file `files-migrate` finds untouched since athome wrote it is athome's whole: it is marked created and its comment, header and parent lines are recorded too, so teardown moves it to backup. JSONC numbers are decoded with their digits; for a format with no reference decoder (INI, bat) the check also compares the codec's own reading of each untouched value. A line that more than one value sits on (a JSONC object written on one line, as in the shipped fastfetch file) is never recorded as athome's, when seeding or adopting: those keys stay the user's, `kept your value`.
- R14: athome records (owns) only a line that holds exactly one value and no brace or bracket of a container, or a second value. Any line that also holds the opening or closing brace of the object the value is in, or another value, is the user's, when seeding, adopting and writing: a JSONC `set` or `del` of a member that shares its line with its object's braces is a clash (`kept your value`). A trailing block comment that runs past its line is not split to insert a member (a clash). Adoption compares the found and the fragment's lines as the guard does (a JSON line without its trailing comma).
- R15: a fragment may not use TOML arrays of tables (`[[a]]`), which the merge does not carry: the fragment is refused (`could not parse: <fragment path>`), so nothing is dropped silently. worktrunk's `sc` alias is the inline array `sc = [ { fetch = "..." }, { create = "..." } ]`, which wt reads as the same two steps. A value that spans lines takes the file's line ending, and a value set back to an empty YAML map leaves `key:` without a trailing space.
- R16: a file `files-migrate` finds byte-equal to chezmoi's last render is wholly athome's: it is recorded as created, with every value on the lines R14 allows and every other line, and the next sync writes the current fragment over it whole (state `replace`, the sha256 of the bytes seeded; the original goes to backup), but only while the file is still byte-equal to what was seeded: a file edited since (before the sync, or after a crash and a second `files-migrate`) is merged with the seeded record instead, so every line the user edited is theirs (R11) and every other key follows the new fragment; a key is recorded only for a value that has lines of its own (R14), so an upgrade leaves nothing pending, which replaces old shapes such as `[[aliases.sc]]` cleanly. An edited file is adopted key by key, and a key the fragment wants where the file has an array of tables (`[[aliases.sc]]` against `sc`) is a clash (`kept your value`). Values are compared with CRLF inside strings read as LF, so a multi-line TOML string compares equal in a CRLF file. A failure to read athome's own output again is `could not merge`, not `could not parse`.
- R17: a target is marked seeded the first time athome touches it in any way (`files-migrate` considers it, before any early exit, or a sync plans it; a skipped migrate step does not run for the mark alone, and the sync that follows marks the target), and only a target not yet marked may be seeded or adopted; so `files-migrate` seeds a target at most once per install: the state keeps a top-level `seeded` list that a teardown does not clear (a target missing or unparsable at the first migrate is marked too) (chezmoi keeps its record of the old file, so a second migrate would seed again and claim a line the user typed since). After a teardown a re-sync treats the file as an existing user file with no record: athome adds only the keys that are missing and owns only the lines it writes. A deleted target file is a fresh start: the next sync creates it from the fragment, marks it created, and clears that target's kept and removed-by-you notes.
- R10, the backstop for what a line diff cannot see (a key put inside a block scalar): the original and the result are decoded; the result must read back, every value the run did not plan to touch must decode the same, and every planned value must be there. The decoders are not the codec's own scanner, and each untouched pointer is compared by decoded value: JSONC through `hujson.Standardize` and `encoding/json` with `UseNumber`, TOML through go-toml `Unmarshal`, YAML through `yaml.v3` `Unmarshal`. A decoder error on the result fails the check. INI has no reference decoder, so it is kept simple instead: a line that is not a header, a `key = value` or `key: value` (whichever separator comes first) or a comment, an indented continuation line included, makes the file unparsable. aws config keeps its own, unchanged parser. R10 is a backstop over the values the codec lists; a value it does not list (a TOML `[[array]]` entry) is protected by R11, which covers every line of the file.
- A TOML table that is defined without a header (dotted keys, an inline table) is a clash for that key only.
- mergeKeys recovers a codec panic into `could not merge: <path>` and leaves the file untouched.
- Property test: `FuzzMergeRoundTrip<Codec>` (seeded with every fixture) holds that a merge either fails and leaves the file alone, or gives a file the codec still reads with the user's values unchanged. The user then edits the text (a comment appended to an athome line, a container's lines deleted and an empty one written, a line written next to athome's, a value changed or an athome line deleted or copied, a line the next fragment wants written by hand); a second merge brings a changed fragment (new values, list/scalar flips, dropped keys) and teardown follows. At every step every line a user wrote is still in the file. Teardown does not promise the original bytes: a container athome made stays (R12).
- A report names the file after the pointer, e.g. `kept your value: /add_newline (.config/starship.toml)`; `could not parse: <path>` is followed by the cause in brackets, and a failed edit reports `could not merge: <path>: <cause>`.
- The file is backed up (A1's run folder) before athome's first edit of it.
- An unparsable target is left untouched; reported `could not parse: <path>`; sync exits 0.

### Edits are byte splices

- athome never re-serialises a file; it splices bytes at positions the parser reports, except JSONC, which is edited through hujson's syntax tree (it packs back to the same bytes where nothing changed).
- Parser per format:
  - TOML: `github.com/pelletier/go-toml/v2` (`unstable` parser for positions, the decoder for values);
  - JSONC: `github.com/tailscale/hujson` (comments and trailing commas kept);
  - INI: a line scanner;
  - YAML: `gopkg.in/yaml.v3` for validation, values and node positions; a list or flow collection is one value, replaced whole; no other YAML shape is merged. Anchors, aliases, tags, merge keys and any repeated key at any depth make the file unparsable. A double-quoted escape yaml.v3 rejects (`\/`) makes the file unparsable.
- Insertion points:
  - a top-level TOML key or INI key goes before the first table or section;
  - a key of a table or section goes after that table's last key line;
  - a missing table or section is appended at the end, after one blank line;
  - a JSONC key goes after the last member of its object, keeping the object's trailing comma style;
  - a YAML key goes after the last key of its map, at that map's indent.
- Line endings follow the file (CRLF kept).
- bat flags: one line per flag, keyed on the flag name; repeatable flags (`--map-syntax`) are keyed on the flag plus its first argument.
- A whole-file target is replaced only when its recorded value equals the file; otherwise kept and reported. One athome no longer wants (an empty fragment) moves to backup and is removed.
- A file with no final line ending keeps none after an insertion, and gets its original bytes back when the key is removed.

### Migration seeding

- `files-migrate` (A1) runs before `athome files sync` on every install: the state flag `migrated`, set by `files-migrate` and kept through a teardown, is false until it has run. `MigratePending` is true until then, and `athome files sync` itself runs the seeding part of `files-migrate` (and only that: the stubs, drop-ins and safety net belong before a chezmoi apply, which a manual sync is not) first when the flag is not set, so seeding always comes before the sync (R17); the full `files-migrate` stays pending for the update that applies. When the input cannot be had (chezmoi fails), the sync reports `could not migrate: <cause>`, the merge targets wait the same way (untouched, unmarked) and every other target still syncs. Inside a chezmoi script (`CHEZMOI=1`; chezmoi holds its state lock there, so a script must not call chezmoi) on an install that has not migrated, the sync plans no merge target, marks none seeded and prints and reports one plain line (`` tool configs (starship, bottom, btm, and N more) wait: run `athome files sync` ``); every other target syncs as usual. `chezmoi source-path` printing nothing is an error, and an empty `chezmoi state dump` (nothing ever applied) means nothing to migrate.
- A target is seeded at most once per install (R17): the first time `files-migrate` considers it, or a sync plans it, it is marked `seeded`; only an unmarked target is seeded or adopted.
- File byte-equal to chezmoi's last render: it is athome's whole (R16). It is recorded as created, with every value on the lines R14 allows and every other line, and the next sync replaces it with the fragment while it is still as seeded.
- Otherwise: the file is the user's. The next sync adopts it key by key: a key written exactly as the fragment writes it (the same lines, on lines of its own) becomes athome's; any other key is the user's and is reported `kept your value` on every sync (the target's `kept` list).

## Acceptance criteria

1. A missing key is added at the documented insertion point.
2. A key at its recorded value is updated when athome's desired value changes.
3. A key the user changed survives, and `athome status` lists `kept your value`.
4. A recorded key the user deleted stays deleted, and status lists `removed by you`.
5. A key athome stops wanting is removed when still at its recorded value, and kept otherwise.
6. Keys athome never recorded, their comments and their formatting stay byte-identical.
7. bat flags merge per flag, and per flag plus first argument for repeatable ones.
8. A whole-file target is replaced only while it equals its recorded value.
9. Seeding on upgrade makes the next sync update unchanged files, and leaves user-changed keys alone.
10. An unparsable target is untouched, reported, and sync exits 0.
11. After teardown, the keys athome added are gone, every line of the user's is still there, and a container athome made stays (R12); a target that only added root keys is byte-identical to its pre-athome content.

## Edge cases

1. CRLF file: inserted lines use CRLF.
2. Unicode in values and comments: unchanged.
3. JSONC with comments and trailing commas: both kept.
4. An array differing in one element: one changed value.
5. A key present before athome's first write: never recorded or touched.
6. A 1 MB file with nothing to change: byte-identical.
7. A YAML list of objects: compared and replaced whole.

## Test list

Layers: `files`, `status` and `teardown` are Go unit tests in `internal/<name>` (`TestSeedMatching` and `TestSeedEdited` live in `internal/files`, next to `Migrate` and `Sync`, which the `steps` call); e2e is `test/e2e/verify-user-files.sh`.

- `files` `TestTOMLTopLevelAdd` (AC1): `theme = "x"\n[a]\nb = 1\n` with desired `add_newline = false` gives `theme = "x"\nadd_newline = false\n[a]\nb = 1\n`.
- `files` `TestTOMLTableAdd` (AC1): `[a]\nb = 1\n\n[c]\n` with desired `a.d = 2` gives `[a]\nb = 1\nd = 2\n\n[c]\n`.
- `files` `TestTOMLTableMissing` (AC1): `x = 1\n` with desired `character.success_symbol = ">"` gives `x = 1\n\n[character]\nsuccess_symbol = ">"\n`.
- `files` `TestTOMLUpdate` (AC2): `add_newline = false\n`, recorded `false`, desired `true` gives `add_newline = true\n`.
- `files` `TestTOMLKept` (AC3): `add_newline = true\n`, recorded `false`, desired `false` is unchanged; report `kept your value: /add_newline`.
- `files` `TestTOMLDeleted` (AC4): `x = 1\n`, recorded `/add_newline: false`, desired `false` is unchanged; report `removed by you: /add_newline`.
- `files` `TestTOMLDropped` (AC5): `x = 1\nold = 2\n`, recorded `/old: 2`, not desired, gives `x = 1\n`; with `old = 3\n` the line stays.
- `files` `TestTOMLUnknown` (AC6): `# mine\nfoo   =  1 # c\n` with desired `bar = 2` keeps the first two lines byte-identical.
- `files` `TestYAMLAdd` (AC1): `git_protocol: https\nprompt: enabled\n` with desired `editor: nvim` gives the input plus `editor: nvim\n`.
- `files` `TestYAMLNested` (AC1): `gui:\n  theme:\n    x: 1\n` with desired `gui.showIcons: true` gives `gui:\n  theme:\n    x: 1\n  showIcons: true\n`.
- `files` `TestYAMLListWhole` (E7): `aliases:\n  - a: 1\n`, recorded `[{"a":1}]`, desired `[{"a":2}]` gives `aliases:\n  - a: 2\n`.
- `files` `TestJSONCAdd` (AC1, E3): `{\n  // c\n  "a": 1,\n}\n` with desired `"b": 2` gives `{\n  // c\n  "a": 1,\n  "b": 2,\n}\n`.
- `files` `TestJSONCNoTrailing` (AC1): `{"a": 1}\n` with desired `"b": 2` gives `{"a": 1}\n` with `kept your value: /b` (R11: a one-line object is the user's line).
- `files` `TestINIAdd` (AC1): `[s]\na = 1\n\n[t]\n` with desired `s.b = 2` gives `[s]\na = 1\nb = 2\n\n[t]\n`.
- `files` `TestINITopLevel` (AC1): `[s]\na = 1\n` with desired top-level `x = 1` gives `x = 1\n[s]\na = 1\n`.
- `files` `TestBatFlags` (AC7): `--style=plain\n--theme="a"\n`, recorded `--theme="a"`, desired `--theme="b"` gives `--style=plain\n--theme="b"\n`.
- `files` `TestBatRepeatable` (AC7): `--map-syntax "*.conf:INI"\n` with desired `--map-syntax "*.tmpl:Go"` gives both lines.
- `files` `TestWholeFile` (AC8): Zed `keymap.json` `[]` recorded `[]`, desired `[{"bindings":{}}]` is replaced; `[{"x":1}]` with the same record is kept and reported at `""`.
- `files` `TestCRLF` (E1): `a = 1\r\n` with desired `b = 2` gives `a = 1\r\nb = 2\r\n`.
- `files` `TestUnicode` (E2): `name = "büro-π" # ✓\n` with desired `b = 2` keeps line 1 byte-identical.
- `files` `TestArrayWhole` (E4): `x = [1, 2, 3]\n`, recorded `[1, 2]`, desired `[1, 4]` is unchanged and reported kept.
- `files` `TestPreexisting` (E5): `a = 1\n`, no record, desired `a = 2` gives `a = 1\n`, and `keys` has no `/a`.
- `files` `TestLarge` (E6): a 1 MB TOML file with nothing to change is byte-identical.
- `files` `TestUnparsable` (AC10): `a = = 1\n` is unchanged, report `could not parse: .config/starship.toml`, exit 0.
- `files` `TestFirstEditBackup` (AC6): the first edit of `starship.toml` puts the original under `backup/<ts>/.config/starship.toml`; a second edit adds none.
- `files` `TestSeedMatching` (AC9): `starship.toml` equal to its hash with `add_newline = false` seeds `/add_newline: false`; a sync with desired `true` writes `true`.
- `files` `TestSeedEdited` (AC9): an edited file with `add_newline = true` and `format = "x"`, desired `true` and `"y"`, seeds only `/add_newline`; `format` is reported kept.
- `status` `TestStatusMerge` (AC3, AC4, AC10): `reports` with the three merge lines prints each once.
- `teardown` `TestTeardownMerge` (AC11): `theme = "x"\n` after a merge that added `add_newline` and teardown is `theme = "x"\n`.
- e2e (AC3, AC9): apply A1, set `add_newline = true` in `~/.config/starship.toml`, apply A2; the value stays and `athome status` lists `kept your value: /add_newline`.

## Out of scope

- Merging YAML shapes other than maps of scalars and whole lists.
- Formats not listed above.
- Changing athome's settings.
