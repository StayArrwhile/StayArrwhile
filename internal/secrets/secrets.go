// Package secrets stores API keys, passwords and tokens encrypted at rest.
//
// Values are sealed with AES-256-GCM. The key lives in /config/secret.key
// (created on first run, mode 0600), never in the database, so a copied
// database alone does not reveal secrets. Every value read or written is
// registered with the log redactor so it can never appear in logs.
package secrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// ErrNotFound is returned when no secret exists for a ref.
var ErrNotFound = errors.New("secret not found")

// Registrar is told about every plaintext secret (the log redactor).
type Registrar interface {
	Register(secret string)
	Forget(secret string)
}

// Store reads and writes encrypted secrets.
type Store struct {
	db    *db.DB
	aead  cipher.AEAD
	reg   Registrar
	clock clock.Clock
}

// LoadOrCreateKey reads the 32-byte key at path, creating it if missing.
func LoadOrCreateKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // /config/secret.key, from configuration
	if err == nil {
		if len(b) != 32 {
			return nil, fmt.Errorf("%s must hold exactly 32 bytes, found %d; restore it from a backup", path, len(b))
		}
		return b, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read secret key: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate secret key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create config dir: %w", err)
	}
	// O_EXCL: never overwrite a key another process just created.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // from configuration
	if err != nil {
		return nil, fmt.Errorf("create secret key: %w", err)
	}
	if _, err := f.Write(key); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write secret key: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("close secret key: %w", err)
	}
	return key, nil
}

// New returns a store using key (32 bytes).
func New(d *db.DB, key []byte, reg Registrar, c clock.Clock) (*Store, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secret cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret gcm: %w", err)
	}
	return &Store{db: d, aead: aead, reg: reg, clock: c}, nil
}

// seal encrypts plaintext with the ref as additional data, so a ciphertext
// copied onto another row fails to open.
func (s *Store) seal(ref, plaintext string) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	return s.aead.Seal(nonce, nonce, []byte(plaintext), []byte(ref)), nil
}

func (s *Store) open(ref string, ct []byte) (string, error) {
	ns := s.aead.NonceSize()
	if len(ct) < ns {
		return "", fmt.Errorf("secret %q is corrupt", ref)
	}
	pt, err := s.aead.Open(nil, ct[:ns], ct[ns:], []byte(ref))
	if err != nil {
		return "", fmt.Errorf("secret %q cannot be decrypted; was secret.key replaced?: %w", ref, err)
	}
	return string(pt), nil
}

// Put stores plaintext under ref, replacing any previous value.
func (s *Store) Put(ctx context.Context, ref, plaintext string) error {
	return s.PutTx(ctx, s.db.Q, ref, plaintext)
}

// PutTx is Put inside an existing transaction.
func (s *Store) PutTx(ctx context.Context, q *dbgen.Queries, ref, plaintext string) error {
	ct, err := s.seal(ref, plaintext)
	if err != nil {
		return err
	}
	if err := q.PutSecret(ctx, dbgen.PutSecretParams{Ref: ref, Ciphertext: ct, Now: s.clock.Now().UnixMilli()}); err != nil {
		return fmt.Errorf("store secret %q: %w", ref, err)
	}
	s.register(plaintext)
	return nil
}

// register tells the redactor about a secret. A secret stored as a JSON
// object (a notification channel's fields, say) is also registered field by
// field: a log line holds the bare webhook address, never the whole
// document (field notes item 130, R6-3).
func (s *Store) register(plaintext string) {
	s.reg.Register(plaintext)
	for _, v := range jsonValues(plaintext) {
		s.reg.Register(v)
	}
}

// jsonValues returns the string values of a JSON object, or nothing.
func jsonValues(plaintext string) []string {
	if !strings.HasPrefix(strings.TrimSpace(plaintext), "{") {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(plaintext), &m) != nil {
		return nil
	}
	var out []string
	for _, v := range m {
		if str, ok := v.(string); ok {
			out = append(out, str)
		}
	}
	return out
}

// Get returns the plaintext for ref.
func (s *Store) Get(ctx context.Context, ref string) (string, error) {
	ct, err := s.db.Q.GetSecret(ctx, ref)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("load secret %q: %w", ref, err)
	}
	pt, err := s.open(ref, ct)
	if err != nil {
		return "", err
	}
	s.register(pt)
	return pt, nil
}

// Delete removes ref.
func (s *Store) Delete(ctx context.Context, ref string) error {
	if pt, err := s.Get(ctx, ref); err == nil {
		defer s.reg.Forget(pt)
	}
	if err := s.db.Q.DeleteSecret(ctx, ref); err != nil {
		return fmt.Errorf("delete secret %q: %w", ref, err)
	}
	return nil
}

// RegisterAll loads every secret once at startup so the redactor knows them
// before any service logs anything.
func (s *Store) RegisterAll(ctx context.Context) error {
	refs, err := s.db.Q.ListSecretRefs(ctx)
	if err != nil {
		return fmt.Errorf("list secrets: %w", err)
	}
	for _, ref := range refs {
		if _, err := s.Get(ctx, ref); err != nil {
			return err
		}
	}
	return nil
}

// SealToken encrypts plaintext into a URL-safe token bound to purpose
// (e.g. a feed's download link, so the indexer's key never leaves).
func (s *Store) SealToken(purpose, plaintext string) (string, error) {
	ct, err := s.seal("token:"+purpose, plaintext)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(ct), nil
}

// OpenToken reverses SealToken.
func (s *Store) OpenToken(purpose, token string) (string, error) {
	ct, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", fmt.Errorf("token isn't valid: %w", err)
	}
	return s.open("token:"+purpose, ct)
}
