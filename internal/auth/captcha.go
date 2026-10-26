package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Captcha is a proof-of-work check that needs no third party and no image. The server hands out a
// puzzle (find the number whose SHA-256 with the salt gives the challenge); the browser works it out
// and sends the answer with the sign-in. It makes every automated guess cost some work, and a puzzle
// is good once. It is not a test for being human, and it does not replace the failure limits.
//
// The scheme is the one ALTCHA uses (https://altcha.org), so the pieces are standard:
//
//	salt      = random hex + "?expires=<unix>"
//	challenge = hex(SHA-256(salt + number))
//	signature = hex(HMAC-SHA-256(key, challenge))
type Captcha struct {
	key  []byte
	mu   sync.Mutex
	used map[string]time.Time // signatures already redeemed, until they would have expired
	ttl  time.Duration
	now  func() time.Time
}

// Challenge is what the browser receives.
type Challenge struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
	MaxNumber int    `json:"maxnumber"`
}

// Solution is what the browser sends back, base64 encoded JSON, with the number it found.
type Solution struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	Number    int    `json:"number"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
}

// NewCaptcha makes a captcha with a key of its own. The key lives in memory only: a restart makes the
// puzzles issued before it invalid, which costs a browser one more fetch.
func NewCaptcha() *Captcha {
	k := make([]byte, 32)
	rand.Read(k)
	return &Captcha{key: k, used: map[string]time.Time{}, ttl: 10 * time.Minute, now: time.Now}
}

func (c *Captcha) sign(challenge string) string {
	m := hmac.New(sha256.New, c.key)
	m.Write([]byte(challenge))
	return hex.EncodeToString(m.Sum(nil))
}

func digest(salt string, n int) string {
	h := sha256.Sum256([]byte(salt + strconv.Itoa(n)))
	return hex.EncodeToString(h[:])
}

// New issues a puzzle whose answer lies between 0 and max; a larger max is more work on average.
func (c *Captcha) New(max int) Challenge {
	raw := make([]byte, 12)
	rand.Read(raw)
	salt := hex.EncodeToString(raw) + "?expires=" + strconv.FormatInt(c.now().Add(c.ttl).Unix(), 10)
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(max)+1))
	ch := digest(salt, int(n.Int64()))
	return Challenge{Algorithm: "SHA-256", Challenge: ch, Salt: salt, Signature: c.sign(ch), MaxNumber: max}
}

// Verify accepts a solution once: the puzzle must be ours, unexpired, solved, and not used before.
func (c *Captcha) Verify(payload string) bool {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
	if err != nil || len(raw) > 2048 {
		return false
	}
	var s Solution
	if json.Unmarshal(raw, &s) != nil || !strings.EqualFold(s.Algorithm, "SHA-256") || s.Number < 0 {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(c.sign(s.Challenge)), []byte(s.Signature)) != 1 {
		return false // not issued by this server
	}
	_, q, ok := strings.Cut(s.Salt, "?expires=")
	exp, err := strconv.ParseInt(q, 10, 64)
	if !ok || err != nil || c.now().Unix() > exp {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(digest(s.Salt, s.Number)), []byte(s.Challenge)) != 1 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for sig, until := range c.used {
		if now.After(until) {
			delete(c.used, sig)
		}
	}
	if _, seen := c.used[s.Signature]; seen {
		return false
	}
	c.used[s.Signature] = time.Unix(exp, 0)
	return true
}
