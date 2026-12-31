-- Perchline SQLite schema. WAL mode; single file (~/.perchline/perchline.db).
PRAGMA journal_mode = WAL;

CREATE TABLE IF NOT EXISTS agents (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    prompt          TEXT NOT NULL,
    model           TEXT NOT NULL DEFAULT 'anthropic/claude-sonnet-4-6',
    provider        TEXT NOT NULL DEFAULT '',
    model_opts      TEXT NOT NULL DEFAULT '{}',
    permissions     TEXT NOT NULL DEFAULT '{}',
    imports         TEXT NOT NULL DEFAULT '{}',
    schedule        TEXT,
    webhook_secret  TEXT,
    max_runtime     TEXT NOT NULL DEFAULT '3m',
    max_rounds      INTEGER NOT NULL DEFAULT 5,
    enabled         INTEGER NOT NULL DEFAULT 1,
    source          TEXT NOT NULL DEFAULT 'yaml',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    deleted_at      TEXT,
    delegate_targets TEXT NOT NULL DEFAULT '[]',
    line_id         TEXT
);

-- Organizational Lines. parent_line_id is self-referencing; line membership
-- lives on agents.line_id so each operator belongs to at most one Line.
CREATE TABLE IF NOT EXISTS lines (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL DEFAULT '',
    description     TEXT NOT NULL DEFAULT '',
    output          TEXT NOT NULL DEFAULT '',
    lead_operator_id TEXT NOT NULL DEFAULT '',
    parent_line_id  TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    deleted_at      TEXT
);

CREATE INDEX IF NOT EXISTS idx_lines_parent ON lines(parent_line_id);

-- Shared custom providers, keyed by name (the same string agents reference
-- via their provider field). Agents no longer carry providers inline.
CREATE TABLE IF NOT EXISTS custom_providers (
    name        TEXT PRIMARY KEY,
    base_url    TEXT NOT NULL DEFAULT '',
    api         TEXT NOT NULL DEFAULT '',
    auth_header INTEGER NOT NULL DEFAULT 0,
    api_key_env TEXT NOT NULL DEFAULT '',
    models      TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE IF NOT EXISTS runs (
    id           TEXT PRIMARY KEY,
    agent_id     TEXT NOT NULL REFERENCES agents(id),
    trigger      TEXT NOT NULL,
    input        TEXT,
    status       TEXT NOT NULL DEFAULT 'pending',
    output       TEXT,
    error        TEXT,
    tokens_in    INTEGER NOT NULL DEFAULT 0,
    tokens_out   INTEGER NOT NULL DEFAULT 0,
    cost_usd     REAL NOT NULL DEFAULT 0.0,
    started_at   TEXT,
    ended_at     TEXT,
    duration_ms  INTEGER,
    container_id TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_runs_agent_time ON runs(agent_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_runs_status     ON runs(status, started_at DESC);

CREATE TABLE IF NOT EXISTS run_events (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id TEXT NOT NULL REFERENCES runs(id),
    seq    INTEGER NOT NULL,
    type   TEXT NOT NULL,
    data   TEXT NOT NULL,
    created_at TEXT
);

CREATE INDEX IF NOT EXISTS idx_events_run ON run_events(run_id, seq);

-- Shared secrets, global by env-var name. Both value columns are AES-256-GCM
-- ciphertext (base64), never plaintext — values are never returned by any
-- route; the only read is the execution path's ResolveSecret.
CREATE TABLE IF NOT EXISTS secrets (
    name          TEXT PRIMARY KEY,
    env_cipher    TEXT NOT NULL DEFAULT '',
    manual_cipher TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL DEFAULT ''
);
