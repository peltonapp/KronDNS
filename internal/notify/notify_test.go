package notify

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/peltonapp/krondns/internal/store"
	"github.com/peltonapp/krondns/internal/store/db"
)

type fakeMail struct {
	mu   sync.Mutex
	sent []struct{ To, Subject, Body string }
	err  error
}

func (f *fakeMail) Send(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, struct{ To, Subject, Body string }{to, subject, body})
	return nil
}
func (f *fakeMail) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

type env struct {
	st   *store.Store
	n    *Notifier
	mail *fakeMail
	uid  int64
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := st.Q.CreateUser(context.Background(), db.CreateUserParams{Username: "arne", Email: nullStr("arne@example.com"), DisplayName: "Arne", PasswordHash: "x", Role: "admin", AvatarSource: "initials"})
	if err != nil {
		t.Fatal(err)
	}
	m := &fakeMail{}
	e := &env{st: st, mail: m, uid: u.ID, now: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)}
	e.n = New(st.Q, func(context.Context) string { return "Home" }, EmailChannel{Mail: m})
	e.n.now = func() time.Time { return e.now }
	return e
}

func (e *env) prefs(t *testing.T, p Prefs) {
	t.Helper()
	if err := Save(context.Background(), e.st.Q, e.uid, p); err != nil {
		t.Fatal(err)
	}
}

// feed handles an event synchronously, as Run would, then sends what is pending.
func (e *env) feed(kind string, payload map[string]any) {
	e.n.handle(context.Background(), Event{UserID: e.uid, Kind: kind, Payload: payload})
}

func (e *env) recordChange(t *testing.T, host, old, ip string, at time.Time) {
	t.Helper()
	// What the engine writes, so that counting changes has something to count.
	_, err := e.st.DB.Exec(`INSERT INTO events (user_id, kind, payload, created_at) VALUES (?, 'ip.changed', json_object('host', ?, 'old', ?, 'ip', ?), ?)`,
		e.uid, host, old, ip, at.UTC().Format("2006-01-02T15:04:05.000Z"))
	if err != nil {
		t.Fatal(err)
	}
}

func TestDefaultsAndValidation(t *testing.T) {
	e := newEnv(t)
	p, err := Load(context.Background(), e.st.Q, e.uid)
	if err != nil || p != Defaults || !p.OnFailed || p.OnIPChange || p.OnFlap {
		t.Fatalf("defaults = %+v, %v", p, err)
	}
	for _, bad := range []Prefs{{FlapCount: 1, FlapHours: 24}, {FlapCount: 101, FlapHours: 24}, {FlapCount: 3, FlapHours: 0}, {FlapCount: 3, FlapHours: 721}} {
		if bad.Valid() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	want := Prefs{OnFailed: false, OnIPChange: true, OnFlap: true, FlapCount: 5, FlapHours: 6, Email: false}
	e.prefs(t, want)
	if got, _ := Load(context.Background(), e.st.Q, e.uid); got != want {
		t.Errorf("round trip = %+v", got)
	}
}

func TestFailureAlertOncePerEpisode(t *testing.T) {
	e := newEnv(t)
	fail := map[string]any{"name": "home.example.com", "type": "A", "error": "token rejected"}
	e.feed("job.failed", fail)
	e.feed("job.failed", fail) // same record again: still the same problem
	e.n.FlushNow(context.Background())
	if e.mail.count() != 1 {
		t.Fatalf("sent %d, want 1", e.mail.count())
	}
	m := e.mail.sent[0]
	if m.To != "arne@example.com" || !strings.Contains(m.Subject, "[Home]") || !strings.Contains(m.Body, "token rejected") || !strings.Contains(m.Body, "home.example.com (A)") {
		t.Errorf("message = %+v", m)
	}
	e.feed("job.failed", fail)
	e.n.FlushNow(context.Background())
	if e.mail.count() != 1 {
		t.Error("alerted again for a failure it already reported")
	}
	// It works again; the next failure is news.
	e.feed("record.updated", map[string]any{"name": "home.example.com", "type": "A"})
	e.feed("job.failed", fail)
	e.n.FlushNow(context.Background())
	if e.mail.count() != 2 {
		t.Errorf("after recovery sent %d, want 2", e.mail.count())
	}
	// A different record is its own problem.
	e.feed("job.failed", map[string]any{"name": "nas.example.com", "type": "A", "error": "x"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 3 {
		t.Errorf("other record sent %d, want 3", e.mail.count())
	}
}

func TestPreferencesDecideWhatIsSent(t *testing.T) {
	e := newEnv(t)
	e.prefs(t, Prefs{OnFailed: false, FlapCount: 3, FlapHours: 24, Email: true})
	e.feed("job.failed", map[string]any{"name": "a", "type": "A", "error": "x"})
	e.feed("ip.changed", map[string]any{"host": "a", "old": "1.1.1.1", "ip": "2.2.2.2"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 0 {
		t.Errorf("sent %d with everything off", e.mail.count())
	}

	e.prefs(t, Prefs{OnIPChange: true, FlapCount: 3, FlapHours: 24, Email: true})
	e.feed("ip.changed", map[string]any{"host": "a", "old": "", "ip": "2.2.2.2"}) // the first address is not a change
	e.n.FlushNow(context.Background())
	if e.mail.count() != 0 {
		t.Error("the first address counted as a change")
	}
	e.feed("ip.changed", map[string]any{"host": "a", "old": "2.2.2.2", "ip": "3.3.3.3"})
	e.feed("ip.changed", map[string]any{"host": "b", "old": "2.2.2.2", "ip": "3.3.3.3"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 1 || !strings.Contains(e.mail.sent[0].Body, "a: 2.2.2.2 -> 3.3.3.3") || !strings.Contains(e.mail.sent[0].Body, "b: 2.2.2.2 -> 3.3.3.3") {
		t.Fatalf("two hosts changing together must be one message: %+v", e.mail.sent)
	}

	e.prefs(t, Prefs{OnIPChange: true, FlapCount: 3, FlapHours: 24, Email: false})
	e.feed("ip.changed", map[string]any{"host": "a", "old": "3.3.3.3", "ip": "4.4.4.4"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 1 {
		t.Error("sent by email although email is off for this user")
	}
}

func TestFlapAlertCountsChangesInTheWindow(t *testing.T) {
	e := newEnv(t)
	e.prefs(t, Prefs{OnFlap: true, FlapCount: 3, FlapHours: 24, Email: true})
	// Two changes within a day: below the limit.
	e.recordChange(t, "home", "1.1.1.1", "2.2.2.2", e.now.Add(-3*time.Hour))
	e.recordChange(t, "home", "2.2.2.2", "3.3.3.3", e.now.Add(-2*time.Hour))
	e.feed("ip.changed", map[string]any{"host": "home", "old": "2.2.2.2", "ip": "3.3.3.3"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 0 {
		t.Fatalf("alerted at 2 changes (limit 3): %+v", e.mail.sent)
	}
	// An old change outside the window does not count; a new one makes three inside it.
	e.recordChange(t, "home", "0.0.0.1", "1.1.1.1", e.now.Add(-30*time.Hour))
	e.recordChange(t, "home", "3.3.3.3", "4.4.4.4", e.now.Add(-time.Minute))
	e.feed("ip.changed", map[string]any{"host": "home", "old": "3.3.3.3", "ip": "4.4.4.4"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 1 || !strings.Contains(e.mail.sent[0].Body, "home: the address changed 3 times in the last 24 hours") {
		t.Fatalf("flap alert = %+v", e.mail.sent)
	}
	// Once per window per host.
	e.recordChange(t, "home", "4.4.4.4", "5.5.5.5", e.now)
	e.feed("ip.changed", map[string]any{"host": "home", "old": "4.4.4.4", "ip": "5.5.5.5"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 1 {
		t.Errorf("flap alert repeated: %d", e.mail.count())
	}
	e.now = e.now.Add(25 * time.Hour)
	e.recordChange(t, "home", "5.5.5.5", "6.6.6.6", e.now.Add(-2*time.Hour))
	e.recordChange(t, "home", "6.6.6.6", "7.7.7.7", e.now.Add(-time.Hour))
	e.recordChange(t, "home", "7.7.7.7", "8.8.8.8", e.now)
	e.feed("ip.changed", map[string]any{"host": "home", "old": "7.7.7.7", "ip": "8.8.8.8"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 2 {
		t.Errorf("a new window should alert again: %d", e.mail.count())
	}
}

func TestMessagesAreCappedPerHour(t *testing.T) {
	e := newEnv(t)
	e.n.MaxPerHour = 2
	for i := 0; i < 5; i++ {
		e.feed("job.failed", map[string]any{"name": string(rune('a' + i)), "type": "A", "error": "x"})
		e.n.FlushNow(context.Background())
	}
	if e.mail.count() != 2 {
		t.Errorf("sent %d, want the cap of 2", e.mail.count())
	}
	e.now = e.now.Add(61 * time.Minute)
	e.feed("job.failed", map[string]any{"name": "z", "type": "A", "error": "x"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 3 {
		t.Errorf("after an hour sent %d, want 3", e.mail.count())
	}
}

func TestDeliveryFailureDoesNotBreakTheLoop(t *testing.T) {
	e := newEnv(t)
	e.mail.err = ErrNotConfigured
	e.feed("job.failed", map[string]any{"name": "a", "type": "A", "error": "x"})
	e.n.FlushNow(context.Background()) // must not panic or block
	e.mail.err = nil
	if err := Test(context.Background(), EmailChannel{Mail: e.mail}, Recipient{Email: ""}, "Home"); err == nil {
		t.Error("a user without an email address got a test message")
	}
	if err := Test(context.Background(), EmailChannel{Mail: e.mail}, Recipient{Email: "a@b.co"}, "Home"); err != nil || e.mail.count() != 1 {
		t.Errorf("test message: %v (%d sent)", err, e.mail.count())
	}
}

func TestSubjectsAndHeaderInjection(t *testing.T) {
	e := newEnv(t)
	e.n.Name = func(context.Context) string { return "Evil\r\nBcc: x@y.z" }
	e.feed("job.failed", map[string]any{"name": "a\r\nBcc: q@q.q", "type": "A", "error": "bad\r\nthing"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 1 {
		t.Fatal("not sent")
	}
	m := e.mail.sent[0]
	if strings.ContainsAny(m.Subject, "\r\n") || strings.Contains(m.Body, "\r") {
		t.Errorf("line breaks survived: %q / %q", m.Subject, m.Body)
	}
}

func TestPublishNeverBlocks(t *testing.T) {
	e := newEnv(t)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ { // far more than the queue holds, and nothing is reading
			e.n.Publish(e.uid, "job.failed", map[string]any{"name": "a"})
		}
		e.n.Publish(e.uid, "something.else", nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Publish blocked on a full queue")
	}
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

func TestFirstAddressIsNotCountedAsAChange(t *testing.T) {
	e := newEnv(t)
	e.prefs(t, Prefs{OnFlap: true, FlapCount: 2, FlapHours: 24, Email: true})
	e.recordChange(t, "home", "", "1.1.1.1", e.now.Add(-2*time.Hour)) // first address
	e.recordChange(t, "home", "1.1.1.1", "2.2.2.2", e.now.Add(-time.Hour))
	e.feed("ip.changed", map[string]any{"host": "home", "old": "1.1.1.1", "ip": "2.2.2.2"})
	e.n.FlushNow(context.Background())
	if e.mail.count() != 0 {
		t.Errorf("one real change counted as two: %+v", e.mail.sent)
	}
}
