// Package provider holds the DNS provider adapters.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

// Record identifies the DNS record an adapter should keep in sync.
type Record struct {
	Zone string // registrable zone, e.g. example.com
	Name string // fully qualified name, e.g. home.example.com
	Type string // A or AAAA
	TTL  int
}

// Updater sets a record to a value. Implementations must be idempotent:
// setting a record to the value it already has must succeed and ideally
// perform no write.
type Updater interface {
	Update(ctx context.Context, rec Record, value string) error
	// Verify checks that the stored credentials work, without changing anything.
	Verify(ctx context.Context) error
}

// ZoneResolver is implemented by adapters that can find which zone of the account
// contains a name, so users only have to enter the domain.
type ZoneResolver interface {
	ResolveZone(ctx context.Context, fqdn string) (string, error)
}

// Error classifies failures so the worker knows whether retrying can help.
type Error struct {
	Err        error
	Retryable  bool
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// IsRetryable reports whether err is worth retrying. Unclassified errors are
// treated as retryable (network trouble is the common cause).
func IsRetryable(err error) (bool, time.Duration) {
	var pe *Error
	if errors.As(err, &pe) {
		return pe.Retryable, pe.RetryAfter
	}
	return true, 0
}

type Field struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Secret      bool   `json:"secret"`
	Optional    bool   `json:"optional,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
}

// Kind describes an adapter for the UI and the rate limiter.
type Kind struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Fields []Field `json:"fields"`
	// Help tells people how to get these credentials; the dialog shows it above the fields.
	Help *Help `json:"help,omitempty"`
	// RPS is the sustained requests per second the worker allows per provider account.
	RPS float64 `json:"-"`
}

// Help is a short instruction and, optionally, a link that opens the provider's page
// with as much filled in as possible.
type Help struct {
	Text  string `json:"text"`
	URL   string `json:"url,omitempty"`
	Label string `json:"label,omitempty"` // text of the link button
}

type factory struct {
	kind Kind
	make func(creds json.RawMessage) (Updater, error)
}

var registry = map[string]factory{}

func register(k Kind, f func(json.RawMessage) (Updater, error)) { registry[k.ID] = factory{k, f} }

// New builds the adapter for kind from decrypted credentials.
func New(kind string, creds json.RawMessage) (Updater, error) {
	f, ok := registry[kind]
	if !ok {
		return nil, fmt.Errorf("unknown provider kind %q", kind)
	}
	return f.make(creds)
}

func KindInfo(kind string) (Kind, bool) {
	f, ok := registry[kind]
	return f.kind, ok
}

func Kinds() []Kind {
	out := make([]Kind, 0, len(registry))
	for _, f := range registry {
		out = append(out, f.kind)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}
