package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/peltonapp/krondns/internal/backup"
)

var backupCommands = []command{
	{"list", "[--json]", "List backups, newest first.", backupList},
	{"create", "[--json]", "Make a backup now.", backupCreate},
	{"restore", "<name> --yes", "Replace everything with a backup (a pre-restore backup is made first). Best done while the server is stopped.", backupRestore},
	{"delete", "<name> --yes", "Delete a backup file.", backupDelete},
	{"path", "<name>", "Print the file path of a backup (to copy it elsewhere).", backupPath},
}

func size(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", max(1, n>>10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

func backupList(ctx context.Context, rt *Runtime, env Env, a *args) error {
	items, err := rt.Backups.List()
	if err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, items)
	}
	rows := make([][]string, len(items))
	for i, b := range items {
		note := ""
		if b.Problem != "" {
			note = b.Problem
		} else if b.KeyMatch != nil && !*b.KeyMatch {
			note = "made with a different secret key"
		}
		rows[i] = []string{b.Name, b.Kind, size(b.Size), dash(b.Version), note}
	}
	table(env.Stdout, []string{"NAME", "KIND", "SIZE", "VERSION", "NOTE"}, rows)
	return nil
}

func backupCreate(ctx context.Context, rt *Runtime, env Env, a *args) error {
	info, err := rt.Backups.Create(ctx, backup.KindManual)
	if err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, info)
	}
	fmt.Fprintf(env.Stdout, "created %s (%s)\n", info.Name, size(info.Size))
	return nil
}

func backupRestore(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a backup name")
	if err != nil {
		return err
	}
	if err := confirm(env, a, "restore "+pos[0]+"? Everything in KronDNS is replaced by what it holds"); err != nil {
		return err
	}
	info, err := rt.Backups.Restore(ctx, pos[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "restored %s. People who were signed in may need to sign in again.\n", info.Name)
	return nil
}

func backupDelete(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a backup name")
	if err != nil {
		return err
	}
	if err := confirm(env, a, "delete "+pos[0]+"?"); err != nil {
		return err
	}
	if err := rt.Backups.Delete(pos[0]); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "deleted %s\n", pos[0])
	return nil
}

func backupPath(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a backup name")
	if err != nil {
		return err
	}
	p, err := rt.Backups.Path(pos[0])
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, strings.TrimSpace(p))
	return nil
}
