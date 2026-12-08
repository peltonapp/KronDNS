package cli

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type auditRow struct {
	At         string         `json:"at"`
	Actor      string         `json:"actor"`
	Action     string         `json:"action"`
	TargetType string         `json:"targetType"`
	Target     string         `json:"target"`
	Detail     map[string]any `json:"detail"`
	IP         string         `json:"ip,omitempty"`
}

func init() {
	groups = append(groups, group{"audit", "Who did what (admin)", []command{
		{"list", "[words or action:host actor:arne type:user ip:cli] [--limit N] [--json]", "Show the audit log, newest first (the latest 50 unless --limit says otherwise).", auditList},
	}})
}

func auditList(ctx context.Context, rt *Runtime, env Env, a *args) error {
	c, _, err := rt.client(ctx, asUser(a), true)
	if err != nil {
		return err
	}
	limit := 50
	if v := a.flag("limit"); v != "" {
		if _, err := fmt.Sscan(v, &limit); err != nil || limit < 1 {
			return usage("--limit must be a positive number")
		}
	}
	var p page[auditRow]
	if err := c.Do(ctx, "GET", "/api/audit?size="+strconv.Itoa(min(limit, 100))+"&q="+url.QueryEscape(strings.Join(a.pos, " ")), nil, &p); err != nil {
		return err
	}
	rows := p.Items
	if len(rows) > limit {
		rows = rows[:limit]
	}
	if a.json() {
		return printJSON(env.Stdout, rows)
	}
	out := make([][]string, len(rows))
	for i, r := range rows {
		out[i] = []string{r.At[:19], dash(r.Actor), r.Action, dash(r.Target), dash(r.IP)}
	}
	table(env.Stdout, []string{"TIME (UTC)", "ACTOR", "ACTION", "TARGET", "FROM"}, out)
	return nil
}
