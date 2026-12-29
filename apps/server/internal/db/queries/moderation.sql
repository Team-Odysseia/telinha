-- name: GrantShare :exec
INSERT INTO lobby_share_permissions (lobby_id, device_id, granted_by)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: RevokeShare :exec
DELETE FROM lobby_share_permissions WHERE lobby_id = $1 AND device_id = $2;

-- name: ListSharePermissions :many
SELECT device_id FROM lobby_share_permissions WHERE lobby_id = $1;

-- name: BlockShare :exec
INSERT INTO lobby_share_blocks (lobby_id, device_id, blocked_by)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: UnblockShare :exec
DELETE FROM lobby_share_blocks WHERE lobby_id = $1 AND device_id = $2;

-- name: ListShareBlocks :many
SELECT device_id FROM lobby_share_blocks WHERE lobby_id = $1;

-- name: AddLobbyBan :exec
INSERT INTO lobby_bans (lobby_id, device_id, ip, banned_by)
VALUES ($1, $2, $3, $4);

-- name: IsLobbyBanned :one
SELECT EXISTS (
    SELECT 1 FROM lobby_bans WHERE lobby_id = $1 AND device_id = $2
);

-- name: AddGlobalBan :exec
INSERT INTO global_bans (device_id, ip, block_ip, reason)
VALUES ($1, $2, $3, $4);

-- name: IsGloballyBanned :one
SELECT EXISTS (
    SELECT 1 FROM global_bans WHERE device_id = $1
);

-- name: IsIPHardBlocked :one
SELECT EXISTS (
    SELECT 1 FROM global_bans WHERE block_ip AND ip = $1
);

-- name: IsIPFlagged :one
SELECT (
    EXISTS (SELECT 1 FROM global_bans g WHERE g.ip = sqlc.arg(ip))
    OR EXISTS (SELECT 1 FROM lobby_bans b WHERE b.lobby_id = sqlc.arg(lobby_id) AND b.ip = sqlc.arg(ip))
)::boolean AS flagged;

-- name: ListGlobalBans :many
SELECT g.id, g.device_id, g.ip, g.block_ip, g.reason, g.created_at, d.last_nickname
FROM global_bans g
LEFT JOIN devices d ON d.id = g.device_id
ORDER BY g.created_at DESC;

-- name: DeleteGlobalBan :execrows
DELETE FROM global_bans WHERE id = $1;
