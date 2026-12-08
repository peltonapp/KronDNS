package cli

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/server"
	"github.com/peltonapp/krondns/internal/store/db"
)

type userRow struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
	Role        string `json:"role"`
	CreatedAt   string `json:"createdAt"`
}

var usersCommands = []command{
	{"list", "[words or role:admin] [--json]", "List accounts.", usersList},
	{"create", "<username> [--email E] [--name N] [--role user|admin] [--password-stdin]", "Create an account. The password is asked for, or read from stdin.", usersCreate},
	{"role", "<username> admin|user", "Change an account's role.", usersRole},
	{"delete", "<username> --yes", "Delete an account with its hosts, records and tokens.", usersDelete},
	{"reset-2fa", "<username>", "Turn off two-factor sign-in for an account (a lost phone and no recovery codes).", usersReset2FA},
	{"reset-password", "<username> [--password-stdin]", "Set a new password and sign the account out everywhere (for a forgotten admin password).", usersReset},
}

func usersList(ctx context.Context, rt *Runtime, env Env, a *args) error {
	c, _, err := rt.client(ctx, asUser(a), true)
	if err != nil {
		return err
	}
	rows, err := fetchAll[userRow](ctx, c, "/api/users", strings.Join(a.pos, " "))
	if err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, rows)
	}
	out := make([][]string, len(rows))
	for i, u := range rows {
		out[i] = []string{u.Username, u.DisplayName, dash(u.Email), u.Role, u.CreatedAt[:10]}
	}
	table(env.Stdout, []string{"USERNAME", "NAME", "EMAIL", "ROLE", "CREATED"}, out)
	return nil
}

// secret reads a password from stdin (--password-stdin), or asks twice without echo.
func secret(env Env, a *args, what string) (string, error) {
	if a.bools["password-stdin"] {
		line, err := bufio.NewReader(env.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("no %s on stdin", what)
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	if env.Password == nil {
		return "", usage("there is no terminal: pass --password-stdin")
	}
	first, err := env.Password(what + ": ")
	if err != nil {
		return "", err
	}
	again, err := env.Password("repeat: ")
	if err != nil {
		return "", err
	}
	if first != again {
		return "", fmt.Errorf("the two entries differ")
	}
	return first, nil
}

func usersCreate(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a username")
	if err != nil {
		return err
	}
	role := a.flag("role")
	if role == "" {
		role = "user"
	}
	pw, err := secret(env, a, "password")
	if err != nil {
		return err
	}
	c, _, err := rt.client(ctx, "", true)
	if err != nil {
		return err
	}
	var u userRow
	if err := c.Do(ctx, "POST", "/api/users", map[string]string{
		"username": pos[0], "displayName": a.flag("name"), "email": a.flag("email"), "password": pw, "role": role,
	}, &u); err != nil {
		return err
	}
	if a.json() {
		return printJSON(env.Stdout, u)
	}
	fmt.Fprintf(env.Stdout, "created %s (%s)\n", u.Username, u.Role)
	return nil
}

func usersRole(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(2, "a username and a role (admin or user)")
	if err != nil {
		return err
	}
	target, err := rt.user(ctx, pos[0])
	if err != nil {
		return err
	}
	// The API will not let an account change itself, so act as another administrator.
	as, err := rt.admins(ctx)
	if err != nil {
		return err
	}
	for _, adm := range as {
		if adm.ID == target.ID {
			continue
		}
		c := server.NewLocalClient(rt.Deps, adm)
		if err := c.Do(ctx, "PATCH", "/api/users/"+strconv.FormatInt(target.ID, 10), map[string]string{"role": pos[1]}, nil); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "%s is now %s\n", target.Username, pos[1])
		return nil
	}
	return fmt.Errorf("%s is the only administrator; create another one first", target.Username)
}

func usersDelete(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a username")
	if err != nil {
		return err
	}
	if err := confirm(env, a, "delete "+pos[0]+" and everything they own?"); err != nil {
		return err
	}
	target, err := rt.user(ctx, pos[0])
	if err != nil {
		return err
	}
	as, _ := rt.admins(ctx)
	for _, adm := range as {
		if adm.ID == target.ID {
			continue
		}
		c := server.NewLocalClient(rt.Deps, adm)
		if err := c.Do(ctx, "DELETE", "/api/users/"+strconv.FormatInt(target.ID, 10), nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "deleted %s\n", target.Username)
		return nil
	}
	return fmt.Errorf("%s is the only administrator and cannot be deleted", target.Username)
}

func usersReset(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a username")
	if err != nil {
		return err
	}
	u, err := rt.user(ctx, pos[0])
	if err != nil {
		return err
	}
	pw, err := secret(env, a, "new password")
	if err != nil {
		return err
	}
	if err := server.CheckPassword(pw); err != nil {
		return err
	}
	hash, err := secrets.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := rt.Store.Q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{PasswordHash: hash, ID: u.ID}); err != nil {
		return err
	}
	if err := rt.Store.Q.DeleteAllSessions(ctx, u.ID); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "password of %s changed; every session was signed out\n", u.Username)
	return nil
}

func usersReset2FA(ctx context.Context, rt *Runtime, env Env, a *args) error {
	pos, err := a.need(1, "a username")
	if err != nil {
		return err
	}
	u, err := rt.user(ctx, pos[0])
	if err != nil {
		return err
	}
	if err := rt.Store.Q.DeleteRecoveryCodes(ctx, u.ID); err != nil {
		return err
	}
	if err := rt.Store.Q.DeleteTOTP(ctx, u.ID); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "two-factor sign-in is off for %s; the password alone signs in again\n", u.Username)
	return nil
}
