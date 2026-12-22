-- +goose Up
CREATE TABLE usage_periods (
    period_start date PRIMARY KEY,
    egress_bytes bigint NOT NULL DEFAULT 0,
    locked       boolean NOT NULL DEFAULT false,
    override     boolean NOT NULL DEFAULT false,
    locked_at    timestamptz
);

CREATE TABLE settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE settings;
DROP TABLE usage_periods;
