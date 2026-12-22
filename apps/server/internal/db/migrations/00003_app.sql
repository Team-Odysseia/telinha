-- +goose Up
CREATE TABLE app_credentials (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    device_id    uuid NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    token_hash   bytea NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX app_credentials_device_idx ON app_credentials (device_id);

-- +goose Down
DROP TABLE app_credentials;
