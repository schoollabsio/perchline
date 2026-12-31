package store

import (
	"context"
	"database/sql"

	"github.com/schoollabsio/perchline/perchline"
)

// --- SQLite providers ---

func (s *SQLite) ListProviders(ctx context.Context) (map[string]perchline.CustomProvider, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, base_url, api, auth_header, api_key_env, models FROM custom_providers ORDER BY name ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]perchline.CustomProvider)
	for rows.Next() {
		var name, baseURL, api, keyEnv, models string
		var authHeader int
		if err := rows.Scan(&name, &baseURL, &api, &authHeader, &keyEnv, &models); err != nil {
			return nil, err
		}
		p := perchline.CustomProvider{
			BaseURL: baseURL, API: api, AuthHeader: authHeader != 0, APIKeyEnv: keyEnv,
		}
		if err := jsonUnmarshalStrict(models, &p.Models); err != nil {
			return nil, err
		}
		out[name] = p
	}
	return out, rows.Err()
}

func (s *SQLite) GetProvider(ctx context.Context, name string) (*perchline.CustomProvider, error) {
	query := "SELECT name, base_url, api, auth_header, api_key_env, models FROM custom_providers WHERE name=?"
	row := s.db.QueryRowContext(ctx, query, name)
	var n, baseURL, api, keyEnv, models string
	var authHeader int
	if err := row.Scan(&n, &baseURL, &api, &authHeader, &keyEnv, &models); err != nil {
		if err == sql.ErrNoRows {
			return nil, perchline.ErrProviderNotFound
		}
		return nil, err
	}
	p := &perchline.CustomProvider{
		BaseURL: baseURL, API: api, AuthHeader: authHeader != 0, APIKeyEnv: keyEnv,
	}
	if err := jsonUnmarshalStrict(models, &p.Models); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *SQLite) CreateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	models, err := jsonMarshal(p.Models)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO custom_providers (name, base_url, api, auth_header, api_key_env, models) VALUES(?,?,?,?,?,?)",
		name, p.BaseURL, p.API, boolToInt(p.AuthHeader), p.APIKeyEnv, string(models))
	if err != nil {
		if isUniqueViolation(err) {
			return perchline.ErrProviderConflict
		}
		return err
	}
	return nil
}

func (s *SQLite) UpdateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	models, err := jsonMarshal(p.Models)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE custom_providers SET base_url=?, api=?, auth_header=?, api_key_env=?, models=? WHERE name=?",
		p.BaseURL, p.API, boolToInt(p.AuthHeader), p.APIKeyEnv, string(models), name)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return perchline.ErrProviderNotFound
	}
	return nil
}

func (s *SQLite) DeleteProvider(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM custom_providers WHERE name=?", name)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return perchline.ErrProviderNotFound
	}
	return nil
}

// --- Memory providers ---

func (m *Memory) ListProviders(ctx context.Context) (map[string]perchline.CustomProvider, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]perchline.CustomProvider, len(m.providers))
	for name, p := range m.providers {
		p.Models = append([]perchline.CustomModel(nil), p.Models...)
		out[name] = p
	}
	return out, nil
}

func (m *Memory) GetProvider(ctx context.Context, name string) (*perchline.CustomProvider, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.providers[name]
	if !ok {
		return nil, perchline.ErrProviderNotFound
	}
	p.Models = append([]perchline.CustomModel(nil), p.Models...)
	return &p, nil
}

func (m *Memory) CreateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.providers[name]; ok {
		return perchline.ErrProviderConflict
	}
	p.Models = append([]perchline.CustomModel(nil), p.Models...)
	m.providers[name] = p
	return nil
}

func (m *Memory) UpdateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.providers[name]; !ok {
		return perchline.ErrProviderNotFound
	}
	p.Models = append([]perchline.CustomModel(nil), p.Models...)
	m.providers[name] = p
	return nil
}

func (m *Memory) DeleteProvider(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.providers[name]; !ok {
		return perchline.ErrProviderNotFound
	}
	delete(m.providers, name)
	return nil
}

var _ perchline.Store = (*Memory)(nil)
