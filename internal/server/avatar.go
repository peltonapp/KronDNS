package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/peltonapp/krondns/internal/store/db"
)

const avatarTTL = 24 * time.Hour

// handleAvatar serves a user's avatar. Gravatar is fetched by the server and
// cached, so browsers never contact gravatar.com (no visitor IPs leak).
func (s *Server) handleAvatar(w http.ResponseWriter, r *http.Request, _ db.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusNotFound)
		return
	}
	u, err := s.Q.GetUser(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if u.AvatarSource == "gravatar" && u.Email.Valid {
		if data, ctype := s.gravatar(r.Context(), u); data != nil {
			w.Header().Set("Content-Type", ctype)
			w.Write(data)
			return
		}
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	io.WriteString(w, initialsSVG(u.DisplayName, u.Username))
}

// fetchGravatar asks Gravatar for the image of an email. A nil result with a nil
// error means Gravatar has no picture for that address.
func (s *Server) fetchGravatar(ctx context.Context, email string) ([]byte, string, error) {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	url := fmt.Sprintf("https://www.gravatar.com/avatar/%s?s=256&d=404", hex.EncodeToString(sum[:]))
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := s.avatarHTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	ctype := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(ctype, "image/") {
		return nil, ctype, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	return data, ctype, err
}

func (s *Server) gravatar(ctx context.Context, u db.User) ([]byte, string) {
	if c, err := s.Q.GetAvatarCache(ctx, u.ID); err == nil {
		if t, err := time.Parse(timeFmt, c.FetchedAt); err == nil && time.Since(t) < avatarTTL {
			return c.Data, c.ContentType.String // nil data = negative cache
		}
	}
	data, ctype, err := s.fetchGravatar(ctx, u.Email.String)
	if err != nil {
		return nil, "" // network failure: do not cache, fall back to initials
	}
	s.Q.UpsertAvatarCache(ctx, db.UpsertAvatarCacheParams{
		UserID: u.ID, Data: data, ContentType: sql.NullString{String: ctype, Valid: data != nil}, FetchedAt: now(),
	})
	return data, ctype
}

// handleGravatarPreview lets the wizard and settings show the picture live while
// the user decides. It is open to a signed-in user or someone holding a setup
// token, and the browser still never contacts Gravatar itself.
func (s *Server) handleGravatarPreview(w http.ResponseWriter, r *http.Request) {
	ok := false
	if _, signedIn := s.currentUser(r); signedIn {
		ok = true
	} else if c, err := r.Cookie(setupCookie); err == nil && s.Gate.Valid(c.Value) {
		ok = true
	}
	if !ok {
		apiError(w, http.StatusUnauthorized, "sign in required")
		return
	}
	ip := clientIP(r)
	if s.previewIP.Blocked(ip) {
		apiError(w, http.StatusTooManyRequests, "slow down")
		return
	}
	s.previewIP.Fail(ip) // counts every request; the limit is requests per window
	email := strings.TrimSpace(r.URL.Query().Get("email"))
	if validEmail(email) != nil {
		apiError(w, http.StatusUnprocessableEntity, "enter a valid email address")
		return
	}
	data, ctype, err := s.fetchGravatar(r.Context(), email)
	if err != nil {
		apiError(w, http.StatusBadGateway, "could not reach Gravatar")
		return
	}
	if data == nil {
		apiError(w, http.StatusNotFound, "no Gravatar for that address")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Write(data)
}

var avatarColors = []string{"#2f6fed", "#1f9d6b", "#d9822b", "#c2415d", "#7a5af8", "#0e8aa6"}

// initialsSVG is a flat avatar with a hard bottom lip, matching the UI.
func initialsSVG(display, username string) string {
	name := strings.TrimSpace(display)
	if name == "" {
		name = username
	}
	var initials []rune
	for _, f := range strings.Fields(name) {
		initials = append(initials, unicode.ToUpper([]rune(f)[0]))
		if len(initials) == 2 {
			break
		}
	}
	h := 0
	for _, c := range username {
		h = (h*31 + int(c)) % len(avatarColors)
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="54" r="46" fill="rgba(0,0,0,.28)"/><circle cx="50" cy="50" r="46" fill="%s"/><text x="50" y="50" dy=".35em" text-anchor="middle" font-family="system-ui,sans-serif" font-size="38" font-weight="700" fill="#fff">%s</text></svg>`,
		avatarColors[h], html.EscapeString(string(initials)))
}
