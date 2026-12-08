package cli

import (
	"context"
	"fmt"
	"strconv"
)

func init() {
	// groups already holds the hosts commands, so the new ones are added to the group itself.
	for i := range groups {
		if groups[i].name != "hosts" {
			continue
		}
		groups[i].cmds = append(groups[i].cmds,
			command{"share", "<domain> <user> viewer|editor [--user OWNER]", "Share a host with an account: a viewer can look, an editor can also update it and manage its tokens.", hostsShare},
			command{"unshare", "<domain> <user> [--user OWNER]", "Stop sharing a host with an account.", hostsUnshare},
			command{"members", "<domain> [--user U] [--json]", "Show who owns a host and who it is shared with.", hostsMembers},
		)
	}
}

type member struct {
	UserID      int64  `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

func membersPath(h hostRow) string { return "/api/hosts/" + strconv.FormatInt(h.ID, 10) + "/members" }

func hostsShare(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(3, "a domain, an account and a role (viewer or editor)")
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
	if err := c.Do(ctx, "PUT", membersPath(h), map[string]string{"user": pos[1], "role": pos[2]}, nil); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "shared %s with %s as %s\n", h.Name, pos[1], pos[2])
	return nil
}

func hostsUnshare(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(2, "a domain and an account")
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
	target, err := rt.user(ctx, pos[1])
	if err != nil {
		return err
	}
	if err := c.Do(ctx, "DELETE", membersPath(h)+"/"+strconv.FormatInt(target.ID, 10), nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "%s no longer sees %s\n", target.Username, h.Name)
	return nil
}

func hostsMembers(ctx context.Context, rt *Runtime, env Env, a *args) error {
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
	var out struct{ Members []member }
	if err := c.Do(ctx, "GET", membersPath(h), nil, &out); err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, out.Members)
	}
	rows := make([][]string, len(out.Members))
	for i, m := range out.Members {
		rows[i] = []string{m.Username, m.DisplayName, m.Role}
	}
	table(env.Stdout, []string{"USERNAME", "NAME", "ROLE"}, rows)
	return nil
}
