// Package updates asks GitHub for the latest KronDNS release and remembers the answer.
// Only the version number is ever requested; nothing about this instance is sent.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/peltonapp/krondns/internal/version"
)

// DefaultAPI is the latest-release endpoint. GitHub leaves drafts and pre-releases out of it.
const DefaultAPI = "https://api.github.com/repos/peltonapp/KronDNS/releases/latest"

const maxNotes = 4000 // characters of release notes kept

// Release is what the update UI needs to know about a version.
type Release struct {
	Tag         string    `json:"tag"`     // vMAJOR.MINOR.PATCH, also the image tag
	Version     string    `json:"version"` // without the v
	URL         string    `json:"url"`     // the release page
	Notes       string    `json:"notes"`
	PublishedAt time.Time `json:"publishedAt"`
}

// Checker fetches and caches the latest release. It is safe for concurrent use.
type Checker struct {
	api    string
	client *http.Client
	agent  string

	mu        sync.Mutex
	latest    *Release
	checkedAt time.Time
	lastErr   string
}

// New returns a Checker for the given API URL ("" means DefaultAPI). currentVersion
// is only used for the User-Agent, as GitHub requires one.
func New(api, currentVersion string) *Checker {
	if api == "" {
		api = DefaultAPI
	}
	return &Checker{
		api:    api,
		agent:  "KronDNS/" + currentVersion,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// State is the last known result, without touching the network.
type State struct {
	Latest    *Release
	CheckedAt time.Time
	Err       string
}

func (c *Checker) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return State{Latest: c.latest, CheckedAt: c.checkedAt, Err: c.lastErr}
}

// Check asks GitHub now and stores the result. A failed check keeps the previous release.
func (c *Checker) Check(ctx context.Context) (State, error) {
	rel, err := c.fetch(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.checkedAt = time.Now()
	if err != nil {
		c.lastErr = err.Error()
	} else {
		c.latest, c.lastErr = rel, ""
	}
	return State{Latest: c.latest, CheckedAt: c.checkedAt, Err: c.lastErr}, err
}

func (c *Checker) fetch(ctx context.Context) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", c.agent)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub: %w", errors.Unwrap(err))
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("no release has been published yet")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("GitHub is rate limiting this server, try again later")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		Tag        string    `json:"tag_name"`
		URL        string    `json:"html_url"`
		Body       string    `json:"body"`
		Draft      bool      `json:"draft"`
		Prerelease bool      `json:"prerelease"`
		Published  time.Time `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, errors.New("GitHub sent a reply that could not be read")
	}
	v, err := version.Parse(body.Tag)
	if err != nil || !strings.HasPrefix(body.Tag, "v") || body.Draft || body.Prerelease {
		return nil, fmt.Errorf("the latest release tag %q is not a version KronDNS can install", body.Tag)
	}
	notes := []rune(body.Body)
	if len(notes) > maxNotes {
		notes = append(notes[:maxNotes], '…')
	}
	return &Release{Tag: body.Tag, Version: v.String(), URL: releaseURL(body.URL), Notes: string(notes), PublishedAt: body.Published}, nil
}

// releaseURL only passes on links to github.com, since the page shows it as a link.
func releaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || (u.Host != "github.com" && u.Host != "www.github.com") {
		return ""
	}
	return raw
}

// Run checks once shortly after start and then daily for as long as enabled() says
// automatic checks are on. It returns when ctx ends.
func (c *Checker) Run(ctx context.Context, enabled func(context.Context) bool, first, every time.Duration) {
	timer := time.NewTimer(first)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if enabled(ctx) {
			if _, err := c.Check(ctx); err != nil {
				slog.Warn("update check failed", "err", err)
			}
		}
		timer.Reset(every)
	}
}
