package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// Secret values are AES-256-GCM ciphertext (base64) at rest in the SQLite
// store. The key lives in a sibling file (<path>.key) next to the database,
// created with 0600 permissions on first run. Anyone with both files can
// read the secrets — the key sits next to the data it protects, so this is
// protection against accidental exposure, not an isolation boundary.
func loadOrCreateSecretKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		if len(b) != 32 {
			return nil, fmt.Errorf("secret key %s: expected 32 bytes, got %d", path, len(b))
		}
		return b, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read secret key: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate secret key: %w", err)
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, fmt.Errorf("write secret key: %w", err)
	}
	return key, nil
}

func encryptSecret(key []byte, plaintext string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ct), nil
}

func decryptSecret(key []byte, ciphertext string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

// --- SQLite secrets ---

func (s *SQLite) ListSecrets(ctx context.Context) ([]perchline.SecretMeta, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT name, env_cipher, manual_cipher, updated_at FROM secrets ORDER BY name ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []perchline.SecretMeta
	for rows.Next() {
		var name, envCipher, manualCipher, updated string
		if err := rows.Scan(&name, &envCipher, &manualCipher, &updated); err != nil {
			return nil, err
		}
		m := perchline.SecretMeta{Name: name, HasEnv: envCipher != "", HasManual: manualCipher != ""}
		if t, err := time.Parse(time.RFC3339Nano, updated); err == nil {
			m.UpdatedAt = t
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ResolveSecret returns the effective value for name: the manual override if
// one is set, otherwise the environment-seeded value. A name with no stored
// value returns ("", false, nil) — the run then fails at the LLM request with
// a clear missing-credential error instead of hanging. Any other failure (a
// failed query, a canceled context, a closed database, an undecryptable row)
// is a genuine infrastructure failure: it propagates as an ordinary error,
// never disguised as absence, per the Store error contract.
func (s *SQLite) ResolveSecret(ctx context.Context, name string) (string, bool, error) {
	var envCipher, manualCipher string
	err := s.db.QueryRowContext(ctx,
		"SELECT env_cipher, manual_cipher FROM secrets WHERE name=?", name).Scan(&envCipher, &manualCipher)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil // genuinely absent, not a failure
		}
		return "", false, err // infrastructure failure, never an absence
	}
	var ciphertext string
	switch {
	case manualCipher != "":
		ciphertext = manualCipher
	case envCipher != "":
		ciphertext = envCipher
	default:
		return "", false, nil // the row exists but holds no value
	}
	v, err := decryptSecret(s.key, ciphertext)
	if err != nil {
		return "", false, fmt.Errorf("decrypt %s: %w", name, err)
	}
	return v, true, nil
}

// SeedSecret inserts a row seeded from Perchline's environment. No-op when the
// name already has a row — stored values win.
func (s *SQLite) SeedSecret(ctx context.Context, name, value string) error {
	ct, err := encryptSecret(s.key, value)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO secrets (name, env_cipher, updated_at) VALUES(?,?,?) ON CONFLICT(name) DO NOTHING",
		name, ct, now)
	return err
}

// SetSecret upserts the manual override. The environment value (if any)
// stays in place; the manual value wins at resolution time.
func (s *SQLite) SetSecret(ctx context.Context, name, value string) error {
	ct, err := encryptSecret(s.key, value)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO secrets (name, manual_cipher, updated_at) VALUES(?,?,?)
		 ON CONFLICT(name) DO UPDATE SET manual_cipher=excluded.manual_cipher, updated_at=excluded.updated_at`,
		name, ct, now)
	return err
}

// DeleteSecret clears the manual override, falling back to the environment
// value (or to unset when no environment value exists). It is idempotent: an
// unknown name is a no-op that returns nil, not a typed not-found sentinel —
// the secret domain is upsert-shaped, per the SecretStore contract.
func (s *SQLite) DeleteSecret(ctx context.Context, name string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx,
		"UPDATE secrets SET manual_cipher='', updated_at=? WHERE name=?", now, name); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		"DELETE FROM secrets WHERE name=? AND manual_cipher='' AND env_cipher=''", name)
	return err
}

// --- Memory secrets ---

func (m *Memory) ListSecrets(ctx context.Context) ([]perchline.SecretMeta, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]perchline.SecretMeta, 0, len(m.secrets))
	for name, s := range m.secrets {
		out = append(out, perchline.SecretMeta{
			Name:      name,
			HasEnv:    s.env != "",
			HasManual: s.manual != "",
			UpdatedAt: s.updated,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ResolveSecret returns the effective value for name. An in-memory registry
// never fails, so the error return is always nil; a name with no stored value
// is reported as ("", false, nil), matching the SQLite contract.
func (m *Memory) ResolveSecret(ctx context.Context, name string) (string, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.secrets[name]
	if !ok {
		return "", false, nil
	}
	if s.manual != "" {
		return s.manual, true, nil
	}
	if s.env != "" {
		return s.env, true, nil
	}
	return "", false, nil
}

func (m *Memory) SeedSecret(ctx context.Context, name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.secrets[name]; ok {
		return nil // stored wins
	}
	m.secrets[name] = memorySecret{env: value, updated: time.Now().UTC()}
	return nil
}

func (m *Memory) SetSecret(ctx context.Context, name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.secrets[name]
	s.manual = value
	s.updated = time.Now().UTC()
	m.secrets[name] = s
	return nil
}

func (m *Memory) DeleteSecret(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.secrets[name]
	if !ok {
		return nil
	}
	s.manual = ""
	s.updated = time.Now().UTC()
	if s.env == "" {
		delete(m.secrets, name)
		return nil
	}
	m.secrets[name] = s
	return nil
}
