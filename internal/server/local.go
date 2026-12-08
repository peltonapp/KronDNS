package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"

	"github.com/peltonapp/krondns/internal/store/db"
)

// localUser marks a request that was made in-process on behalf of a user. The key type is
// unexported and a context cannot arrive over the network, so only code in this process
// (the command line) can sign a request in this way.
type localUser struct{}

// LocalError is an API error answered to a LocalClient.
type LocalError struct {
	Status  int
	Message string
	Field   string
}

func (e *LocalError) Error() string { return e.Message }

// LocalClient calls the API in-process as one user. The command line uses it, so it
// validates, limits and records exactly like the web interface and can never drift from it.
type LocalClient struct {
	h    http.Handler
	user db.User
}

// emptyFS stands in for the web interface, which a command-line call never serves.
type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }

// NewLocalClient builds the API for d and returns a client that acts as user.
func NewLocalClient(d Deps, user db.User) *LocalClient {
	return &LocalClient{h: New(emptyFS{}, d), user: user}
}

// Do sends one request and decodes a JSON answer into out (when out is not nil). A status
// of 400 or more is returned as a *LocalError.
func (c *LocalClient) Do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "http://localhost"+path, body).WithContext(context.WithValue(ctx, localUser{}, c.user))
	req.Header.Set("Origin", "http://localhost") // passes the same-origin check
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code >= 400 {
		var e struct{ Error, Field string }
		json.Unmarshal(rec.Body.Bytes(), &e)
		if e.Error == "" {
			e.Error = http.StatusText(rec.Code)
		}
		return &LocalError{Status: rec.Code, Message: e.Error, Field: e.Field}
	}
	if out != nil && rec.Body.Len() > 0 {
		return json.Unmarshal(rec.Body.Bytes(), out)
	}
	return nil
}

// CheckPassword applies the rule for new passwords (used by the CLI's password reset).
func CheckPassword(password string) error { return validPassword(password) }
