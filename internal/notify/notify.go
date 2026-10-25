// Package notify turns engine events into alerts for the people they concern. Each user
// chooses what they want to hear about; delivery goes through channels, of which email
// is the first. Nothing here blocks the engine: events are queued and handled by one
// goroutine, and several alerts for one user are grouped into a single message.
package notify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/TRC-Loop/krondns/internal/store/db"
)

// ErrNotConfigured means a channel cannot deliver because the instance has not set it up.
var ErrNotConfigured = errors.New("email is not set up on this instance")

// Message is one alert, ready to deliver.
type Message struct {
	Subject string
	Body    string
}

// Recipient is who an alert is for.
type Recipient struct {
	UserID int64
	Name   string
	Email  string
}

// Channel delivers a message. Pushover, ntfy and similar services would be more
// implementations of this.
type Channel interface {
	ID() string
	Deliver(ctx context.Context, to Recipient, m Message) error
}

// Mailer sends one plain-text email; it returns ErrNotConfigured when SMTP is not set up.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Prefs are one user's choices.
type Prefs struct {
	OnFailed   bool `json:"onFailed"`
	OnIPChange bool `json:"onIpChange"`
	OnFlap     bool `json:"onFlap"`
	FlapCount  int  `json:"flapCount"`
	FlapHours  int  `json:"flapHours"`
	Email      bool `json:"email"`
}

// Defaults apply to a user who never opened the settings. A failed update is the one thing
// worth hearing about by default; the rest is opt-in.
var Defaults = Prefs{OnFailed: true, FlapCount: 3, FlapHours: 24, Email: true}

// Valid reports whether the numbers are within what the database accepts.
func (p Prefs) Valid() error {
	if p.FlapCount < 2 || p.FlapCount > 100 {
		return errors.New("choose between 2 and 100 changes")
	}
	if p.FlapHours < 1 || p.FlapHours > 720 {
		return errors.New("choose a period between 1 and 720 hours")
	}
	return nil
}

func prefsFromRow(r db.NotificationPref) Prefs {
	return Prefs{r.OnFailed == 1, r.OnIpChange == 1, r.OnFlap == 1, int(r.FlapCount), int(r.FlapHours), r.Email == 1}
}

// Load returns a user's preferences, or the defaults.
func Load(ctx context.Context, q *db.Queries, userID int64) (Prefs, error) {
	row, err := q.GetNotificationPrefs(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Defaults, nil
	}
	if err != nil {
		return Prefs{}, err
	}
	return prefsFromRow(row), nil
}

// Save stores a user's preferences.
func Save(ctx context.Context, q *db.Queries, userID int64, p Prefs) error {
	b := func(v bool) int64 {
		if v {
			return 1
		}
		return 0
	}
	return q.UpsertNotificationPrefs(ctx, db.UpsertNotificationPrefsParams{
		UserID: userID, OnFailed: b(p.OnFailed), OnIpChange: b(p.OnIPChange), OnFlap: b(p.OnFlap),
		FlapCount: int64(p.FlapCount), FlapHours: int64(p.FlapHours), Email: b(p.Email),
	})
}

// EmailChannel delivers by email to the user's own address.
type EmailChannel struct{ Mail Mailer }

func (EmailChannel) ID() string { return "email" }
func (c EmailChannel) Deliver(ctx context.Context, to Recipient, m Message) error {
	if to.Email == "" {
		return errors.New("this account has no email address")
	}
	return c.Mail.Send(ctx, to.Email, m.Subject, m.Body)
}

// Event is what the engine reports.
type Event struct {
	UserID  int64
	Kind    string
	Payload map[string]any
}

type pending struct {
	failed  []string
	changes []string
	flaps   map[string]bool // hosts to check against the flap threshold
	first   time.Time
}

// Notifier collects events and sends alerts. Create it with New, feed it with Publish
// and run it with Run.
type Notifier struct {
	Q        *db.Queries
	Channels []Channel
	// Name is the instance name, used in subjects.
	Name func(ctx context.Context) string

	// Batch is how long alerts for one user are collected before they are sent.
	Batch time.Duration
	// MaxPerHour caps messages per user, so a flapping line cannot flood an inbox.
	MaxPerHour int

	in  chan Event
	now func() time.Time

	mu         sync.Mutex
	pend       map[int64]*pending
	failedSeen map[string]time.Time // record -> last failure alert, until it works again
	flapSeen   map[string]time.Time // user+host -> last flap alert
	sent       map[int64][]time.Time
}

func New(q *db.Queries, name func(context.Context) string, channels ...Channel) *Notifier {
	return &Notifier{
		Q: q, Channels: channels, Name: name, Batch: 20 * time.Second, MaxPerHour: 10,
		in: make(chan Event, 256), now: time.Now,
		pend: map[int64]*pending{}, failedSeen: map[string]time.Time{}, flapSeen: map[string]time.Time{}, sent: map[int64][]time.Time{},
	}
}

// Publish queues an event. It never blocks; if the queue is full the event is dropped
// (an alert is lost, the update itself is not affected).
func (n *Notifier) Publish(userID int64, kind string, payload map[string]any) {
	switch kind {
	case "ip.changed", "job.failed", "record.updated":
	default:
		return
	}
	select {
	case n.in <- Event{userID, kind, payload}:
	default:
		slog.Warn("alert queue full, event dropped", "kind", kind)
	}
}

const failureQuiet = 6 * time.Hour // one failure alert per record until it recovers or this passes

// Run handles events until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-n.in:
			n.handle(ctx, ev)
		case <-tick.C:
			n.flushDue(ctx)
		}
	}
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func (n *Notifier) handle(ctx context.Context, ev Event) {
	prefs, err := Load(ctx, n.Q, ev.UserID)
	if err != nil {
		slog.Error("alerts: load preferences", "err", err)
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	key := fmt.Sprintf("%d|%s|%s", ev.UserID, str(ev.Payload, "name"), str(ev.Payload, "type"))
	switch ev.Kind {
	case "record.updated":
		delete(n.failedSeen, key) // it works again; the next failure is news
	case "job.failed":
		if !prefs.OnFailed {
			return
		}
		if t, ok := n.failedSeen[key]; ok && n.now().Sub(t) < failureQuiet {
			return
		}
		n.failedSeen[key] = n.now()
		p := n.get(ev.UserID)
		p.failed = append(p.failed, fmt.Sprintf("%s (%s): %s", str(ev.Payload, "name"), str(ev.Payload, "type"), str(ev.Payload, "error")))
	case "ip.changed":
		old := str(ev.Payload, "old")
		if old == "" {
			return // the first address a host ever gets is not a change
		}
		host := str(ev.Payload, "host")
		p := n.get(ev.UserID)
		if prefs.OnIPChange {
			p.changes = append(p.changes, fmt.Sprintf("%s: %s -> %s", host, old, str(ev.Payload, "ip")))
		}
		if prefs.OnFlap {
			p.flaps[host] = true
		}
	}
}

func (n *Notifier) get(userID int64) *pending {
	p := n.pend[userID]
	if p == nil {
		p = &pending{flaps: map[string]bool{}, first: n.now()}
		n.pend[userID] = p
	}
	return p
}

func (n *Notifier) flushDue(ctx context.Context) {
	n.mu.Lock()
	var due []int64
	for id, p := range n.pend {
		if n.now().Sub(p.first) >= n.Batch {
			due = append(due, id)
		}
	}
	taken := map[int64]*pending{}
	for _, id := range due {
		taken[id] = n.pend[id]
		delete(n.pend, id)
	}
	n.mu.Unlock()
	for id, p := range taken {
		n.send(ctx, id, p)
	}
}

// FlushNow sends everything collected so far (used by tests and at shutdown).
func (n *Notifier) FlushNow(ctx context.Context) {
	n.mu.Lock()
	taken := n.pend
	n.pend = map[int64]*pending{}
	n.mu.Unlock()
	for id, p := range taken {
		n.send(ctx, id, p)
	}
}

func (n *Notifier) send(ctx context.Context, userID int64, p *pending) {
	prefs, err := Load(ctx, n.Q, userID)
	if err != nil {
		return
	}
	// Flapping is judged now, when the changes are committed and countable.
	var flaps []string
	hosts := make([]string, 0, len(p.flaps))
	for h := range p.flaps {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	since := n.now().Add(-time.Duration(prefs.FlapHours) * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	for _, h := range hosts {
		cnt, err := n.Q.CountIPChanges(ctx, db.CountIPChangesParams{UserID: sql.NullInt64{Int64: userID, Valid: true}, CreatedAt: since, Payload: h})
		if err != nil || int(cnt) < prefs.FlapCount {
			continue
		}
		k := fmt.Sprintf("%d|%s", userID, h)
		n.mu.Lock()
		last, seen := n.flapSeen[k]
		quiet := seen && n.now().Sub(last) < time.Duration(prefs.FlapHours)*time.Hour
		if !quiet {
			n.flapSeen[k] = n.now()
		}
		n.mu.Unlock()
		if !quiet {
			flaps = append(flaps, fmt.Sprintf("%s: the address changed %d times in the last %d hours", h, cnt, prefs.FlapHours))
		}
	}
	if len(p.failed) == 0 && len(p.changes) == 0 && len(flaps) == 0 {
		return
	}
	if !prefs.Email {
		return
	}
	if n.limited(userID) {
		slog.Warn("alerts: too many messages for this user, skipped", "user", userID)
		return
	}
	u, err := n.Q.GetUser(ctx, userID)
	if err != nil {
		return
	}
	msg := n.compose(ctx, p.failed, p.changes, flaps)
	to := Recipient{UserID: u.ID, Name: u.DisplayName, Email: u.Email.String}
	for _, ch := range n.Channels {
		if ch.ID() == "email" && !prefs.Email {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := ch.Deliver(cctx, to, msg)
		cancel()
		if err != nil {
			slog.Warn("alerts: delivery failed", "channel", ch.ID(), "user", userID, "err", err)
		}
	}
}

func (n *Notifier) limited(userID int64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	cut := n.now().Add(-time.Hour)
	kept := n.sent[userID][:0]
	for _, t := range n.sent[userID] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= n.MaxPerHour {
		n.sent[userID] = kept
		return true
	}
	n.sent[userID] = append(kept, n.now())
	return false
}

func (n *Notifier) compose(ctx context.Context, failed, changes, flaps []string) Message {
	name := "KronDNS"
	if n.Name != nil {
		name = n.Name(ctx)
	}
	name = strings.NewReplacer("\r", " ", "\n", " ").Replace(name)
	var b strings.Builder
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		b.WriteString(title + "\n")
		for _, l := range lines {
			b.WriteString("  " + strings.NewReplacer("\r", " ", "\n", " ").Replace(l) + "\n")
		}
		b.WriteString("\n")
	}
	section("Updates that failed (KronDNS stopped retrying):", failed)
	section("Your IP address changed:", changes)
	section("Your IP address keeps changing:", flaps)
	b.WriteString("You get this because of your notification settings in " + name + " (Settings, Notifications).\n")
	subject := fmt.Sprintf("[%s] ", name)
	switch {
	case len(failed)+len(changes)+len(flaps) == 1 && len(failed) == 1:
		subject += "A domain update failed"
	case len(failed)+len(changes)+len(flaps) == 1 && len(changes) == 1:
		subject += "Your IP address changed"
	case len(failed)+len(changes)+len(flaps) == 1:
		subject += "Your IP address keeps changing"
	default:
		subject += fmt.Sprintf("%d alerts", len(failed)+len(changes)+len(flaps))
	}
	return Message{Subject: subject, Body: b.String()}
}

// Test sends a sample message to one user over the given channel, so they can see that
// delivery works before relying on it.
func Test(ctx context.Context, ch Channel, to Recipient, instance string) error {
	return ch.Deliver(ctx, to, Message{
		Subject: "[" + instance + "] Test alert",
		Body:    "This is a test alert from " + instance + ".\n\nIf you can read this, alerts reach you.\n",
	})
}
