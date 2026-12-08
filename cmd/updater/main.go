// Command updater is a small sidecar that holds the Docker socket so the main
// KronDNS container never has to. It exposes one operation, "pull the
// configured image at a tag and recreate the service", and streams progress.
package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

var tagRe = regexp.MustCompile(`^(latest|v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?)$`)

type updater struct {
	secret     string
	image      string // only this image can ever be pulled
	service    string
	composeDir string
	docker     *http.Client // talks to the Engine API over the unix socket
	mu         sync.Mutex
}

type event struct {
	Stage   string  `json:"stage"` // pull | recreate | done | error
	Percent float64 `json:"percent,omitempty"`
	Message string  `json:"message,omitempty"`
}

func main() {
	sock := getenv("DOCKER_SOCK", "/var/run/docker.sock")
	u := &updater{
		secret:     os.Getenv("UPDATER_SECRET"),
		image:      getenv("UPDATER_IMAGE", "ghcr.io/peltonapp/krondns"),
		service:    getenv("UPDATER_SERVICE", "krondns"),
		composeDir: getenv("UPDATER_COMPOSE_DIR", "/opt/krondns"),
		docker: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sock)
			},
		}},
	}
	if len(u.secret) < 32 {
		slog.Error("UPDATER_SECRET must be at least 32 characters")
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("POST /update", u.handleUpdate)
	srv := &http.Server{Addr: getenv("UPDATER_ADDR", ":8081"), Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	slog.Info("updater listening", "addr", srv.Addr, "image", u.image)
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

func (u *updater) authorized(r *http.Request) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return subtle.ConstantTimeCompare([]byte(got), []byte(u.secret)) == 1
}

func (u *updater) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if !u.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		Tag string `json:"tag"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || !tagRe.MatchString(req.Tag) {
		http.Error(w, "invalid tag", http.StatusBadRequest)
		return
	}
	if !u.mu.TryLock() {
		http.Error(w, "update already running", http.StatusConflict)
		return
	}
	defer u.mu.Unlock()

	w.Header().Set("Content-Type", "application/x-ndjson")
	flusher, _ := w.(http.Flusher)
	send := func(e event) {
		json.NewEncoder(w).Encode(e)
		if flusher != nil {
			flusher.Flush()
		}
	}
	// Detach from the request: the update must finish even if the client
	// disconnects, which it will when the app container is replaced.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Minute)
	defer cancel()

	if err := u.pull(ctx, req.Tag, send); err != nil {
		send(event{Stage: "error", Message: err.Error()})
		return
	}
	send(event{Stage: "recreate"})
	if err := u.recreate(ctx, req.Tag); err != nil {
		send(event{Stage: "error", Message: err.Error()})
		return
	}
	send(event{Stage: "done"})
}

// pull streams the Engine API's per-layer progress and reduces it to one percentage.
func (u *updater) pull(ctx context.Context, tag string, send func(event)) error {
	url := fmt.Sprintf("http://docker/images/create?fromImage=%s&tag=%s", u.image, tag)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	resp, err := u.docker.Do(req)
	if err != nil {
		return fmt.Errorf("docker socket: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("pull failed: %s", resp.Status)
	}
	type layer struct{ cur, total int64 }
	layers := map[string]layer{}
	var last float64 = -1
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var m struct {
			ID     string `json:"id"`
			Error  string `json:"error"`
			Detail struct {
				Current int64 `json:"current"`
				Total   int64 `json:"total"`
			} `json:"progressDetail"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Error != "" {
			return fmt.Errorf("pull: %s", m.Error)
		}
		if m.ID == "" || m.Detail.Total == 0 {
			continue
		}
		layers[m.ID] = layer{m.Detail.Current, m.Detail.Total}
		var cur, total int64
		for _, l := range layers {
			cur += l.cur
			total += l.total
		}
		if p := float64(cur) / float64(total) * 100; p-last >= 1 {
			last = p
			send(event{Stage: "pull", Percent: p})
		}
	}
	send(event{Stage: "pull", Percent: 100})
	return sc.Err()
}

// recreate persists the chosen tag in .env, then lets compose swap the container.
func (u *updater) recreate(ctx context.Context, tag string) error {
	envFile := u.composeDir + "/.env"
	if err := setEnvVar(envFile, "KRONDNS_TAG", tag); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "docker", "compose", "--project-directory", u.composeDir,
		"up", "-d", "--no-deps", u.service)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("compose up: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func setEnvVar(path, key, val string) error {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var out []string
	found := false
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if strings.HasPrefix(line, key+"=") {
			line, found = key+"="+val, true
		}
		if line != "" {
			out = append(out, line)
		}
	}
	if !found {
		out = append(out, key+"="+val)
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o600)
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
