CREATE TABLE IF NOT EXISTS "hafidz-test".usage_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES "hafidz-test".users (id),
    model_name TEXT NOT NULL,
    input_tokens INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    cost_usd NUMERIC(10, 6) NOT NULL DEFAULT 0,
    endpoint TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_usage_logs_user_id
ON "hafidz-test".usage_logs (user_id);

CREATE INDEX IF NOT EXISTS idx_usage_logs_created_at
ON "hafidz-test".usage_logs (created_at);
