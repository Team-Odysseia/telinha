-- name: CreateAppCredential :exec
INSERT INTO app_credentials (device_id, token_hash) VALUES ($1, $2);

-- name: ResolveAppCredential :one
UPDATE app_credentials SET last_seen_at = now() WHERE token_hash = $1 RETURNING device_id;

-- name: DeleteAppCredentials :exec
DELETE FROM app_credentials WHERE device_id = $1;
