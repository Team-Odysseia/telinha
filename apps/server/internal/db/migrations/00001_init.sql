-- +goose Up
CREATE TABLE devices (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    token_hash    bytea NOT NULL UNIQUE,
    last_nickname text NOT NULL,
    last_ip       inet,
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE lobbies (
    id              uuid PRIMARY KEY DEFAULT uuidv7(),
    code            text NOT NULL UNIQUE,
    name            text NOT NULL,
    owner_device_id uuid REFERENCES devices (id),
    password_hash   text,
    share_policy    text NOT NULL DEFAULT 'everyone' CHECK (share_policy IN ('everyone', 'permitted')),
    max_members     int NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz
);

CREATE TABLE lobby_share_permissions (
    lobby_id   uuid NOT NULL REFERENCES lobbies (id),
    device_id  uuid NOT NULL REFERENCES devices (id),
    granted_by uuid NOT NULL REFERENCES devices (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (lobby_id, device_id)
);

CREATE TABLE lobby_bans (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    lobby_id   uuid NOT NULL REFERENCES lobbies (id),
    device_id  uuid NOT NULL REFERENCES devices (id),
    ip         inet,
    banned_by  uuid NOT NULL REFERENCES devices (id),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lobby_bans_lobby_device_idx ON lobby_bans (lobby_id, device_id);
CREATE INDEX lobby_bans_lobby_ip_idx ON lobby_bans (lobby_id, ip);

CREATE TABLE global_bans (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    device_id  uuid REFERENCES devices (id),
    ip         inet,
    block_ip   boolean NOT NULL DEFAULT false,
    reason     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (device_id IS NOT NULL OR ip IS NOT NULL)
);
CREATE INDEX global_bans_device_idx ON global_bans (device_id);
CREATE INDEX global_bans_ip_idx ON global_bans (ip);

-- +goose Down
DROP TABLE global_bans;
DROP TABLE lobby_bans;
DROP TABLE lobby_share_permissions;
DROP TABLE lobbies;
DROP TABLE devices;
