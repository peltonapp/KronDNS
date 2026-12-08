package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/engine"
	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/server"
	"github.com/peltonapp/krondns/internal/store"
	"github.com/peltonapp/krondns/internal/store/db"
)

type fakeProvider struct{ bad bool }

func (fakeProvider) Update(context.Context, provider.Record, string) error { return nil }
func (f fakeProvider) Verify(context.Context) error {
	if f.bad {
		return errors.New("the provider refused that token")
	}
	return nil
}
func (fakeProvider) ResolveZone(_ context.Context, fqdn string) (string, error) {
	return "example.com", nil
}

type testCLI struct {
	t  *testing.T
	rt *Runtime
}

func newTestCLI(t *testing.T) *testCLI {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secrets.NewBox("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatal(err)
	}
	bk, err := backup.New(st, filepath.Join(t.TempDir(), "backups"), "1.0.0", box.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	gate := auth.NewSetupGate()
	gate.Close()
	factory := func(kind string, creds json.RawMessage) (provider.Updater, error) {
		return fakeProvider{bad: strings.Contains(string(creds), "bad")}, nil
	}
	eng := engine.New(st.DB, st.Q, box)
	eng.UseProviderFactory(factory)
	hash, _ := secrets.HashPassword("a long passphrase 1")
	if _, err := st.Q.CreateUser(context.Background(), db.CreateUserParams{Username: "arne", DisplayName: "Arne", PasswordHash: hash, Role: "admin", AvatarSource: "initials"}); err != nil {
		t.Fatal(err)
	}
	return &testCLI{t: t, rt: &Runtime{Store: st, Backups: bk, Deps: server.Deps{
		DB: st.DB, Q: st.Q, Box: box, Gate: gate, Engine: eng, Version: "1.0.0", Backups: bk, NewProvider: factory,
	}}}
}

// run executes a command line and returns the exit code, stdout and stderr.
func (c *testCLI) run(stdin string, argv ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Run(context.Background(), argv, Env{
		Stdout: &out, Stderr: &errb, Stdin: strings.NewReader(stdin),
		Open: func() (*Runtime, func(), error) { return c.rt, func() {}, nil },
	})
	return code, out.String(), errb.String()
}

func (c *testCLI) ok(stdin string, argv ...string) string {
	c.t.Helper()
	code, out, errs := c.run(stdin, argv...)
	if code != 0 {
		c.t.Fatalf("%v = %d\nstdout: %s\nstderr: %s", argv, code, out, errs)
	}
	return out
}

func (c *testCLI) fails(stdin, want string, argv ...string) {
	c.t.Helper()
	code, out, errs := c.run(stdin, argv...)
	if code == 0 || !strings.Contains(errs, want) {
		c.t.Fatalf("%v = %d, want failure containing %q\nstdout: %s\nstderr: %s", argv, code, want, out, errs)
	}
}

func TestHelpAndUnknownCommands(t *testing.T) {
	c := newTestCLI(t)
	if out := c.ok("", "help"); !strings.Contains(out, "credentials") || !strings.Contains(out, "backup") {
		t.Fatalf("help = %q", out)
	}
	if out := c.ok("", "hosts"); !strings.Contains(out, "krondns hosts add") {
		t.Fatalf("group help = %q", out)
	}
	c.fails("", "unknown command", "frobnicate")
	c.fails("", "unknown command", "hosts", "frobnicate")
	c.fails("", "usage: krondns hosts add", "hosts", "add") // missing domain
}

func TestUsersLifecycle(t *testing.T) {
	c := newTestCLI(t)
	c.ok("a long passphrase 2\n", "users", "create", "bob", "--password-stdin", "--email", "bob@example.com")
	if out := c.ok("", "users", "list"); !strings.Contains(out, "bob") || !strings.Contains(out, "arne") {
		t.Fatalf("list = %q", out)
	}
	var rows []userRow
	if err := json.Unmarshal([]byte(c.ok("", "users", "list", "role:user", "--json")), &rows); err != nil || len(rows) != 1 || rows[0].Username != "bob" {
		t.Fatalf("filtered json = %v %v", rows, err)
	}
	c.fails("short\n", "at least", "users", "create", "carol", "--password-stdin")
	c.fails("a long passphrase 3\n", "already taken", "users", "create", "bob", "--password-stdin")

	c.ok("", "users", "role", "bob", "admin")
	c.ok("", "users", "role", "bob", "user")
	c.fails("", "only administrator", "users", "delete", "arne", "--yes")
	c.fails("", "--yes", "users", "delete", "bob")
	c.ok("", "users", "delete", "bob", "--yes")
	c.fails("", "no user", "users", "delete", "bob", "--yes")
}

func TestResetPasswordSignsEveryoneOut(t *testing.T) {
	c := newTestCLI(t)
	ctx := context.Background()
	u, _ := c.rt.Store.Q.GetUserByLogin(ctx, "arne")
	if err := c.rt.Store.Q.CreateSession(ctx, db.CreateSessionParams{IDHash: []byte("x"), UserID: u.ID, LastSeenAt: "2026-01-01T00:00:00.000Z", ExpiresAt: "2099-01-01T00:00:00.000Z"}); err != nil {
		t.Fatal(err)
	}
	c.fails("short\n", "at least", "users", "reset-password", "arne", "--password-stdin")
	c.ok("a brand new passphrase\n", "users", "reset-password", "arne", "--password-stdin")
	u, _ = c.rt.Store.Q.GetUserByLogin(ctx, "arne")
	if ok, _ := secrets.VerifyPassword("a brand new passphrase", u.PasswordHash); !ok {
		t.Fatal("the new password does not work")
	}
	if rows, _ := c.rt.Store.Q.ListSessions(ctx, db.ListSessionsParams{UserID: u.ID, ExpiresAt: "2000-01-01T00:00:00.000Z"}); len(rows) != 0 {
		t.Fatalf("%d sessions survived the reset", len(rows))
	}
	c.fails("", "no user", "users", "reset-password", "nobody", "--password-stdin")
}

func TestCredentialsAndHosts(t *testing.T) {
	c := newTestCLI(t)
	if out := c.ok("", "credentials", "kinds"); !strings.Contains(out, "cloudflare") {
		t.Fatalf("kinds = %q", out)
	}
	c.fails("bad-token\n", "refused", "credentials", "add", "--kind", "cloudflare", "--name", "main", "--field", "apiToken=-")
	c.ok("good-token\n", "credentials", "add", "--kind", "cloudflare", "--name", "main", "--field", "apiToken=-")
	if out := c.ok("", "credentials", "list"); !strings.Contains(out, "main") || strings.Contains(out, "good-token") {
		t.Fatalf("credentials list = %q", out)
	}
	c.fails("", "no credential", "hosts", "add", "home.example.com", "--credential", "nope")

	out := c.ok("", "hosts", "add", "home.example.com", "--credential", "main", "--mode", "push", "--type", "a,aaaa", "--ttl", "300")
	if !strings.Contains(out, "added home.example.com") || !strings.Contains(out, "token (shown once)") {
		t.Fatalf("add = %q", out)
	}
	c.ok("", "hosts", "add", "nas.example.com", "--credential", "main")
	c.fails("", "already added", "hosts", "add", "nas.example.com", "--credential", "main")

	var hosts []hostRow
	if err := json.Unmarshal([]byte(c.ok("", "hosts", "list", "--json")), &hosts); err != nil || len(hosts) != 2 {
		t.Fatalf("hosts = %v %v", hosts, err)
	}
	if hosts[0].Name != "home.example.com" || len(hosts[0].Records) != 2 {
		t.Fatalf("records of the first host: %+v", hosts[0])
	}
	if out := c.ok("", "hosts", "list", "mode:detect"); !strings.Contains(out, "nas.example.com") || strings.Contains(out, "home.example.com") {
		t.Fatalf("filtered list = %q", out)
	}
	if out := c.ok("", "hosts", "token", "home.example.com", "--label", "router"); !strings.Contains(out, "shown once") {
		t.Fatalf("token = %q", out)
	}
	c.fails("", "no host", "hosts", "token", "ghost.example.com")

	c.fails("", "--yes", "credentials", "delete", "main")
	c.fails("", "still has records", "credentials", "delete", "main", "--yes")
	c.fails("", "--yes", "hosts", "delete", "nas.example.com")
	c.ok("", "hosts", "delete", "nas.example.com", "home.example.com", "--yes")
	c.ok("", "credentials", "delete", "main", "--yes")
}

func TestHostsBelongToTheNamedUser(t *testing.T) {
	c := newTestCLI(t)
	c.ok("a long passphrase 2\n", "users", "create", "sam", "--password-stdin")
	c.ok("tok\n", "credentials", "add", "--kind", "cloudflare", "--name", "sams", "--field", "apiToken=-", "--user", "sam")
	c.ok("", "hosts", "add", "sam.example.com", "--credential", "sams", "--user", "sam")
	if out := c.ok("", "hosts", "list"); strings.Contains(out, "sam.example.com") {
		t.Fatalf("the admin's own list shows sam's host: %q", out)
	}
	if out := c.ok("", "hosts", "list", "--user", "sam"); !strings.Contains(out, "sam.example.com") {
		t.Fatalf("sam's list: %q", out)
	}
	c.fails("", "no user", "hosts", "list", "--user", "ghost")
	c.fails("", "not an administrator", "users", "list", "--user", "sam")
}

func TestBackupCommands(t *testing.T) {
	c := newTestCLI(t)
	out := c.ok("", "backup", "create")
	if !strings.Contains(out, "created krondns-") {
		t.Fatalf("create = %q", out)
	}
	name := strings.Fields(out)[1]
	if out := c.ok("", "backup", "list"); !strings.Contains(out, name) {
		t.Fatalf("list = %q", out)
	}
	if p := strings.TrimSpace(c.ok("", "backup", "path", name)); !strings.HasSuffix(p, name) {
		t.Fatalf("path = %q", p)
	}
	c.ok("a long passphrase 2\n", "users", "create", "late", "--password-stdin")
	c.fails("", "--yes", "backup", "restore", name)
	c.ok("", "backup", "restore", name, "--yes")
	if out := c.ok("", "users", "list"); strings.Contains(out, "late") {
		t.Fatalf("the restore did not bring the old state back: %q", out)
	}
	c.fails("", "not found", "backup", "restore", "krondns-20200101-000000-manual.db.gz", "--yes")
	c.ok("", "backup", "delete", name, "--yes")
}

func TestArgsAcceptFlagsAnywhere(t *testing.T) {
	a := newArgs([]string{"home.example.com", "--credential", "main", "--json", "--ttl=60", "extra"})
	if len(a.pos) != 2 || a.flag("credential") != "main" || a.flag("ttl") != "60" || !a.json() {
		t.Fatalf("%+v", a)
	}
	b := newArgs([]string{"--field", "a=1", "--field", "b=2"})
	if got := b.all("field"); len(got) != 2 || got[1] != "b=2" {
		t.Fatalf("%v", got)
	}
}

func TestReset2FATurnsItOff(t *testing.T) {
	c := newTestCLI(t)
	ctx := context.Background()
	u, _ := c.rt.Store.Q.GetUserByLogin(ctx, "arne")
	c.rt.Store.Q.StartTOTP(ctx, db.StartTOTPParams{UserID: u.ID, SecretEnc: []byte("x")})
	c.rt.Store.Q.EnableTOTP(ctx, db.EnableTOTPParams{UserID: u.ID, LastStep: 1})
	c.rt.Store.Q.AddRecoveryCode(ctx, db.AddRecoveryCodeParams{UserID: u.ID, CodeHash: []byte("h")})
	c.ok("", "users", "reset-2fa", "arne")
	if _, err := c.rt.Store.Q.GetTOTP(ctx, u.ID); err == nil {
		t.Fatal("the secret is still there")
	}
	if n, _ := c.rt.Store.Q.CountRecoveryCodes(ctx, u.ID); n != 0 {
		t.Fatalf("%d recovery codes left", n)
	}
	c.fails("", "no user", "users", "reset-2fa", "ghost")
}

func TestSharingAndTheAuditLogFromTheCommandLine(t *testing.T) {
	c := newTestCLI(t)
	c.ok("a long passphrase 2\n", "users", "create", "bob", "--password-stdin")
	c.ok("tok\n", "credentials", "add", "--kind", "cloudflare", "--name", "main", "--field", "apiToken=-")
	c.ok("", "hosts", "add", "home.example.com", "--credential", "main")

	c.fails("", "viewer or editor", "hosts", "share", "home.example.com", "bob", "owner")
	c.fails("", "no account", "hosts", "share", "home.example.com", "ghost", "viewer")
	c.fails("", "usage: krondns hosts share", "hosts", "share", "home.example.com")
	if out := c.ok("", "hosts", "share", "home.example.com", "bob", "editor"); !strings.Contains(out, "shared home.example.com with bob as editor") {
		t.Fatalf("share = %q", out)
	}
	out := c.ok("", "hosts", "members", "home.example.com")
	if !strings.Contains(out, "arne") || !strings.Contains(out, "owner") || !strings.Contains(out, "bob") || !strings.Contains(out, "editor") {
		t.Fatalf("members = %q", out)
	}
	if out := c.ok("", "hosts", "list", "--user", "bob", "role:editor"); !strings.Contains(out, "home.example.com") {
		t.Fatalf("bob's list = %q", out)
	}
	c.ok("", "hosts", "unshare", "home.example.com", "bob")
	if out := c.ok("", "hosts", "list", "--user", "bob"); strings.Contains(out, "home.example.com") {
		t.Fatalf("bob still sees it: %q", out)
	}

	log := c.ok("", "audit", "list", "action:host")
	if !strings.Contains(log, "host.share") || !strings.Contains(log, "host.unshare") || !strings.Contains(log, "cli") {
		t.Fatalf("audit = %q", log)
	}
	var rows []auditRow
	if err := json.Unmarshal([]byte(c.ok("", "audit", "list", "action:host.share", "--json", "--limit", "5")), &rows); err != nil || len(rows) != 1 || rows[0].IP != "cli" || rows[0].Detail["with"] != "bob" {
		t.Fatalf("json = %+v %v", rows, err)
	}
	c.fails("", "--limit", "audit", "list", "--limit", "zero")
	c.fails("", "not an administrator", "audit", "list", "--user", "bob")
}
