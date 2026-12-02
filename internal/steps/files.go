package steps

import (
	"context"
	"encoding/json"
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

// ensureBackup creates the run's backup folder once and exports it, so the
// shell helper and the chezmoi scripts use the same one.
func ensureBackup(env *Env) error {
	if os.Getenv(files.BackupDirEnv) != "" {
		return nil
	}
	r, err := files.NewRun(env.Home, time.Now)
	if err != nil {
		return err
	}
	return os.Setenv(files.BackupDirEnv, r.Dir())
}

func filesEnv(ctx context.Context, env *Env) files.Env {
	o, _ := updateOpts(ctx)
	return files.Env{Home: env.Home, Interactive: env.Ask != nil, Yes: o.Yes, Stdin: os.Stdin, Stdout: os.Stdout}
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
	pending, err := files.MigratePending(filesEnv(ctx, env), migrateInput(ctx, env))
	return !pending, err
}

func migrateApply(ctx context.Context, env *Env) error {
	if err := ensureBackup(env); err != nil {
		return err
	}
	return files.Migrate(filesEnv(ctx, env), migrateInput(ctx, env))
}

func syncCheck(ctx context.Context, env *Env) (bool, error) {
	pending, err := files.Pending(filesEnv(ctx, env))
	return !pending, err
}

func syncApply(ctx context.Context, env *Env) error {
	if err := ensureBackup(env); err != nil {
		return err
	}
	return asking(env, func() error { return files.Sync(ctx, filesEnv(ctx, env)) })
}

// migrateInput asks chezmoi what it last wrote and what differs now. A failing
// chezmoi gives no records, so nothing is taken for athome's own.
func migrateInput(ctx context.Context, env *Env) files.MigrateInput {
	in := files.MigrateInput{LastRender: map[string]string{}, CreateOnce: createOnce(sourceDir(env))}
	if res, err := env.Run.Run(ctx, run.Cmd{Name: "chezmoi", Args: []string{"state", "dump", "--format=json"}}); err == nil && res.Code == 0 {
		var dump struct {
			EntryState map[string]struct {
				Hash string `json:"contentsSHA256"`
			} `json:"entryState"`
		}
		if json.Unmarshal([]byte(res.Stdout), &dump) == nil {
			for abs, e := range dump.EntryState {
				if rel, err := filepath.Rel(env.Home, abs); err == nil && e.Hash != "" {
					in.LastRender[rel] = e.Hash
				}
			}
		}
	}
	if res, err := env.Run.Run(ctx, run.Cmd{Name: "chezmoi", Args: []string{"status", "--exclude=scripts"}}); err == nil && res.Code == 0 {
		for _, l := range strings.Split(res.Stdout, "\n") {
			if len(l) > 3 {
				in.Status = append(in.Status, files.StatusLine{XY: l[:2], Path: l[3:]})
			}
		}
	}
	return in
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
