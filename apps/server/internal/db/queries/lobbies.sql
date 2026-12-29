-- name: CreateLobby :one
INSERT INTO lobbies (code, name, owner_device_id, password_hash, max_members, share_policy)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetLiveLobbyByCode :one
SELECT * FROM lobbies
WHERE code = $1 AND deleted_at IS NULL;

-- name: SetLobbyOwner :exec
UPDATE lobbies SET owner_device_id = $2 WHERE id = $1;

-- name: SoftDeleteLobby :exec
UPDATE lobbies SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: SetLobbySharePolicy :exec
UPDATE lobbies SET share_policy = $2 WHERE id = $1;

-- name: SetLobbyPasswordHash :exec
UPDATE lobbies SET password_hash = $2 WHERE id = $1;

-- name: ListLiveLobbies :many
SELECT * FROM lobbies WHERE deleted_at IS NULL;
