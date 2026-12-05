// Package auth handles the owner account, sign-in, sessions, API keys,
// roles and lockouts.
//
//   - Passwords: argon2id.
//   - Sessions: random 256-bit tokens in an HttpOnly cookie, stored hashed,
//     sliding 30-day expiry.
//   - API keys: 32 hex characters (the *arr format, so compat clients accept
//     them), stored hashed, plus an encrypted copy of the default key so the
//     owner can reveal and copy it on Settings · General.
//   - Lockout: 10 failed sign-ins lock the account for 15 minutes; 10 failures
//     from one address within 15 minutes lock that address for 15 minutes.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
)

// Roles.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
	RoleKids   = "kids"
)

// Lockout policy.
const (
	MaxFailures   = 10
	LockFor       = 15 * time.Minute
	SessionTTL    = 30 * 24 * time.Hour
	touchInterval = time.Minute
	// DefaultKeyName is the API key shown on Settings · General.
	DefaultKeyName = "default"
	defaultKeyRef  = "apikey:default"
)

// Principal is who is making a request.
type Principal struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Via    string `json:"via"` // session | apikey
	Scopes string `json:"-"`
}

// IsAdmin reports whether the principal may use admin features.
func (p Principal) IsAdmin() bool { return p.Role == RoleOwner || p.Role == RoleAdmin }

// Errors returned to the API layer (which turns them into plain words).
var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrOwnerExists        = errors.New("an owner account already exists")
	ErrNoSession          = errors.New("no valid session")
	ErrBadAPIKey          = errors.New("invalid API key")
)

// LockedError means sign-in is refused until Until.
type LockedError struct {
	Until time.Time
	ByIP  bool
}

func (e *LockedError) Error() string {
	return fmt.Sprintf("sign-in locked until %s", e.Until.Format(time.RFC3339))
}

// Service implements authentication.
type Service struct {
	db      *db.DB
	secrets *secrets.Store
	clock   clock.Clock
	log     *slog.Logger
	argon   Argon2Params
	// hashSlots bounds concurrent argon2 work (19 MiB each) so a burst of
	// sign-ins can't exhaust memory on a small box.
	hashSlots chan struct{}
	// dummyHash is verified for unknown usernames so failures take the same
	// time either way. Built on first use, not at startup, to keep idle
	// memory low.
	dummyOnce sync.Once
	dummyHash string
	dummyErr  error
	hasOwner  atomic.Bool
	// afterVerify runs between a sign-in's password check and its session
	// (nil outside tests: item 159 A-3's test changes the password there).
	afterVerify func()
}

// New returns the auth service.
func New(d *db.DB, s *secrets.Store, c clock.Clock, log *slog.Logger, p Argon2Params) (*Service, error) {
	return &Service{db: d, secrets: s, clock: c, log: log, argon: p, hashSlots: make(chan struct{}, 4)}, nil
}

func (s *Service) dummy() (string, error) {
	s.dummyOnce.Do(func() { s.dummyHash, s.dummyErr = HashPassword("not-a-real-password", s.argon) })
	return s.dummyHash, s.dummyErr
}

func (s *Service) withHashSlot(ctx context.Context, fn func()) error {
	select {
	case s.hashSlots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() {
		<-s.hashSlots
		// argon2 allocates its whole memory cost per call. Hand it back to
		// the OS once no hash is running, so idle memory stays low.
		if len(s.hashSlots) == 0 {
			go debug.FreeOSMemory()
		}
	}()
	fn()
	return nil
}

// NeedsOwner reports whether first-run setup still has to create the owner.
func (s *Service) NeedsOwner(ctx context.Context) (bool, error) {
	if s.hasOwner.Load() {
		return false, nil
	}
	n, err := s.db.Q.CountOwners(ctx)
	if err != nil {
		return false, fmt.Errorf("count owners: %w", err)
	}
	if n > 0 {
		s.hasOwner.Store(true)
		return false, nil
	}
	return true, nil
}

// NewOwner is the setup step 1 form.
type NewOwner struct {
	DisplayName string
	Username    string
	Email       string
	Password    string
}

// FieldError is a validation problem in plain words.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError lists invalid fields.
type ValidationError struct{ Fields []FieldError }

func (v *ValidationError) Error() string { return "invalid input" }

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,31}$`)

// MinPasswordLen is the minimum owner password length.
const MinPasswordLen = 12

func (n *NewOwner) validate() error {
	n.DisplayName = strings.TrimSpace(n.DisplayName)
	n.Username = strings.TrimSpace(n.Username)
	n.Email = strings.TrimSpace(n.Email)
	var errs []FieldError
	if l := utf8.RuneCountInString(n.DisplayName); l < 1 || l > 40 {
		errs = append(errs, FieldError{"displayName", "Enter a display name of 1 to 40 characters."})
	}
	if !usernameRe.MatchString(n.Username) {
		errs = append(errs, FieldError{"username", "Use 2 to 32 letters, numbers, dots, dashes or underscores, starting with a letter or number."})
	}
	if n.Email != "" {
		if a, err := mail.ParseAddress(n.Email); err != nil || a.Address != n.Email {
			errs = append(errs, FieldError{"email", "Enter an email address like you@home.lan, or leave it empty."})
		}
	}
	if utf8.RuneCountInString(n.Password) < MinPasswordLen {
		errs = append(errs, FieldError{"password", fmt.Sprintf("Use at least %d characters. A few unrelated words work well.", MinPasswordLen)})
	} else if len(n.Password) > 512 {
		errs = append(errs, FieldError{"password", "Use at most 512 characters."})
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}

// CreateOwner creates the owner account. It fails with ErrOwnerExists once
// an owner exists, even under concurrent requests (unique index).
func (s *Service) CreateOwner(ctx context.Context, in NewOwner) (dbgen.User, error) {
	if err := in.validate(); err != nil {
		return dbgen.User{}, err
	}
	if need, err := s.NeedsOwner(ctx); err != nil {
		return dbgen.User{}, err
	} else if !need {
		return dbgen.User{}, ErrOwnerExists
	}
	var hash string
	var herr error
	if err := s.withHashSlot(ctx, func() { hash, herr = HashPassword(in.Password, s.argon) }); err != nil {
		return dbgen.User{}, err
	}
	if herr != nil {
		return dbgen.User{}, herr
	}
	u, err := s.db.Q.CreateUser(ctx, dbgen.CreateUserParams{
		Username: in.Username, DisplayName: in.DisplayName, Email: in.Email,
		Role: RoleOwner, AuthSource: "local", PasswordHash: hash, Now: s.clock.Now().UnixMilli(),
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return dbgen.User{}, ErrOwnerExists
		}
		return dbgen.User{}, fmt.Errorf("create owner: %w", err)
	}
	s.hasOwner.Store(true)
	s.log.Info("owner account created", "user_id", u.ID, "username", u.Username)
	return u, nil
}

// Login checks credentials and returns a new session token.
func (s *Service) Login(ctx context.Context, username, password, ip, ua string) (string, dbgen.User, error) {
	now := s.clock.Now()
	nowMs := now.UnixMilli()

	if f, err := s.db.Q.GetIPFailures(ctx, ip); err == nil && f.LockedUntil > nowMs {
		return "", dbgen.User{}, &LockedError{Until: time.UnixMilli(f.LockedUntil), ByIP: true}
	}

	u, err := s.db.Q.GetUserByUsername(ctx, strings.TrimSpace(username))
	userFound := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", dbgen.User{}, fmt.Errorf("load user: %w", err)
	}
	if userFound && u.LockedUntil > nowMs {
		return "", dbgen.User{}, &LockedError{Until: time.UnixMilli(u.LockedUntil)}
	}
	// Count the attempt before checking the password: checks queue for the
	// hashing slots, so counting afterwards let a burst queued before the
	// lock fell be checked in full (item 130, R6-4). A right password gives
	// the try back below.
	lockUntil := now.Add(LockFor).UnixMilli()
	ipf, userLock, err := s.reserveAttempt(ctx, ip, u.ID, userFound, now, lockUntil)
	if err != nil {
		return "", dbgen.User{}, err
	}

	var hash string
	if userFound && u.PasswordHash != "" {
		hash = u.PasswordHash
	} else if hash, err = s.dummy(); err != nil {
		return "", dbgen.User{}, err
	}
	var ok bool
	var verr error
	if err := s.withHashSlot(ctx, func() { ok, verr = VerifyPassword(password, hash) }); err != nil {
		return "", dbgen.User{}, err
	}
	if verr != nil {
		return "", dbgen.User{}, fmt.Errorf("verify password: %w", verr)
	}

	if !ok || !userFound || u.Suspended != 0 || u.PasswordHash == "" {
		// Already counted (reserveAttempt).
		if userLock > nowMs {
			s.log.Warn("account locked after repeated failed sign-ins", "user_id", u.ID, "ip", ip, "until", time.UnixMilli(userLock))
			return "", dbgen.User{}, &LockedError{Until: time.UnixMilli(userLock)}
		}
		if ipf.LockedUntil > nowMs {
			s.log.Warn("address locked after repeated failed sign-ins", "ip", ip, "until", time.UnixMilli(ipf.LockedUntil))
			return "", dbgen.User{}, &LockedError{Until: time.UnixMilli(ipf.LockedUntil), ByIP: true}
		}
		s.log.Info("sign-in failed", "username", username, "ip", ip)
		return "", dbgen.User{}, ErrInvalidCredentials
	}

	if s.afterVerify != nil {
		s.afterVerify()
	}
	// The session is made in the transaction that checks the password is
	// still the one just verified: a change or reset ends every session at
	// one moment, and a sign-in that checked the old password while it
	// changed would otherwise get a session after that moment and keep it
	// (item 159 A-3). Transactions take the write lock at once, so the
	// change either ends this session too or is seen here.
	var tok string
	stale := false
	err = s.db.Tx(ctx, func(q *dbgen.Queries) error {
		cur, err := q.GetUser(ctx, u.ID)
		if err != nil {
			return fmt.Errorf("load user: %w", err)
		}
		if cur.PasswordHash != u.PasswordHash || cur.Suspended != 0 {
			stale = true
			return nil
		}
		if err := q.ResetLoginFailures(ctx, dbgen.ResetLoginFailuresParams{Now: nowMs, ID: u.ID}); err != nil {
			return fmt.Errorf("reset failures: %w", err)
		}
		if err := q.ClearIPFailures(ctx, ip); err != nil {
			return fmt.Errorf("clear failures: %w", err)
		}
		tok, err = s.newSession(ctx, q, u.ID, ip, ua)
		return err
	})
	if err != nil {
		return "", dbgen.User{}, err
	}
	if stale {
		// Already counted (reserveAttempt), like any wrong password.
		s.log.Warn("sign-in refused: the password changed while it was being checked", "user_id", u.ID, "ip", ip)
		return "", dbgen.User{}, ErrInvalidCredentials
	}
	s.log.Info("signed in", "user_id", u.ID, "ip", ip)
	return tok, u, nil
}

// recordIPFailure counts a failure for ip within a sliding 15-minute window
// and locks the address once it reaches MaxFailures.
func (s *Service) recordIPFailure(ctx context.Context, ip string, now time.Time, lockUntil int64) (dbgen.LoginFailure, error) {
	var out dbgen.LoginFailure
	err := s.db.Tx(ctx, func(q *dbgen.Queries) error {
		cur, err := ipWindow(ctx, q, ip, now)
		if err != nil {
			return err
		}
		out, err = countIPFailure(ctx, q, cur, lockUntil)
		return err
	})
	return out, err
}

// ipWindow is ip's failure count in the current 15-minute window.
func ipWindow(ctx context.Context, q *dbgen.Queries, ip string, now time.Time) (dbgen.LoginFailure, error) {
	cur, err := q.GetIPFailures(ctx, ip)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return cur, err
	}
	if errors.Is(err, sql.ErrNoRows) || cur.FirstAt < now.Add(-LockFor).UnixMilli() {
		cur = dbgen.LoginFailure{Ip: ip, FirstAt: now.UnixMilli()}
	}
	return cur, nil
}

func countIPFailure(ctx context.Context, q *dbgen.Queries, cur dbgen.LoginFailure, lockUntil int64) (dbgen.LoginFailure, error) {
	cur.Failures++
	if cur.Failures >= MaxFailures {
		cur.LockedUntil = lockUntil
	}
	return cur, q.PutIPFailure(ctx, dbgen.PutIPFailureParams(cur))
}

// reserveAttempt counts a sign-in attempt against ip and, when the username
// exists, the account, before its password is checked, in one transaction
// (BEGIN IMMEDIATE, so attempts take turns). It refuses, counting nothing,
// once either is locked: however many arrive at once, at most MaxFailures
// passwords are checked per lock (item 130, R6-4). It returns the address's
// count and the account's lock time with this attempt counted.
func (s *Service) reserveAttempt(ctx context.Context, ip string, userID int64, userFound bool, now time.Time, lockUntil int64) (dbgen.LoginFailure, int64, error) {
	nowMs := now.UnixMilli()
	var ipf dbgen.LoginFailure
	var userLock int64
	var locked *LockedError
	err := s.db.Tx(ctx, func(q *dbgen.Queries) error {
		cur, err := ipWindow(ctx, q, ip, now)
		if err != nil {
			return err
		}
		if cur.LockedUntil > nowMs {
			locked = &LockedError{Until: time.UnixMilli(cur.LockedUntil), ByIP: true}
			return nil
		}
		if userFound {
			u, err := q.GetUser(ctx, userID)
			if err != nil {
				return fmt.Errorf("load user: %w", err)
			}
			if u.LockedUntil > nowMs {
				locked = &LockedError{Until: time.UnixMilli(u.LockedUntil)}
				return nil
			}
			if u.LockedUntil > 0 {
				// The lock has expired: start counting afresh.
				if err := q.ResetLoginFailures(ctx, dbgen.ResetLoginFailuresParams{Now: nowMs, ID: userID}); err != nil {
					return fmt.Errorf("reset failures: %w", err)
				}
			}
			r, err := q.RecordLoginFailure(ctx, dbgen.RecordLoginFailureParams{MaxFailures: MaxFailures, LockUntil: lockUntil, Now: nowMs, ID: userID})
			if err != nil {
				return err
			}
			userLock = r.LockedUntil
		}
		ipf, err = countIPFailure(ctx, q, cur, lockUntil)
		return err
	})
	if err != nil {
		return ipf, 0, fmt.Errorf("count the sign-in attempt: %w", err)
	}
	if locked != nil {
		return ipf, 0, locked
	}
	return ipf, userLock, nil
}

// NewSession creates a session for userID and returns its token.
func (s *Service) NewSession(ctx context.Context, userID int64, ip, ua string) (string, error) {
	return s.newSession(ctx, s.db.Q, userID, ip, ua)
}

// newSession is NewSession through q, so Login can make it in the
// transaction that re-checks the password (item 159 A-3).
func (s *Service) newSession(ctx context.Context, q *dbgen.Queries, userID int64, ip, ua string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("session token: %w", err)
	}
	tok := base64.RawURLEncoding.EncodeToString(raw)
	now := s.clock.Now()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	_, err := q.CreateSession(ctx, dbgen.CreateSessionParams{
		UserID: userID, TokenHash: hashToken(tok), Now: now.UnixMilli(), ExpiresAt: now.Add(SessionTTL).UnixMilli(), Ua: ua, Ip: ip,
	})
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	_ = q.TouchUserSeen(ctx, dbgen.TouchUserSeenParams{Now: now.UnixMilli(), ID: userID})
	return tok, nil
}

func hashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// FromSession resolves a session token to a principal, sliding its expiry.
func (s *Service) FromSession(ctx context.Context, tok string) (Principal, error) {
	if tok == "" {
		return Principal{}, ErrNoSession
	}
	now := s.clock.Now()
	row, err := s.db.Q.GetSessionByHash(ctx, dbgen.GetSessionByHashParams{TokenHash: hashToken(tok), Now: now.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, fmt.Errorf("load session: %w", err)
	}
	if row.User.Suspended != 0 {
		return Principal{}, ErrNoSession
	}
	if now.Sub(time.UnixMilli(row.Session.LastSeenAt)) > touchInterval {
		if err := s.db.Q.TouchSession(ctx, dbgen.TouchSessionParams{Now: now.UnixMilli(), ExpiresAt: now.Add(SessionTTL).UnixMilli(), ID: row.Session.ID}); err != nil {
			s.log.Warn("session not refreshed", "err", err)
		}
		_ = s.db.Q.TouchUserSeen(ctx, dbgen.TouchUserSeenParams{Now: now.UnixMilli(), ID: row.User.ID})
	}
	return Principal{UserID: row.User.ID, Name: row.User.DisplayName, Role: row.User.Role, Via: "session", Scopes: "all"}, nil
}

// Logout deletes the session.
func (s *Service) Logout(ctx context.Context, tok string) error {
	if err := s.db.Q.DeleteSession(ctx, hashToken(tok)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// PruneSessions deletes expired sessions.
func (s *Service) PruneSessions(ctx context.Context) (int64, error) {
	return s.db.Q.DeleteExpiredSessions(ctx, s.clock.Now().UnixMilli())
}

func hashKey(key string) []byte {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(key))))
	return h[:]
}

func newAPIKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("api key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// EnsureAPIKey creates the default API key on first start.
func (s *Service) EnsureAPIKey(ctx context.Context) error {
	_, err := s.db.Q.GetAPIKeyByName(ctx, DefaultKeyName)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("load api key: %w", err)
	}
	_, err = s.RegenerateAPIKey(ctx)
	return err
}

// RegenerateAPIKey replaces the default key; the old one stops working at once.
func (s *Service) RegenerateAPIKey(ctx context.Context) (string, error) {
	key, err := newAPIKey()
	if err != nil {
		return "", err
	}
	old, _ := s.secrets.Get(ctx, defaultKeyRef)
	err = s.db.Tx(ctx, func(q *dbgen.Queries) error {
		if err := s.secrets.PutTx(ctx, q, defaultKeyRef, key); err != nil {
			return err
		}
		_, err := q.UpsertAPIKey(ctx, dbgen.UpsertAPIKeyParams{
			Name: DefaultKeyName, KeyHash: hashKey(key), Last4: key[len(key)-4:], Scopes: "all",
			SecretRef: defaultKeyRef, Now: s.clock.Now().UnixMilli(),
		})
		return err
	})
	if err != nil {
		return "", fmt.Errorf("save api key: %w", err)
	}
	s.log.Info("API key regenerated", "last4", key[len(key)-4:], "replaced_existing", old != "")
	return key, nil
}

// RevealAPIKey returns the default key in full.
func (s *Service) RevealAPIKey(ctx context.Context) (string, error) {
	return s.secrets.Get(ctx, defaultKeyRef)
}

// APIKeyInfo describes the default key without revealing it.
type APIKeyInfo struct {
	Last4      string `json:"last4"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt int64  `json:"lastUsedAt"`
}

// DefaultAPIKeyInfo returns metadata for the default key.
func (s *Service) DefaultAPIKeyInfo(ctx context.Context) (APIKeyInfo, error) {
	k, err := s.db.Q.GetAPIKeyByName(ctx, DefaultKeyName)
	if err != nil {
		return APIKeyInfo{}, fmt.Errorf("load api key: %w", err)
	}
	return APIKeyInfo{Last4: k.Last4, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt}, nil
}

// FromAPIKey resolves an API key. Keys act as an admin, never as the owner:
// admins can reveal the key (Settings · General, the calendar feed), and it
// outlives their role, so it must not pass owner-only checks (field notes
// item 130, R6-1).
func (s *Service) FromAPIKey(ctx context.Context, key string) (Principal, error) {
	if key == "" {
		return Principal{}, ErrBadAPIKey
	}
	k, err := s.db.Q.GetAPIKeyByHash(ctx, hashKey(key))
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, ErrBadAPIKey
	}
	if err != nil {
		return Principal{}, fmt.Errorf("load api key: %w", err)
	}
	now := s.clock.Now().UnixMilli()
	if now-k.LastUsedAt > touchInterval.Milliseconds() {
		_ = s.db.Q.TouchAPIKey(ctx, dbgen.TouchAPIKeyParams{Now: now, ID: k.ID})
	}
	return Principal{Name: "API key " + k.Name, Role: RoleAdmin, Via: "apikey", Scopes: k.Scopes}, nil
}

// User loads a user.
func (s *Service) User(ctx context.Context, id int64) (dbgen.User, error) {
	return s.db.Q.GetUser(ctx, id)
}

// IPLocked reports whether sign-ins from ip are locked out.
func (s *Service) IPLocked(ctx context.Context, ip string) error {
	if f, err := s.db.Q.GetIPFailures(ctx, ip); err == nil && f.LockedUntil > s.clock.Now().UnixMilli() {
		return &LockedError{Until: time.UnixMilli(f.LockedUntil), ByIP: true}
	}
	return nil
}

// FailedExternal counts a failed media-server sign-in against ip (the
// same lockout as local sign-in).
func (s *Service) FailedExternal(ctx context.Context, ip string) error {
	now := s.clock.Now()
	f, err := s.recordIPFailure(ctx, ip, now, now.Add(LockFor).UnixMilli())
	if err != nil {
		return err
	}
	if f.LockedUntil > now.UnixMilli() {
		s.log.Warn("address locked after repeated failed sign-ins", "ip", ip, "until", time.UnixMilli(f.LockedUntil))
		return &LockedError{Until: time.UnixMilli(f.LockedUntil), ByIP: true}
	}
	return nil
}

// SignInUser starts a session for a user who proved who they are some
// other way (a Jellyfin or Plex account).
func (s *Service) SignInUser(ctx context.Context, u dbgen.User, ip, ua, via string) (string, error) {
	if u.Suspended != 0 {
		return "", ErrSuspended
	}
	_ = s.db.Q.ClearIPFailures(ctx, ip)
	tok, err := s.NewSession(ctx, u.ID, ip, ua)
	if err != nil {
		return "", err
	}
	s.log.Info("signed in", "user_id", u.ID, "ip", ip, "via", via)
	return tok, nil
}

// ErrSuspended means the account is suspended.
var ErrSuspended = errors.New("this account is suspended")

// Hash hashes a password with the service's argon2id settings.
func (s *Service) Hash(ctx context.Context, password string) (string, error) {
	var hash string
	var herr error
	if err := s.withHashSlot(ctx, func() { hash, herr = HashPassword(password, s.argon) }); err != nil {
		return "", err
	}
	return hash, herr
}

// ErrNoPassword means the account signs in with Jellyfin or Plex and has no
// password here to change.
var ErrNoPassword = errors.New("this account signs in with a media server and has no password here")

func checkNewPassword(field, password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLen {
		return &ValidationError{Fields: []FieldError{{field, fmt.Sprintf("Use at least %d characters. A few unrelated words work well.", MinPasswordLen)}}}
	}
	if len(password) > 512 {
		return &ValidationError{Fields: []FieldError{{field, "Use at most 512 characters."}}}
	}
	return nil
}

// ChangePassword changes a signed-in user's own password (field notes item
// 130, R6-7). The current password is checked like a sign-in: a wrong one
// counts towards the same lock, so a borrowed session can't guess it. The
// user's other sessions end; the one asking (sessionToken) stays.
func (s *Service) ChangePassword(ctx context.Context, userID int64, sessionToken, current, next, ip string) error {
	if err := checkNewPassword("newPassword", next); err != nil {
		return err
	}
	u, err := s.db.Q.GetUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("load user: %w", err)
	}
	if u.PasswordHash == "" {
		return ErrNoPassword
	}
	now := s.clock.Now()
	nowMs := now.UnixMilli()
	ipf, userLock, err := s.reserveAttempt(ctx, ip, u.ID, true, now, now.Add(LockFor).UnixMilli())
	if err != nil {
		return err
	}
	var ok bool
	var verr error
	if err := s.withHashSlot(ctx, func() { ok, verr = VerifyPassword(current, u.PasswordHash) }); err != nil {
		return err
	}
	if verr != nil {
		return fmt.Errorf("verify password: %w", verr)
	}
	if !ok {
		if userLock > nowMs {
			s.log.Warn("account locked after repeated wrong current passwords", "user_id", u.ID, "ip", ip, "until", time.UnixMilli(userLock))
			return &LockedError{Until: time.UnixMilli(userLock)}
		}
		if ipf.LockedUntil > nowMs {
			return &LockedError{Until: time.UnixMilli(ipf.LockedUntil), ByIP: true}
		}
		return &ValidationError{Fields: []FieldError{{"currentPassword", "That isn't your current password."}}}
	}
	hash, err := s.Hash(ctx, next)
	if err != nil {
		return fmt.Errorf("hash the password: %w", err)
	}
	if err := s.db.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.SetUserPassword(ctx, dbgen.SetUserPasswordParams{PasswordHash: hash, Now: nowMs, ID: u.ID}); err != nil {
			return err
		}
		if err := q.DeleteOtherSessions(ctx, dbgen.DeleteOtherSessionsParams{UserID: u.ID, TokenHash: hashToken(sessionToken)}); err != nil {
			return err
		}
		if err := q.ResetLoginFailures(ctx, dbgen.ResetLoginFailuresParams{Now: nowMs, ID: u.ID}); err != nil {
			return err
		}
		return q.ClearIPFailures(ctx, ip)
	}); err != nil {
		return fmt.Errorf("change the password: %w", err)
	}
	s.log.Info("password changed", "user_id", u.ID, "ip", ip)
	return nil
}

// SetPassword gives someone with a local password a new one, chosen by the
// owner or an admin (field notes item 130, R6-7; the API checks who may).
// Their sessions end and any sign-in lock on the account is lifted.
func (s *Service) SetPassword(ctx context.Context, userID int64, next string) error {
	if err := checkNewPassword("password", next); err != nil {
		return err
	}
	u, err := s.db.Q.GetUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("load user: %w", err)
	}
	if u.PasswordHash == "" {
		return ErrNoPassword
	}
	hash, err := s.Hash(ctx, next)
	if err != nil {
		return fmt.Errorf("hash the password: %w", err)
	}
	now := s.clock.Now().UnixMilli()
	if err := s.db.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.SetUserPassword(ctx, dbgen.SetUserPasswordParams{PasswordHash: hash, Now: now, ID: u.ID}); err != nil {
			return err
		}
		if err := q.DeleteUserSessions(ctx, u.ID); err != nil {
			return err
		}
		return q.ResetLoginFailures(ctx, dbgen.ResetLoginFailuresParams{Now: now, ID: u.ID})
	}); err != nil {
		return fmt.Errorf("set the password: %w", err)
	}
	return nil
}

// ErrNoOwner means there is no owner account to reset (setup hasn't run).
var ErrNoOwner = errors.New("there is no owner account yet: open StayArrwhile and finish setup")

// ResetOwnerPassword gives the owner a new password (field notes item 98).
// It is only reached from the box itself (`stayarrwhile reset-owner`, run
// with docker exec), never over the web: having the box is the proof. It
// also ends every session the owner had and lifts a sign-in lock, so the
// new password works at once and nobody stays signed in with the old one.
// The password itself is never logged.
func (s *Service) ResetOwnerPassword(ctx context.Context, password string) (dbgen.User, error) {
	if n := utf8.RuneCountInString(password); n < MinPasswordLen {
		return dbgen.User{}, &ValidationError{Fields: []FieldError{{"password", fmt.Sprintf("Use at least %d characters.", MinPasswordLen)}}}
	} else if len(password) > 512 {
		return dbgen.User{}, &ValidationError{Fields: []FieldError{{"password", "Use at most 512 characters."}}}
	}
	u, err := s.db.Q.GetOwner(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return dbgen.User{}, ErrNoOwner
	} else if err != nil {
		return dbgen.User{}, fmt.Errorf("find the owner: %w", err)
	}
	hash, err := s.Hash(ctx, password)
	if err != nil {
		return dbgen.User{}, fmt.Errorf("hash the password: %w", err)
	}
	now := s.clock.Now().UnixMilli()
	if err := s.db.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.SetUserPassword(ctx, dbgen.SetUserPasswordParams{PasswordHash: hash, Now: now, ID: u.ID}); err != nil {
			return err
		}
		if err := q.DeleteUserSessions(ctx, u.ID); err != nil {
			return err
		}
		if err := q.ResetLoginFailures(ctx, dbgen.ResetLoginFailuresParams{Now: now, ID: u.ID}); err != nil {
			return err
		}
		// The address locks too: the owner's PC tripped one on the way here,
		// and the box can't tell which address is theirs (item 130, R6-6).
		return q.ClearAllIPFailures(ctx)
	}); err != nil {
		return dbgen.User{}, fmt.Errorf("reset the owner's password: %w", err)
	}
	s.log.Warn("owner password reset from the box", "user_id", u.ID, "username", u.Username)
	return u, nil
}
