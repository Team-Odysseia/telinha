-- name: AddEgress :one
INSERT INTO usage_periods (period_start, egress_bytes)
VALUES ($1, $2)
ON CONFLICT (period_start) DO UPDATE SET egress_bytes = usage_periods.egress_bytes + EXCLUDED.egress_bytes
RETURNING egress_bytes;

-- name: GetUsagePeriod :one
SELECT period_start, egress_bytes, locked, override FROM usage_periods WHERE period_start = $1;

-- name: SetUsageLock :exec
INSERT INTO usage_periods (period_start, locked, override, locked_at)
VALUES ($1, $2, $3, CASE WHEN $2 THEN now() END)
ON CONFLICT (period_start) DO UPDATE SET
    locked = EXCLUDED.locked,
    override = EXCLUDED.override,
    locked_at = EXCLUDED.locked_at;

-- name: GetSetting :one
SELECT value FROM settings WHERE key = $1;

-- name: PutSetting :exec
INSERT INTO settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();
