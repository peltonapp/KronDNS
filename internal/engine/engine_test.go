package engine

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store"
	"github.com/peltonapp/krondns/internal/store/db"
)

type fakeProvider struct {
	calls []string // "name=value"
	err   error
}

func (f *fakeProvider) Update(_ context.Context, r provider.Record, v string) error {
	f.calls = append(f.calls, r.Name+"="+v)
	return f.err
}
func (f *fakeProvider) Verify(context.Context) error { return nil }

type env struct {
	e      *Engine
	fake   *fakeProvider
	host   db.Host
	rec    db.Record
	userID int64
	clock  time.Time
}

func setup(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	k := make([]byte, 32)
	rand.Read(k)
	box, _ := secrets.NewBox(base64.StdEncoding.EncodeToString(k))
	ctx := context.Background()

	u, err := st.Q.CreateUser(ctx, db.CreateUserParams{Username: "a", DisplayName: "a", PasswordHash: "x", Role: "admin", AvatarSource: "initials"})
	if err != nil {
		t.Fatal(err)
	}
	creds, _ := box.Seal([]byte(`{"apiToken":"t"}`), "provider:cloudflare")
	p, err := st.Q.CreateProvider(ctx, db.CreateProviderParams{UserID: u.ID, Kind: "cloudflare", Name: "cf", CredentialsEnc: creds, KeyID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := st.Q.CreateHost(ctx, db.CreateHostParams{UserID: u.ID, Name: "home", Mode: "push"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := st.Q.CreateRecord(ctx, db.CreateRecordParams{HostID: h.ID, ProviderID: p.ID, Zone: "example.com", Name: "home.example.com", Type: "A", Ttl: 120})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeProvider{}
	e := New(st.DB, st.Q, box)
	ev := &env{e: e, fake: fake, host: h, rec: r, userID: u.ID, clock: time.Now()}
	e.now = func() time.Time { return ev.clock }
	e.newProvider = func(string, json.RawMessage) (provider.Updater, error) { return fake, nil }
	return ev
}

func (v *env) report(t *testing.T, ip string) bool {
	t.Helper()
	changed, err := v.e.ReportIP(context.Background(), v.host.ID, netip.MustParseAddr(ip), "test")
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

func (v *env) drain(t *testing.T) {
	t.Helper()
	for {
		did, err := v.e.processOne(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !did {
			return
		}
	}
}

func (v *env) record(t *testing.T) db.Record {
	r, err := v.e.Q.GetRecord(context.Background(), v.rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestChangeUpdatesRecordOnce(t *testing.T) {
	v := setup(t)
	if !v.report(t, "203.0.113.5") {
		t.Fatal("first report should be a change")
	}
	if v.report(t, "203.0.113.5") {
		t.Fatal("same address must not count as a change")
	}
	v.drain(t)
	if len(v.fake.calls) != 1 || v.fake.calls[0] != "home.example.com=203.0.113.5" {
		t.Fatalf("calls = %v", v.fake.calls)
	}
	if r := v.record(t); r.Status != "ok" || r.AppliedValue.String != "203.0.113.5" {
		t.Fatalf("record = %+v", r)
	}
	// Re-reporting the same address afterwards still does nothing.
	v.report(t, "203.0.113.5")
	v.drain(t)
	if len(v.fake.calls) != 1 {
		t.Fatalf("unchanged address caused work: %v", v.fake.calls)
	}
}

func TestFlappingCollapsesToLatestValue(t *testing.T) {
	v := setup(t)
	v.report(t, "203.0.113.1")
	v.report(t, "203.0.113.2")
	v.report(t, "203.0.113.3")
	v.drain(t)
	if len(v.fake.calls) != 1 || v.fake.calls[0] != "home.example.com=203.0.113.3" {
		t.Fatalf("expected a single update to the latest value, got %v", v.fake.calls)
	}
}

func TestIPv6OnlyTouchesAAAARecords(t *testing.T) {
	v := setup(t) // the only record is type A
	v.report(t, "2001:db8::1")
	v.drain(t)
	if len(v.fake.calls) != 0 {
		t.Fatalf("an IPv6 change updated an A record: %v", v.fake.calls)
	}
}

func TestRejectsUnpublishableAddresses(t *testing.T) {
	v := setup(t)
	for _, ip := range []string{"127.0.0.1", "0.0.0.0", "169.254.1.1", "224.0.0.1", "::1"} {
		if _, err := v.e.ReportIP(context.Background(), v.host.ID, netip.MustParseAddr(ip), "test"); !errors.Is(err, ErrBadIP) {
			t.Errorf("%s accepted: %v", ip, err)
		}
	}
}

func TestRetryableFailureBacksOffThenSucceeds(t *testing.T) {
	v := setup(t)
	v.fake.err = &provider.Error{Err: errors.New("boom"), Retryable: true}
	v.report(t, "203.0.113.5")
	v.drain(t)
	if len(v.fake.calls) != 1 {
		t.Fatalf("calls = %v", v.fake.calls)
	}
	if r := v.record(t); r.Status != "pending" || r.LastError.String == "" {
		t.Fatalf("record after retryable failure = %+v", r)
	}
	v.drain(t) // not due yet: backoff must hold the job back
	if len(v.fake.calls) != 1 {
		t.Fatalf("job ran before its backoff elapsed: %v", v.fake.calls)
	}
	v.fake.err = nil
	v.clock = v.clock.Add(time.Hour)
	v.drain(t)
	if len(v.fake.calls) != 2 || v.record(t).Status != "ok" {
		t.Fatalf("job did not recover: calls=%v record=%+v", v.fake.calls, v.record(t))
	}
}

func TestPermanentFailureStopsAndFlagsRecord(t *testing.T) {
	v := setup(t)
	v.fake.err = &provider.Error{Err: errors.New("invalid token")}
	v.report(t, "203.0.113.5")
	v.drain(t)
	v.clock = v.clock.Add(24 * time.Hour)
	v.drain(t)
	if len(v.fake.calls) != 1 {
		t.Fatalf("permanent failure was retried: %v", v.fake.calls)
	}
	if r := v.record(t); r.Status != "error" {
		t.Fatalf("status = %s", r.Status)
	}
	// A later address change starts a fresh job and clears the way.
	v.fake.err = nil
	v.report(t, "203.0.113.6")
	v.drain(t)
	if r := v.record(t); r.Status != "ok" || r.AppliedValue.String != "203.0.113.6" {
		t.Fatalf("record did not recover after a new change: %+v", r)
	}
}

func TestExpiredLeaseIsReclaimed(t *testing.T) {
	v := setup(t)
	v.report(t, "203.0.113.5")
	// Simulate a crashed worker: claim the job and never finish it.
	if _, err := v.e.Q.ClaimJob(context.Background(), db.ClaimJobParams{
		Worker:     sql.NullString{String: "dead", Valid: true},
		LeaseUntil: sql.NullString{String: v.e.stamp(v.clock.Add(lease)), Valid: true},
		Now:        v.e.stamp(v.clock),
	}); err != nil {
		t.Fatal(err)
	}
	v.drain(t)
	if len(v.fake.calls) != 0 {
		t.Fatal("job ran while another worker still held the lease")
	}
	v.clock = v.clock.Add(lease + time.Second)
	v.drain(t)
	if len(v.fake.calls) != 1 {
		t.Fatalf("expired lease was not reclaimed: %v", v.fake.calls)
	}
}

func TestSyncHostOnlyQueuesRecordsThatAreOutOfDate(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	sync := func(force bool) int {
		t.Helper()
		n, err := v.e.SyncHost(ctx, v.host.ID, force)
		if err != nil {
			t.Fatal(err)
		}
		v.drain(t)
		return n
	}
	if n := sync(false); n != 0 {
		t.Fatalf("a host with no address queued %d", n)
	}
	v.report(t, "203.0.113.5")
	v.drain(t)
	if len(v.fake.calls) != 1 {
		t.Fatalf("calls = %v", v.fake.calls)
	}
	if n := sync(false); n != 0 || len(v.fake.calls) != 1 {
		t.Fatalf("an up-to-date record was queued again: %d %v", n, v.fake.calls)
	}
	// A record whose last update failed is not current: it is retried.
	v.e.Q.SetRecordStatus(ctx, db.SetRecordStatusParams{Status: "error", ID: v.rec.ID})
	if n := sync(false); n != 1 || len(v.fake.calls) != 2 {
		t.Fatalf("a failed record was not retried: %d %v", n, v.fake.calls)
	}
	// So is one that holds another value, e.g. a record added after the address was known.
	v.e.Q.SetRecordApplied(ctx, db.SetRecordAppliedParams{AppliedValue: sql.NullString{String: "198.51.100.1", Valid: true}, ID: v.rec.ID})
	if n := sync(false); n != 1 || len(v.fake.calls) != 3 {
		t.Fatalf("a stale record was not updated: %d %v", n, v.fake.calls)
	}
	// Forcing sends everything, current or not.
	if n := sync(true); n != 1 || len(v.fake.calls) != 4 {
		t.Fatalf("force did not re-send: %d %v", n, v.fake.calls)
	}
}
