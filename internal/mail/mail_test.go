package mail

import (
	"bufio"
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
)

// fakeSMTP accepts one message in plain mode and returns what it received.
func fakeSMTP(t *testing.T) (port int, got chan string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		say := func(s string) { c.Write([]byte(s + "\r\n")) }
		say("220 fake ESMTP")
		var rcpts []string
		var data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			switch {
			case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
				say("250 fake")
			case strings.HasPrefix(line, "MAIL FROM"):
				say("250 ok")
			case strings.HasPrefix(line, "RCPT TO"):
				rcpts = append(rcpts, line)
				say("250 ok")
			case line == "DATA":
				say("354 go")
				for {
					l, _ := r.ReadString('\n')
					if strings.TrimRight(l, "\r\n") == "." {
						break
					}
					data.WriteString(l)
				}
				say("250 queued")
			case line == "QUIT":
				say("221 bye")
				got <- strings.Join(rcpts, "|") + "\n" + data.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, got
}

func TestSendPlain(t *testing.T) {
	port, got := fakeSMTP(t)
	cfg := Config{Host: "127.0.0.1", Port: port, From: "noreply@example.com", Security: "none"}
	if err := Send(context.Background(), cfg, "bob@example.com", "Invite ✉", "Hello Bob\nlink: https://x/y"); err != nil {
		t.Fatal(err)
	}
	msg := <-got
	if !strings.Contains(msg, "RCPT TO:<bob@example.com>") {
		t.Errorf("recipient missing: %s", msg)
	}
	if !strings.Contains(msg, "Subject: =?utf-8?q?") {
		t.Errorf("non-ASCII subject was not encoded: %s", msg)
	}
	body := msg[strings.Index(msg, "\r\n\r\n")+4:]
	dec, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.TrimSpace(body), "\r\n", ""))
	if err != nil || !strings.Contains(string(dec), "link: https://x/y") {
		t.Errorf("body did not round-trip: %q %v", dec, err)
	}
}

func TestHeaderInjectionRefused(t *testing.T) {
	cfg := Config{Host: "127.0.0.1", Port: 1, From: "a@example.com", Security: "none"}
	for _, bad := range []string{"bob@example.com\r\nBcc: eve@example.com", "x@y\nz"} {
		if err := Send(context.Background(), cfg, bad, "s", "b"); err == nil || !strings.Contains(err.Error(), "line break") {
			t.Errorf("recipient %q not refused: %v", bad, err)
		}
	}
	if err := Send(context.Background(), cfg, "a@b.c", "subject\r\nBcc: x", "b"); err == nil || !strings.Contains(err.Error(), "line break") {
		t.Errorf("subject injection not refused: %v", err)
	}
}

func TestStartTLSRequiredWhenConfigured(t *testing.T) {
	port, _ := fakeSMTP(t) // does not advertise STARTTLS
	cfg := Config{Host: "127.0.0.1", Port: port, From: "a@example.com", Security: "starttls"}
	if err := Send(context.Background(), cfg, "bob@example.com", "s", "b"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("must not fall back to plaintext: %v", err)
	}
}
