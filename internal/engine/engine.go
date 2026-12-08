// Package engine turns address changes into DNS updates: the IP reporter fans a
// change out to deduplicated jobs, and the worker executes them against providers.
package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
)

const (
	TimeFmt     = "2006-01-02T15:04:05.000Z"
	maxAttempts = 8
	lease       = 2 * time.Minute
)

type Engine struct {
	DB  *sql.DB
	Q   *db.Queries
	Box *secrets.Box

	workerID    string
	wake        chan struct{}
	now         func() time.Time
	newProvider func(kind string, creds json.RawMessage) (provider.Updater, error)

	// OnEvent, when set, is told about every event as it is recorded (for alerts). It is
	// called while a database transaction may still be open, so it must not block or
	// touch the database; hand the event to another goroutine.
	OnEvent func(userID int64, kind string, payload map[string]any)

	mu       sync.Mutex
	limiters map[int64]*rate.Limiter
	cache    map[int64]cachedProvider
}

type cachedProvider struct {
	key string // sealed credentials the adapter was built from
	u   provider.Updater
}

func New(sqlDB *sql.DB, q *db.Queries, box *secrets.Box) *Engine {
	return &Engine{
		DB: sqlDB, Q: q, Box: box,
		workerID:    fmt.Sprintf("w-%d", rand.Int63()),
		wake:        make(chan struct{}, 1),
		now:         time.Now,
		newProvider: provider.New,
		limiters:    map[int64]*rate.Limiter{},
		cache:       map[int64]cachedProvider{},
	}
}

func (e *Engine) stamp(t time.Time) string { return t.UTC().Format(TimeFmt) }

func (e *Engine) poke() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// ErrBadIP is returned for addresses that must never be published.
var ErrBadIP = fmt.Errorf("address is not publishable")

func publishable(ip netip.Addr) bool {
	return ip.IsValid() && !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!ip.IsMulticast() && !ip.IsInterfaceLocalMulticast()
}

// event records something that happened to a host, for its owner and for everyone it is
// shared with (they find it through events.host_id), and tells the alert hook.
func (e *Engine) event(ctx context.Context, q *db.Queries, host db.Host, kind string, payload map[string]any) {
	payload["hostId"] = host.ID
	b, _ := json.Marshal(payload)
	if _, err := q.InsertEvent(ctx, db.InsertEventParams{
		UserID: sql.NullInt64{Int64: host.UserID, Valid: true}, HostID: sql.NullInt64{Int64: host.ID, Valid: true},
		Kind: kind, Payload: string(b),
	}); err != nil {
		slog.Error("insert event", "kind", kind, "err", err)
		return
	}
	if e.OnEvent != nil {
		e.OnEvent(host.UserID, kind, payload)
	}
}

// ReportIP records an address for a host. Only a real change fans out to jobs,
// so repeated reports of the same address are free. Rapid flapping collapses
// into one open job per record carrying the latest value.
func (e *Engine) ReportIP(ctx context.Context, hostID int64, ip netip.Addr, source string) (changed bool, err error) {
	ip = ip.Unmap()
	if !publishable(ip) {
		return false, ErrBadIP
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	q := e.Q.WithTx(tx)

	host, err := q.GetHost(ctx, hostID)
	if err != nil {
		return false, err
	}
	family, rtype, current := int64(4), "A", host.Ipv4.String
	if ip.Is6() {
		family, rtype, current = 6, "AAAA", host.Ipv6.String
	}
	if current == ip.String() {
		return false, nil
	}
	val := sql.NullString{String: ip.String(), Valid: true}
	if family == 4 {
		err = q.SetHostIPv4(ctx, db.SetHostIPv4Params{Ipv4: val, ID: hostID})
	} else {
		err = q.SetHostIPv6(ctx, db.SetHostIPv6Params{Ipv6: val, ID: hostID})
	}
	if err != nil {
		return false, err
	}
	if err := q.InsertIPHistory(ctx, db.InsertIPHistoryParams{HostID: hostID, Family: family, Ip: ip.String(), Source: source}); err != nil {
		return false, err
	}
	recs, err := q.ListEnabledRecordsForHost(ctx, db.ListEnabledRecordsForHostParams{HostID: hostID, Type: rtype})
	if err != nil {
		return false, err
	}
	for _, r := range recs {
		if err := q.UpsertJob(ctx, db.UpsertJobParams{RecordID: r.ID, Desired: ip.String(), RunAfter: e.stamp(e.now())}); err != nil {
			return false, err
		}
		if err := q.SetRecordStatus(ctx, db.SetRecordStatusParams{Status: "pending", ID: r.ID}); err != nil {
			return false, err
		}
	}
	e.event(ctx, q, host, "ip.changed", map[string]any{"host": host.Name, "ip": ip.String(), "old": current, "family": family, "source": source})
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if len(recs) > 0 {
		e.poke()
	}
	return true, nil
}

// SyncHost queues the enabled records of a host that do not show the host's current address.
// A record counts as current when its last applied value is that address and it is not in an
// error state, so a webhook that reports an unchanged address costs the provider nothing. With
// force every record is queued anyway (the "Update now" button); adapters are idempotent, so
// those already correct cost one read and no write. It returns how many were queued.
func (e *Engine) SyncHost(ctx context.Context, hostID int64, force bool) (int, error) {
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := e.Q.WithTx(tx)
	host, err := q.GetHost(ctx, hostID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range []struct{ rtype, ip string }{{"A", host.Ipv4.String}, {"AAAA", host.Ipv6.String}} {
		if t.ip == "" {
			continue
		}
		recs, err := q.ListEnabledRecordsForHost(ctx, db.ListEnabledRecordsForHostParams{HostID: hostID, Type: t.rtype})
		if err != nil {
			return 0, err
		}
		for _, r := range recs {
			if !force && r.Status == "ok" && r.AppliedValue.String == t.ip {
				continue
			}
			if err := q.UpsertJob(ctx, db.UpsertJobParams{RecordID: r.ID, Desired: t.ip, RunAfter: e.stamp(e.now())}); err != nil {
				return 0, err
			}
			if err := q.SetRecordStatus(ctx, db.SetRecordStatusParams{Status: "pending", ID: r.ID}); err != nil {
				return 0, err
			}
			n++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if n > 0 {
		e.poke()
	}
	return n, nil
}

// EnqueueRecord queues a one-off update, used when a record is first created
// for a host that already has an address.
func (e *Engine) EnqueueRecord(ctx context.Context, rec db.Record, ip string) error {
	if err := e.Q.UpsertJob(ctx, db.UpsertJobParams{RecordID: rec.ID, Desired: ip, RunAfter: e.stamp(e.now())}); err != nil {
		return err
	}
	e.poke()
	return nil
}

// UseProviderFactory replaces how adapters are built (tests inject fakes).
func (e *Engine) UseProviderFactory(f func(kind string, creds json.RawMessage) (provider.Updater, error)) {
	e.newProvider = f
}

// Drain runs every currently due job and returns.
func (e *Engine) Drain(ctx context.Context) error {
	for {
		did, err := e.processOne(ctx)
		if err != nil || !did {
			return err
		}
	}
}

// Run executes jobs until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		for {
			did, err := e.processOne(ctx)
			if err != nil {
				slog.Error("worker", "err", err)
			}
			if !did || ctx.Err() != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-e.wake:
		case <-t.C:
		}
	}
}

func (e *Engine) limiter(id int64, rps float64) *rate.Limiter {
	e.mu.Lock()
	defer e.mu.Unlock()
	l, ok := e.limiters[id]
	if !ok {
		l = rate.NewLimiter(rate.Limit(rps), 5)
		e.limiters[id] = l
	}
	return l
}

func (e *Engine) updater(p db.Provider) (provider.Updater, error) {
	key := string(p.CredentialsEnc)
	e.mu.Lock()
	c, ok := e.cache[p.ID]
	e.mu.Unlock()
	if ok && c.key == key {
		return c.u, nil
	}
	plain, err := e.Box.Open(p.CredentialsEnc, "provider:"+p.Kind)
	if err != nil {
		return nil, &provider.Error{Err: fmt.Errorf("cannot decrypt credentials (wrong KRONDNS_SECRET_KEY?): %w", err)}
	}
	u, err := e.newProvider(p.Kind, plain)
	if err != nil {
		return nil, &provider.Error{Err: err}
	}
	e.mu.Lock()
	e.cache[p.ID] = cachedProvider{key, u}
	e.mu.Unlock()
	return u, nil
}

func backoff(attempt int64, hint time.Duration) time.Duration {
	d := 5 * time.Second << min(attempt-1, 8) // 5s, 10s, ... capped below
	if d > 15*time.Minute {
		d = 15 * time.Minute
	}
	d += time.Duration(rand.Int63n(int64(d)/4 + 1)) // jitter
	return max(d, hint)
}

// processOne claims and runs a single due job. It reports whether one was found.
func (e *Engine) processOne(ctx context.Context) (bool, error) {
	now := e.now()
	job, err := e.Q.ClaimJob(ctx, db.ClaimJobParams{
		Worker:     sql.NullString{String: e.workerID, Valid: true},
		LeaseUntil: sql.NullString{String: e.stamp(now.Add(lease)), Valid: true},
		Now:        e.stamp(now),
	})
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	rec, err := e.Q.GetRecord(ctx, job.RecordID)
	if err != nil {
		return true, e.Q.FailJob(ctx, db.FailJobParams{LastError: sql.NullString{String: "record is gone", Valid: true}, ID: job.ID})
	}
	if rec.Enabled == 0 {
		_, err = e.Q.CompleteJob(ctx, db.CompleteJobParams{ID: job.ID, Desired: job.Desired})
		return true, err
	}
	host, err := e.Q.GetHost(ctx, rec.HostID)
	if err != nil {
		return true, err
	}

	runErr := e.apply(ctx, rec, job)
	if runErr == nil {
		if err := e.Q.SetRecordApplied(ctx, db.SetRecordAppliedParams{AppliedValue: sql.NullString{String: job.Desired, Valid: true}, ID: rec.ID}); err != nil {
			return true, err
		}
		n, err := e.Q.CompleteJob(ctx, db.CompleteJobParams{ID: job.ID, Desired: job.Desired})
		if err != nil {
			return true, err
		}
		if n == 0 { // the desired value changed while we were working
			return true, e.Q.RequeueJob(ctx, db.RequeueJobParams{RunAfter: e.stamp(e.now()), ID: job.ID})
		}
		e.event(ctx, e.Q, host, "record.updated", map[string]any{"name": rec.Name, "type": rec.Type, "value": job.Desired})
		return true, nil
	}

	msg := sql.NullString{String: runErr.Error(), Valid: true}
	retry, hint := provider.IsRetryable(runErr)
	if retry && job.Attempts < maxAttempts {
		next := e.now().Add(backoff(job.Attempts, hint))
		e.Q.SetRecordStatus(ctx, db.SetRecordStatusParams{Status: "pending", LastError: msg, ID: rec.ID})
		return true, e.Q.RequeueJob(ctx, db.RequeueJobParams{RunAfter: e.stamp(next), LastError: msg, ID: job.ID})
	}
	e.Q.SetRecordStatus(ctx, db.SetRecordStatusParams{Status: "error", LastError: msg, ID: rec.ID})
	e.event(ctx, e.Q, host, "job.failed", map[string]any{"name": rec.Name, "type": rec.Type, "error": runErr.Error()})
	return true, e.Q.FailJob(ctx, db.FailJobParams{LastError: msg, ID: job.ID})
}

func (e *Engine) apply(ctx context.Context, rec db.Record, job db.Job) error {
	p, err := e.Q.GetProvider(ctx, rec.ProviderID)
	if err != nil {
		return &provider.Error{Err: fmt.Errorf("provider is gone: %w", err)}
	}
	u, err := e.updater(p)
	if err != nil {
		return err
	}
	rps := 1.0
	if k, ok := provider.KindInfo(p.Kind); ok {
		rps = k.RPS
	}
	if err := e.limiter(p.ID, rps).Wait(ctx); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return u.Update(cctx, provider.Record{Zone: rec.Zone, Name: rec.Name, Type: rec.Type, TTL: int(rec.Ttl)}, job.Desired)
}
