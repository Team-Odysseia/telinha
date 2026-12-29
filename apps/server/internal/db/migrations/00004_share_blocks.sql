-- +goose Up
-- Lista de bloqueio do modo "todos podem transmitir" (a de liberação é lobby_share_permissions).
CREATE TABLE lobby_share_blocks (
    lobby_id   uuid NOT NULL REFERENCES lobbies (id),
    device_id  uuid NOT NULL REFERENCES devices (id),
    blocked_by uuid NOT NULL REFERENCES devices (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (lobby_id, device_id)
);

-- +goose Down
DROP TABLE lobby_share_blocks;
