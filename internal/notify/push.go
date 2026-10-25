package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Sender delivers one message through a configured channel (a person's ntfy topic, their
// Pushover account). Unlike email, which uses the instance's mail server, these carry the
// person's own settings.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Field is one setting of a channel kind, as the settings page shows it.
type Field struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Secret      bool   `json:"secret"`
	Optional    bool   `json:"optional,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
}

// Kind describes a channel type: what to ask for, and how to build a Sender from the answers.
type Kind struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Help   string  `json:"help"`
	Fields []Field `json:"fields"`
	// build validates the settings and returns the Sender. allowPrivate lets it reach
	// addresses on the local network (administrators only).
	build func(cfg map[string]string, allowPrivate bool) (Sender, error)
}

// Build checks a channel's settings and returns its Sender.
func (k Kind) Build(cfg map[string]string, allowPrivate bool) (Sender, error) {
	for _, f := range k.Fields {
		cfg[f.Key] = strings.TrimSpace(cfg[f.Key])
		if cfg[f.Key] == "" && !f.Optional {
			return nil, fmt.Errorf("%s is required", f.Label)
		}
	}
	return k.build(cfg, allowPrivate)
}

// Kinds lists the channel types, in the order the settings page offers them.
var Kinds = []Kind{ntfyKind, pushoverKind}

func KindByID(id string) (Kind, bool) {
	for _, k := range Kinds {
		if k.ID == id {
			return k, true
		}
	}
	return Kind{}, false
}

// AllowPrivateForTests lets the fixed-address channels reach a local test server.
var AllowPrivateForTests = false

// Where the services live; tests point these at a local server.
var (
	NtfyDefault = "https://ntfy.sh"
	PushoverURL = "https://api.pushover.net/1/messages.json"
)

// client reaches a service. Redirects are never followed (a redirect is the usual way to
// turn a harmless URL into a request to an internal one). Unless allowPrivate, it also
// refuses to connect to loopback, private and link-local addresses, so a user on a shared
// instance cannot aim the server at its own network.
func client(allowPrivate bool) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip, err := netip.ParseAddr(host); err != nil || !publicAddr(ip) {
				return errors.New("that address is on a private network; only an administrator may use it")
			}
			return nil
		}
	}
	return &http.Client{
		Timeout:       20 * time.Second,
		Transport:     &http.Transport{DialContext: d.DialContext, Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified() && !ip.IsInterfaceLocalMulticast()
}

func deliver(c *http.Client, req *http.Request, name string) ([]byte, error) {
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return raw, fmt.Errorf("%s: HTTP %d %s", name, resp.StatusCode, strings.TrimSpace(firstLine(string(raw))))
	}
	return raw, nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ---- ntfy (self-hostable) ---------------------------------------------------

var topicRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var ntfyKind = Kind{
	ID:    "ntfy",
	Label: "ntfy",
	Help:  "ntfy sends a push notification to your phone. Use the free service at ntfy.sh, or your own ntfy server (leave the address empty for ntfy.sh). Pick a topic name nobody can guess, and subscribe to it in the ntfy app.",
	Fields: []Field{
		{Key: "server", Label: "Server address", Optional: true, Placeholder: "https://ntfy.sh"},
		{Key: "topic", Label: "Topic"},
		{Key: "token", Label: "Access token", Secret: true, Optional: true},
	},
	build: func(cfg map[string]string, allowPrivate bool) (Sender, error) {
		server := strings.TrimRight(cfg["server"], "/")
		if server == "" {
			server = NtfyDefault
		}
		if u, err := url.Parse(server); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, errors.New("the server address must be a full URL like https://ntfy.example.com")
		}
		if !topicRe.MatchString(cfg["topic"]) {
			return nil, errors.New("the topic may only contain letters, digits, - and _")
		}
		return ntfy{client(allowPrivate), server, cfg["topic"], cfg["token"]}, nil
	},
}

type ntfy struct {
	http                 *http.Client
	server, topic, token string
}

func (n ntfy) Send(ctx context.Context, m Message) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.server+"/"+n.topic, strings.NewReader(m.Body))
	if err != nil {
		return err
	}
	req.Header.Set("Title", strings.NewReplacer("\r", " ", "\n", " ").Replace(m.Subject))
	req.Header.Set("Tags", "warning")
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	if n.token != "" {
		req.Header.Set("Authorization", "Bearer "+n.token)
	}
	_, err = deliver(n.http, req, "ntfy")
	return err
}

// ---- Pushover (a paid service; ntfy above is the self-hosted alternative) ----

var pushoverKind = Kind{
	ID:    "pushover",
	Label: "Pushover",
	Help:  "Pushover is a paid service that sends push notifications. Create an application on pushover.net to get an application token, and copy your user key from your Pushover dashboard. If you prefer something you can host yourself, use ntfy.",
	Fields: []Field{
		{Key: "userKey", Label: "User key", Secret: true},
		{Key: "appToken", Label: "Application token", Secret: true},
	},
	build: func(cfg map[string]string, _ bool) (Sender, error) {
		keyRe := regexp.MustCompile(`^[A-Za-z0-9]{20,40}$`)
		if !keyRe.MatchString(cfg["userKey"]) || !keyRe.MatchString(cfg["appToken"]) {
			return nil, errors.New("Pushover keys are 30 letters and digits; check what you copied")
		}
		return pushover{client(AllowPrivateForTests), cfg["userKey"], cfg["appToken"]}, nil
	},
}

type pushover struct {
	http            *http.Client
	userKey, appKey string
}

func (p pushover) Send(ctx context.Context, m Message) error {
	form := url.Values{"token": {p.appKey}, "user": {p.userKey}, "title": {clip(m.Subject, 250)}, "message": {clip(m.Body, 1024)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, PushoverURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	raw, err := deliver(p.http, req, "pushover")
	if err != nil {
		// Pushover explains a bad key in the body; show that, not just the status.
		var e struct{ Errors []string }
		if json.Unmarshal(raw, &e) == nil && len(e.Errors) > 0 {
			return fmt.Errorf("pushover: %s", strings.Join(e.Errors, ", "))
		}
		return err
	}
	return nil
}
