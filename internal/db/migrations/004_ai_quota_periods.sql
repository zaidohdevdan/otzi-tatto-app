ALTER TABLE subscriptions
    ADD COLUMN IF NOT EXISTS ai_used_lifetime INT NOT NULL DEFAULT 0 CHECK (ai_used_lifetime >= 0);

CREATE TABLE IF NOT EXISTS monthly_ai_usage (
    subject_key TEXT NOT NULL,
    usage_month CHAR(7) NOT NULL,
    used_count INT NOT NULL DEFAULT 0 CHECK (used_count >= 0),
    PRIMARY KEY (subject_key, usage_month)
);

CREATE INDEX IF NOT EXISTS idx_monthly_ai_usage_month ON monthly_ai_usage (usage_month);
