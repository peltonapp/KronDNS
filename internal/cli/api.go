package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/peltonapp/krondns/internal/server"
	"github.com/peltonapp/krondns/internal/store/db"
)

// page is the envelope every list endpoint answers with.
type page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

// fetchAll reads every page of a list endpoint, 100 rows at a time.
func fetchAll[T any](ctx context.Context, c *server.LocalClient, path string, q string) ([]T, error) {
	var out []T
	for n := 1; ; n++ {
		var p page[T]
		v := url.Values{"page": {strconv.Itoa(n)}, "size": {"100"}}
		if q != "" {
			v.Set("q", q)
		}
		if err := c.Do(ctx, "GET", path+"?"+v.Encode(), nil, &p); err != nil {
			return nil, err
		}
		out = append(out, p.Items...)
		if len(out) >= p.Total || len(p.Items) == 0 {
			return out, nil
		}
	}
}

// user finds an account by username or email.
func (rt *Runtime) user(ctx context.Context, login string) (db.User, error) {
	u, err := rt.Store.Q.GetUserByLogin(ctx, login)
	if errors.Is(err, sql.ErrNoRows) {
		return db.User{}, fmt.Errorf("no user %q", login)
	}
	return u, err
}

// admins lists the administrators, oldest first.
func (rt *Runtime) admins(ctx context.Context) ([]db.User, error) {
	all, err := rt.Store.Q.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	var out []db.User
	for _, u := range all {
		if u.Role == "admin" {
			out = append(out, u)
		}
	}
	return out, nil
}

// client returns an API client acting as the named user, or as the oldest administrator
// when none is named (hosts and credentials belong to whoever created them).
func (rt *Runtime) client(ctx context.Context, login string, admin bool) (*server.LocalClient, db.User, error) {
	var u db.User
	if login != "" {
		var err error
		if u, err = rt.user(ctx, login); err != nil {
			return nil, u, err
		}
		if admin && u.Role != "admin" {
			return nil, u, fmt.Errorf("%s is not an administrator", u.Username)
		}
	} else {
		as, err := rt.admins(ctx)
		if err != nil {
			return nil, u, err
		}
		if len(as) == 0 {
			return nil, u, errors.New("there is no administrator yet: finish the setup in the browser first")
		}
		u = as[0]
	}
	return server.NewLocalClient(rt.Deps, u), u, nil
}

// asUser is the --user flag: whose hosts and credentials a command works on.
func asUser(a *args) string { return a.flag("user") }

func confirm(env Env, a *args, question string) error {
	if a.yes() {
		return nil
	}
	return usage("%s — add --yes to confirm", strings.TrimSuffix(question, "?"))
}
