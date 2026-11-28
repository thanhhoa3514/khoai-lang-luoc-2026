-- name: ListActiveConfigs :many
SELECT id, config_key, kind, payload, rules, variants, salt, is_active, version, updated_by, updated_at
FROM t_config_dynamic
WHERE is_active = true
ORDER BY config_key;

-- name: ListAllConfigs :many
SELECT id, config_key, kind, payload, rules, variants, salt, is_active, version, updated_by, created_at, updated_at
FROM t_config_dynamic
ORDER BY config_key;

-- name: GetConfigByKey :one
SELECT id, config_key, kind, payload, rules, variants, salt, is_active, version, updated_by, created_at, updated_at
FROM t_config_dynamic
WHERE config_key = $1;

-- name: SetAuditContext :exec
SELECT set_config('app.actor', @actor::text, true), set_config('app.reason', @reason::text, true);

-- name: UpsertConfig :one
INSERT INTO t_config_dynamic (
  config_key, kind, payload, rules, variants, salt, is_active, updated_by
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8
)
ON CONFLICT (config_key) DO UPDATE
SET kind       = EXCLUDED.kind,
    payload    = EXCLUDED.payload,
    rules      = EXCLUDED.rules,
    variants   = EXCLUDED.variants,
    salt       = EXCLUDED.salt,
    is_active  = EXCLUDED.is_active,
    updated_by = EXCLUDED.updated_by
RETURNING id, config_key, kind, payload, rules, variants, salt, is_active, version, updated_by, updated_at;

-- name: DeleteConfigByKey :execrows
DELETE FROM t_config_dynamic WHERE config_key = $1;

-- name: ListConfigAuditLog :many
SELECT id, config_id, config_key, action, changed_by, old_row, new_row, reason, changed_at
FROM t_config_audit_log
WHERE config_key = $1
ORDER BY changed_at DESC, id DESC
LIMIT $2;

-- name: GetConfigAuditEntry :one
SELECT id, config_id, config_key, action, changed_by, old_row, new_row, reason, changed_at
FROM t_config_audit_log
WHERE id = $1 AND config_key = $2;

-- name: ListPublishedPacks :many
SELECT id, pack_key, version, level_from, level_to, r2_key, sha256, size_bytes,
       generator_version, min_app_build, is_published, published_at, created_by, notes, created_at
FROM t_puzzle_pack_manifest
WHERE is_published = true
ORDER BY level_from, pack_key;

-- name: ListAllPacks :many
SELECT id, pack_key, version, level_from, level_to, r2_key, sha256, size_bytes,
       generator_version, min_app_build, is_published, published_at, created_by, notes, created_at
FROM t_puzzle_pack_manifest
ORDER BY pack_key, version DESC;

-- name: CreatePackManifest :one
INSERT INTO t_puzzle_pack_manifest (
  pack_key, version, level_from, level_to, r2_key, sha256, size_bytes,
  generator_version, min_app_build, is_published, created_by, notes
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, false, $10, $11
)
RETURNING id, pack_key, version, level_from, level_to, r2_key, sha256, size_bytes,
          generator_version, min_app_build, is_published, published_at, created_by, notes, created_at;

-- name: UnpublishPackKey :exec
UPDATE t_puzzle_pack_manifest
SET is_published = false
WHERE pack_key = $1 AND is_published = true;

-- name: PublishPackVersion :one
UPDATE t_puzzle_pack_manifest
SET is_published = true, published_at = now()
WHERE pack_key = $1 AND version = $2
RETURNING id, pack_key, version, level_from, level_to, r2_key, sha256, size_bytes,
          generator_version, min_app_build, is_published, published_at, created_by, notes, created_at;
