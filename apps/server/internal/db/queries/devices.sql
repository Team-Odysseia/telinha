-- name: UpsertDevice :one
INSERT INTO devices (token_hash, last_nickname, last_ip)
VALUES ($1, $2, $3)
ON CONFLICT (token_hash) DO UPDATE
SET last_nickname = EXCLUDED.last_nickname,
    last_ip       = EXCLUDED.last_ip,
    last_seen_at  = now()
RETURNING id;
