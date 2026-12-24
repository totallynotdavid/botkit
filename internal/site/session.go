package site

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	cookieName = "botkit_site"
	// lasts is how long the operator stays signed in.
	lasts = 30 * 24 * time.Hour

	// pace is the least that each try of a password takes, one after another, and
	// maxWaiting how many tries can wait. A guesser gets a few a second, whatever
	// the address.
	pace       = 200 * time.Millisecond
	maxWaiting = 20

	// rounds makes the key of a password slow to compute, so that a stolen cookie
	// does not help to guess the password.
	rounds = 600_000
)

// sessions signs the cookie of the operator. The key comes from the password, so
// a session outlives a restart, and a new password ends all of them.
type sessions struct {
	key     []byte
	waiting chan struct{}
	turn    chan struct{}
	now     func() time.Time
}

func newSessions(password string) *sessions {
	return &sessions{
		key: keyOf(password), waiting: make(chan struct{}, maxWaiting), turn: make(chan struct{}, 1), now: time.Now,
	}
}

// keyOf needs no salt of its own, because the key is never stored.
func keyOf(password string) []byte {
	key, err := pbkdf2.Key(sha256.New, password, []byte("sessions of the website"), rounds, sha256.Size)
	if err != nil {
		panic(err) // the length is a constant that it takes.
	}

	return key
}

// try waits for its turn and reports whether given is the password. It is not
// heard when too many wait.
func (s *sessions) try(given string) (opens, heard bool) {
	select {
	case s.waiting <- struct{}{}:
	default:
		return false, false
	}

	s.turn <- struct{}{}

	least := time.After(pace)
	opens = subtle.ConstantTimeCompare(keyOf(given), s.key) == 1

	<-least
	<-s.turn
	<-s.waiting

	return opens, true
}

// issue makes the value of a cookie: when it ends, a random part and the signature
// of both.
func (s *sessions) issue() string {
	signed := strconv.FormatInt(s.now().Add(lasts).Unix(), 10) + "." + rand.Text()

	return signed + "." + s.sign(signed)
}

func (s *sessions) sign(text string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(text))

	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *sessions) valid(cookie string) bool {
	cut := strings.LastIndexByte(cookie, '.')
	if cut < 0 || !hmac.Equal([]byte(cookie[cut+1:]), []byte(s.sign(cookie[:cut]))) {
		return false
	}

	end, _, _ := strings.Cut(cookie, ".")
	seconds, err := strconv.ParseInt(end, 10, 64)

	return err == nil && s.now().Before(time.Unix(seconds, 0))
}

func (s *site) signIn(writer http.ResponseWriter, request *http.Request) {
	given, err := read[struct {
		Password string `json:"password"`
	}](request)
	if err != nil {
		s.fail(writer, request, err)

		return
	}

	opens, heard := s.sessions.try(given.Password)
	if !heard {
		s.send(writer, request, http.StatusTooManyRequests, failure{Error: "Too many people are signing in. Try again in a minute."})

		return
	}

	if !opens {
		s.log.WarnContext(request.Context(), "wrong password on the website", "from", request.RemoteAddr)
		s.send(writer, request, http.StatusUnauthorized, failure{Error: "That is not the password."})

		return
	}

	http.SetCookie(writer, cookie(request, s.sessions.issue(), int(lasts.Seconds())))
	s.send(writer, request, http.StatusOK, struct{}{})
}

func (s *site) signOut(writer http.ResponseWriter, request *http.Request) {
	http.SetCookie(writer, cookie(request, "", -1))
	s.send(writer, request, http.StatusOK, struct{}{})
}

// cookie is Secure when the browser came over TLS, which a proxy in front of the
// bot tells. Without TLS a browser would not keep a Secure one.
func cookie(request *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure follows the connection, as said above.
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: request.TLS != nil || request.Header.Get("X-Forwarded-Proto") == "https",
	}
}

func (s *site) signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		cookie, err := request.Cookie(cookieName)
		if err != nil || !s.sessions.valid(cookie.Value) {
			s.send(writer, request, http.StatusUnauthorized, failure{Error: "Sign in first."})

			return
		}

		next.ServeHTTP(writer, request)
	})
}
