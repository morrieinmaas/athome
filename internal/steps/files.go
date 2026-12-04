package steps

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/morrieinmaas/athome/internal/files"
	"github.com/morrieinmaas/athome/internal/run"
)

// filesDrivenEnv tells chezmoi's run_after sync script that athome runs the sync itself.
const filesDrivenEnv = "ATHOME_FILES_DRIVEN=1"

// FilesMigrate is the step before chezmoi's apply: old whole-file bodies make way
// and a user edit to an athome file is moved to backup.
func FilesMigrate() Step {
	return Step{Name: "files-migrate", Check: migrateCheck, Apply: migrateApply}
}

// FilesSync is the step right after apply: it adds athome's marked lines to the
// files the user owns.
func FilesSync() Step {
	return Step{Name: "files-sync", Check: syncCheck, Apply: syncApply}
}

// reserveBackup exports the run's backup folder once, so Go, the shell helper
// and the chezmoi scripts all use the same one. The folder itself is made by the
// first thing that moves into it.
func reserveBackup(env *Env) error {
	if os.Getenv(files.BackupDirEnv) != "" {
		return nil
	}
	return os.Setenv(files.BackupDirEnv, files.ReserveDir(env.Home, time.Now))
}

func filesEnv(ctx context.Context, env *Env) files.Env {
	o, _ := updateOpts(ctx)
	return files.Env{Home: env.Home, Interactive: env.Ask != nil, Yes: o.Yes, Stdin: os.Stdin, Stdout: os.Stdout,
		MigrateInput: func(ctx context.Context) (files.MigrateInput, error) { return migrateInput(ctx, env) }}
}

// asking runs fn with the terminal released when the progress view holds it.
func asking(env *Env, fn func() error) error {
	if env.Ask == nil || env.Ask.Around == nil {
		return fn()
	}
	var err error
	env.Ask.Around(func() { err = fn() })
	return err
}

func migrateCheck(ctx context.Context, env *Env) (bool, error) {
	// The first files call of an update, which does not run Setup, and before any
	// chezmoi script: this is where the run's backup folder is reserved.
	if err := reserveBackup(env); err != nil {
		return false, err
	}
	in, err := migrateInput(ctx, env)
	if err != nil {
		return false, err
	}
	pending, err := files.MigratePending(filesEnv(ctx, env), in)
	return !pending, err
}

func migrateApply(ctx context.Context, env *Env) error {
	in, err := migrateInput(ctx, env)
	if err != nil {
		return err
	}
	return files.Migrate(filesEnv(ctx, env), in)
}

func syncCheck(ctx context.Context, env *Env) (bool, error) {
	pending, err := files.Pending(filesEnv(ctx, env))
	return !pending, err
}

func syncApply(ctx context.Context, env *Env) error {
	return asking(env, func() error { return files.Sync(ctx, filesEnv(ctx, env)) })
}

// chezmoiOut runs chezmoi against the source this run applies. The source is
// passed because a first init has not pinned one in chezmoi's config yet.
func chezmoiOut(ctx context.Context, env *Env, args ...string) (string, error) {
	args = append(args, "--source="+sourceDir(env))
	res, err := env.Run.Run(ctx, run.Cmd{Name: "chezmoi", Args: args})
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return "", fmt.Errorf("chezmoi %s exited %d: %s", args[0], res.Code, strings.TrimSpace(res.Stderr))
	}
	return res.Stdout, nil
}

// migrateInput asks chezmoi what it last wrote and what differs now. A failing
// chezmoi is an error: without its records nothing could be told from the user's.
func migrateInput(ctx context.Context, env *Env) (files.MigrateInput, error) {
	in := files.MigrateInput{CreateOnce: createOnce(sourceDir(env))}
	var err error
	if in.LastRender, err = lastRender(ctx, env); err != nil {
		return in, err
	}
	in.Status, err = statusLines(ctx, env)
	return in, err
}

// lastRender is what chezmoi last wrote, by path relative to the home, from its
// state; empty when chezmoi has applied nothing.
func lastRender(ctx context.Context, env *Env) (map[string]string, error) {
	out := map[string]string{}
	dump, err := chezmoiOut(ctx, env, "state", "dump", "--format=json")
	if err != nil {
		return out, err
	}
	var state struct {
		EntryState map[string]struct {
			Hash string `json:"contentsSHA256"`
		} `json:"entryState"`
	}
	if strings.TrimSpace(dump) != "" {
		if err := json.Unmarshal([]byte(dump), &state); err != nil {
			return out, fmt.Errorf("chezmoi state dump: %w", err)
		}
	}
	for abs, e := range state.EntryState {
		if rel, err := filepath.Rel(env.Home, abs); err == nil && e.Hash != "" {
			out[rel] = e.Hash
		}
	}
	return out, nil
}

// statusLines is what differs between the source and the home, from `chezmoi status`.
func statusLines(ctx context.Context, env *Env) ([]files.StatusLine, error) {
	status, err := chezmoiOut(ctx, env, "status", "--exclude=scripts")
	if err != nil {
		return nil, err
	}
	var lines []files.StatusLine
	for _, l := range strings.Split(status, "\n") {
		if len(l) > 3 {
			lines = append(lines, files.StatusLine{XY: l[:2], Path: l[3:]})
		}
	}
	return lines, nil
}

var sourceAttrs = []string{"create_", "modify_", "remove_", "private_", "readonly_", "empty_", "executable_", "exact_", "symlink_", "literal_"}

// createOnce lists the targets of the source's create_ files, written once and
// then the user's.
func createOnce(source string) map[string]bool {
	out := map[string]bool{}
	filepath.WalkDir(source, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "create_") {
			return nil
		}
		rel, _ := filepath.Rel(source, p)
		var parts []string
		for _, seg := range strings.Split(rel, string(filepath.Separator)) {
			parts = append(parts, targetName(seg))
		}
		out[filepath.Join(parts...)] = true
		return nil
	})
	return out
}

// targetName is a source path segment as chezmoi names its target.
func targetName(seg string) string {
	for stripped := true; stripped; {
		stripped = false
		for _, a := range sourceAttrs {
			if rest, ok := strings.CutPrefix(seg, a); ok {
				seg, stripped = rest, true
			}
		}
	}
	if rest, ok := strings.CutPrefix(seg, "dot_"); ok {
		seg = "." + rest
	}
	return strings.TrimSuffix(seg, ".tmpl")
}

// warnOnFail is the init list's version of a files step: a failure is a warning
// and a follow-up line, as for the other baseline steps, and the run goes on.
// The update list keeps the hard failure.
func warnOnFail(s Step) Step {
	warn := func(env *Env, err error) {
		baselineWarn(env, "%s: %v", s.Name, err)
		appendFollowup(env, "step "+s.Name+" failed during bootstrap; re-run `athome update` to finish.")
	}
	return Step{
		Name: s.Name,
		Check: func(ctx context.Context, env *Env) (bool, error) {
			done, err := s.Check(ctx, env)
			if err != nil {
				warn(env, err)
				return true, nil
			}
			return done, nil
		},
		Apply: func(ctx context.Context, env *Env) error {
			if err := s.Apply(ctx, env); err != nil {
				warn(env, err)
			}
			return nil
		},
	}
}

// initFilesMigrate is the init list's migrate step. chezmoi cannot report status
// until it has rendered its config from the template, and on a first init that
// has not happened yet, so the config is regenerated first, as the apply that
// follows would do anyway.
func initFilesMigrate() Step {
	s := FilesMigrate()
	regen := func(ctx context.Context, env *Env) error {
		return updateRun(ctx, env, run.Cmd{Name: "chezmoi", Args: []string{"init", "--no-tty", "--promptDefaults", "--source=" + sourceDir(env)}})
	}
	check, apply := s.Check, s.Apply
	// A check stays read only: where chezmoi cannot report yet, the step is pending
	// and its apply regenerates the config.
	s.Check = func(ctx context.Context, env *Env) (bool, error) {
		if done, err := check(ctx, env); err == nil {
			return done, nil
		}
		return false, nil
	}
	s.Apply = func(ctx context.Context, env *Env) error {
		if err := regen(ctx, env); err != nil {
			return err
		}
		return apply(ctx, env)
	}
	return s
}

// FilesMigrateInput is the input of files-migrate for a caller with no run in
// progress (`athome files sync` run by hand): the source is the one chezmoi has
// pinned. It must not run inside a chezmoi script, which holds chezmoi's lock.
// chezmoi having applied nothing (an empty state) means nothing to migrate, and
// `chezmoi status` is not asked then, since it needs a source.
func FilesMigrateInput(ctx context.Context, r run.Runner, home string) (files.MigrateInput, error) {
	res, err := r.Run(ctx, run.Cmd{Name: "chezmoi", Args: []string{"source-path"}})
	if err != nil {
		return files.MigrateInput{}, err
	}
	src := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || src == "" {
		return files.MigrateInput{}, fmt.Errorf("chezmoi source-path exited %d with %q: %s", res.Code, src, strings.TrimSpace(res.Stderr))
	}
	env := &Env{Run: r, Home: home, Source: src}
	in := files.MigrateInput{CreateOnce: createOnce(src)}
	if in.LastRender, err = lastRender(ctx, env); err != nil || len(in.LastRender) == 0 {
		return in, err
	}
	in.Status, err = statusLines(ctx, env)
	return in, err
}
