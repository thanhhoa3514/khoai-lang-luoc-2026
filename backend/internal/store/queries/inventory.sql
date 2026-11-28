-- name: EnsureWallets :exec
-- Tạo sẵn đủ dòng wallet lúc tạo tài khoản (ledger có FK tới wallet).
INSERT INTO t_inventory_wallet (user_id, item_type)
SELECT $1, unnest(@item_types::text[])
ON CONFLICT DO NOTHING;

-- name: LockWallets :many
-- Thứ tự khóa cố định: wallet theo item_type -> ledger -> progress -> daily_record.
SELECT item_type, balance FROM t_inventory_wallet
WHERE user_id = $1
ORDER BY item_type
FOR UPDATE;

-- name: ListWallets :many
SELECT item_type, balance FROM t_inventory_wallet
WHERE user_id = $1
ORDER BY item_type;

-- name: InsertLedger :one
-- Trả về 0 dòng (pgx.ErrNoRows) khi request_id đã áp dụng trước đó => replay, bỏ qua.
INSERT INTO t_inventory_ledger (
  user_id, request_id, item_type, delta, delta_applied, balance_after,
  reason, source, device_id, level_ref, ref_txn_id, client_created_at
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
ON CONFLICT (user_id, request_id) DO NOTHING
RETURNING id;

-- name: SetWalletBalance :exec
UPDATE t_inventory_wallet SET balance = $3, updated_at = now()
WHERE user_id = $1 AND item_type = $2;

-- name: EnsureDefaultCosmetic :exec
INSERT INTO t_inventory_cosmetic (user_id, cosmetic_type, cosmetic_id, is_equipped, source)
VALUES ($1, 'building_theme', 'theme_default', true, 'default')
ON CONFLICT (user_id, cosmetic_type, cosmetic_id) DO NOTHING;

-- name: ListActiveCosmetics :many
SELECT cosmetic_type, cosmetic_id, is_equipped, source, unlocked_at
FROM t_inventory_cosmetic
WHERE user_id = $1 AND revoked_at IS NULL
ORDER BY cosmetic_type, cosmetic_id;

-- name: GrantCosmetic :exec
INSERT INTO t_inventory_cosmetic (user_id, cosmetic_type, cosmetic_id, is_equipped, source, source_txn_id)
VALUES ($1, $2, $3, false, $4, $5)
ON CONFLICT (user_id, cosmetic_type, cosmetic_id) DO UPDATE
SET revoked_at = NULL,
    source = EXCLUDED.source,
    source_txn_id = COALESCE(EXCLUDED.source_txn_id, t_inventory_cosmetic.source_txn_id);

-- name: RevokeCosmeticsByTxn :many
UPDATE t_inventory_cosmetic
SET revoked_at = now(), is_equipped = false
WHERE user_id = $1 AND source_txn_id = $2 AND revoked_at IS NULL
RETURNING cosmetic_type, cosmetic_id;

-- name: EquipDefaultThemeIfNone :exec
UPDATE t_inventory_cosmetic c
SET is_equipped = true
WHERE c.user_id = $1
  AND c.cosmetic_type = 'building_theme'
  AND c.cosmetic_id = 'theme_default'
  AND NOT EXISTS (
    SELECT 1 FROM t_inventory_cosmetic c2
    WHERE c2.user_id = $1 AND c2.cosmetic_type = 'building_theme' AND c2.is_equipped = true
  );

-- name: MergeCosmetics :exec
INSERT INTO t_inventory_cosmetic (user_id, cosmetic_type, cosmetic_id, is_equipped, source, source_txn_id, unlocked_at)
SELECT @target_user_id::uuid, s.cosmetic_type, s.cosmetic_id, false, s.source, s.source_txn_id, s.unlocked_at
FROM t_inventory_cosmetic s
WHERE s.user_id = @source_user_id::uuid AND s.revoked_at IS NULL
ON CONFLICT (user_id, cosmetic_type, cosmetic_id) DO NOTHING;
