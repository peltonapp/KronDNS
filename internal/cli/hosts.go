package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/peltonapp/krondns/internal/server"
)

type hostRec struct {
	ID        int64  `json:"id"`
	Provider  string `json:"provider"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	LastError string `json:"lastError,omitempty"`
}

type hostRow struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	Mode    string    `json:"mode"`
	IPv4    string    `json:"ipv4,omitempty"`
	IPv6    string    `json:"ipv6,omitempty"`
	Records []hostRec `json:"records"`
}

var hostsCommands = []command{
	{"list", "[words or mode:push status:error provider:name] [--user U] [--json]", "List hosts with the state of their records.", hostsList},
	{"add", "<domain> --credential <name|id> [--mode detect|push] [--type a,aaaa] [--ttl N] [--zone Z] [--user U]", "Add a host. A push host also gets its first token, shown once.", hostsAdd},
	{"delete", "<domain>... --yes [--user U]", "Delete hosts from KronDNS (their DNS records at the provider stay).", hostsDelete},
	{"sync", "[<domain>...] [--user U]", "Look up the address again and update now (all hosts when none is named).", hostsSync},
	{"token", "<domain> [--label L] [--user U]", "Create a push token for a host. The token is shown once.", hostsToken},
}

func hostsList(ctx context.Context, rt *Runtime, env Env, a *args) error {
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	rows, err := fetchAll[hostRow](ctx, c, "/api/hosts", strings.Join(a.pos, " "))
	if err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, rows)
	}
	out := make([][]string, len(rows))
	for i, h := range rows {
		out[i] = []string{h.Name, h.Mode, dash(h.IPv4), dash(h.IPv6), summary(h.Records)}
	}
	table(env.Stdout, []string{"HOST", "MODE", "IPV4", "IPV6", "RECORDS"}, out)
	return nil
}

// summary is "A ok, AAAA error" for a host's records.
func summary(recs []hostRec) string {
	parts := make([]string, len(recs))
	for i, r := range recs {
		parts[i] = r.Type + " " + r.Status
	}
	return dash(strings.Join(parts, ", "))
}

// hostID finds one of the user's hosts by its exact domain name.
func hostID(ctx context.Context, c *server.LocalClient, domain string) (hostRow, error) {
	rows, err := fetchAll[hostRow](ctx, c, "/api/hosts", strconv.Quote(domain))
	if err != nil {
		return hostRow{}, err
	}
	for _, h := range rows {
		if strings.EqualFold(h.Name, domain) {
			return h, nil
		}
	}
	return hostRow{}, fmt.Errorf("no host %q", domain)
}

func hostsAdd(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a domain")
	if err != nil {
		return err
	}
	if a.flag("credential") == "" {
		return usage("--credential is required (see \"krondns credentials list\")")
	}
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	cred, err := findCredential(ctx, c, a.flag("credential"))
	if err != nil {
		return err
	}
	mode := a.flag("mode")
	if mode == "" {
		mode = "detect"
	}
	types := []string{"A"}
	if t := a.flag("type"); t != "" {
		types = nil
		for _, x := range strings.Split(strings.ToUpper(t), ",") {
			types = append(types, strings.TrimSpace(x))
		}
	}
	ttl := 120
	if v := a.flag("ttl"); v != "" {
		if ttl, err = strconv.Atoi(v); err != nil {
			return usage("--ttl must be a number of seconds")
		}
	}
	body := map[string]any{"domain": pos[0], "mode": mode, "providerId": cred.ID, "types": types, "ttl": ttl}
	if z := a.flag("zone"); z != "" {
		body["zone"] = z
	}
	var out struct{ Host hostRow }
	if err := c.Do(ctx, "POST", "/api/hosts", body, &out); err != nil {
		return err
	}
	var token map[string]any
	if mode == "push" {
		if err := c.Do(ctx, "POST", "/api/hosts/"+strconv.FormatInt(out.Host.ID, 10)+"/tokens", map[string]string{"label": "default"}, &token); err != nil {
			return err
		}
	}
	if a.json() {
		return printJSON(env.Stdout, map[string]any{"host": out.Host, "token": token})
	}
	fmt.Fprintf(env.Stdout, "added %s (%s)\n", out.Host.Name, mode)
	if token != nil {
		fmt.Fprintf(env.Stdout, "token (shown once): %v\n", token["token"])
	}
	fmt.Fprintln(env.Stdout, "The running server applies the records within a few seconds.")
	return nil
}

func hostsDelete(ctx context.Context, rt *Runtime, env Env, a *args) error {
	if len(a.pos) == 0 {
		return usage("expected at least one domain")
	}
	if err := confirm(env, a, fmt.Sprintf("delete %d host(s)?", len(a.pos))); err != nil {
		return err
	}
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	var ids []int64
	for _, d := range a.pos {
		h, err := hostID(ctx, c, d)
		if err != nil {
			return err
		}
		ids = append(ids, h.ID)
	}
	var out struct{ Deleted int }
	if err := c.Do(ctx, "POST", "/api/hosts/bulk-delete", map[string]any{"ids": ids}, &out); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "deleted %d host(s)\n", out.Deleted)
	return nil
}

func hostsSync(ctx context.Context, rt *Runtime, env Env, a *args) error {
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	body := map[string]any{}
	if len(a.pos) > 0 {
		ids := []int64{}
		for _, d := range a.pos {
			h, err := hostID(ctx, c, d)
			if err != nil {
				return err
			}
			ids = append(ids, h.ID)
		}
		body["ids"] = ids
	}
	var out struct {
		Hosts []struct {
			Name          string
			RecordsQueued int
		}
		Detected    map[string]string
		DetectError string
	}
	if err := c.Do(ctx, "POST", "/api/hosts/sync", body, &out); err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, out)
	}
	queued := 0
	for _, h := range out.Hosts {
		queued += h.RecordsQueued
	}
	fmt.Fprintf(env.Stdout, "%d host(s) checked, %d record(s) queued\n", len(out.Hosts), queued)
	if out.DetectError != "" {
		fmt.Fprintf(env.Stdout, "could not find the public address: %s\n", out.DetectError)
	}
	return nil
}

func hostsToken(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a domain")
	if err != nil {
		return err
	}
	c, _, err := rt.client(ctx, asUser(a), false)
	if err != nil {
		return err
	}
	h, err := hostID(ctx, c, pos[0])
	if err != nil {
		return err
	}
	var out struct{ Prefix, Token string }
	if err := c.Do(ctx, "POST", "/api/hosts/"+strconv.FormatInt(h.ID, 10)+"/tokens", map[string]string{"label": a.flag("label")}, &out); err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, out)
	}
	fmt.Fprintf(env.Stdout, "token for %s (shown once): %s\n", h.Name, out.Token)
	return nil
}
