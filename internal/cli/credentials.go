package cli

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/server"
)

type credRow struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
}

var credentialCommands = []command{
	{"list", "[words or kind:cloudflare] [--user U] [--json]", "List credentials (the secrets are never shown).", credList},
	{"kinds", "", "List the supported providers and the fields each one needs.", credKinds},
	{"add", "--kind K --name N --field key=value ... [--user U]", "Add a credential; it is checked with the provider first. Use key=- to read a value from stdin.", credAdd},
	{"delete", "<name|id> --yes [--user U]", "Delete a credential no host uses.", credDelete},
}

func credList(ctx context.Context, rt *Runtime, env Env, a *args) error {
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	rows, err := fetchAll[credRow](ctx, c, "/api/providers", strings.Join(a.pos, " "))
	if err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, rows)
	}
	out := make([][]string, len(rows))
	for i, r := range rows {
		out[i] = []string{strconv.FormatInt(r.ID, 10), r.Name, r.Kind, r.CreatedAt[:10]}
	}
	table(env.Stdout, []string{"ID", "NAME", "PROVIDER", "CREATED"}, out)
	return nil
}

func credKinds(ctx context.Context, rt *Runtime, env Env, a *args) error {
	kinds := provider.Kinds()
	if a.json() {
		return printJSON(env.Stdout, kinds)
	}
	for _, k := range kinds {
		fields := make([]string, len(k.Fields))
		for i, f := range k.Fields {
			fields[i] = f.Key
		}
		fmt.Fprintf(env.Stdout, "%-12s %s  (fields: %s)\n", k.ID, k.Label, strings.Join(fields, ", "))
	}
	return nil
}

// findCredential resolves a name or numeric id to one of the user's credentials.
func findCredential(ctx context.Context, c *server.LocalClient, ref string) (credRow, error) {
	rows, err := fetchAll[credRow](ctx, c, "/api/providers", "")
	if err != nil {
		return credRow{}, err
	}
	id, _ := strconv.ParseInt(ref, 10, 64)
	for _, r := range rows {
		if r.ID == id || strings.EqualFold(r.Name, ref) {
			return r, nil
		}
	}
	return credRow{}, fmt.Errorf("no credential %q (see \"krondns credentials list\")", ref)
}

func credAdd(ctx context.Context, rt *Runtime, env Env, a *args) error {
	kind, name := a.flag("kind"), a.flag("name")
	if kind == "" || name == "" {
		return usage("--kind and --name are required (\"krondns credentials kinds\" lists the providers)")
	}
	fields := map[string]string{}
	var stdin *bufio.Reader
	for _, kv := range a.all("field") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return usage("--field takes key=value, got %q", kv)
		}
		if v == "-" {
			if stdin == nil {
				stdin = bufio.NewReader(env.Stdin)
			}
			line, _ := stdin.ReadString('\n')
			v = strings.TrimRight(line, "\r\n")
		}
		fields[k] = v
	}
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	var out credRow
	if err := c.Do(ctx, "POST", "/api/providers", map[string]any{"kind": kind, "name": name, "credentials": fields}, &out); err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, out)
	}
	fmt.Fprintf(env.Stdout, "added credential %s (%s)\n", out.Name, out.Kind)
	return nil
}

func credDelete(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a credential name or id")
	if err != nil {
		return err
	}
	if err := confirm(env, a, "delete credential "+pos[0]+"?"); err != nil {
		return err
	}
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	cred, err := findCredential(ctx, c, pos[0])
	if err != nil {
		return err
	}
	if err := c.Do(ctx, "DELETE", "/api/providers/"+strconv.FormatInt(cred.ID, 10), nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "deleted credential %s\n", cred.Name)
	return nil
}
