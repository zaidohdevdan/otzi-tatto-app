CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    email TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS subscriptions (
    subject_key TEXT PRIMARY KEY,
    tier TEXT NOT NULL DEFAULT 'demo' CHECK (tier IN ('demo', 'plus', 'pro')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS daily_ai_usage (
    subject_key TEXT NOT NULL,
    usage_day DATE NOT NULL,
    used_count INT NOT NULL DEFAULT 0 CHECK (used_count >= 0),
    PRIMARY KEY (subject_key, usage_day)
);

CREATE INDEX IF NOT EXISTS idx_daily_ai_usage_day ON daily_ai_usage (usage_day);
