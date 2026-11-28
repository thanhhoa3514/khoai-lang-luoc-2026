-- name: ListActiveEntitlements :many
SELECT entitlement_key, product_id, status, auto_renew, expires_at
FROM t_billing_entitlement
WHERE user_id = $1
  AND status IN ('active', 'grace_period', 'billing_retry')
  AND (expires_at IS NULL OR expires_at > now())
ORDER BY entitlement_key;

-- name: HasActiveEntitlement :one
SELECT EXISTS (
  SELECT 1 FROM t_billing_entitlement
  WHERE user_id = $1
    AND entitlement_key = $2
    AND status IN ('active', 'grace_period', 'billing_retry')
    AND (expires_at IS NULL OR expires_at > now())
);

-- name: UpsertEntitlement :one
INSERT INTO t_billing_entitlement (
  user_id, entitlement_key, environment, product_id, original_transaction_id,
  status, auto_renew, starts_at, expires_at, last_signed_date
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
ON CONFLICT (user_id, entitlement_key, environment) DO UPDATE
SET product_id              = EXCLUDED.product_id,
    original_transaction_id = COALESCE(EXCLUDED.original_transaction_id, t_billing_entitlement.original_transaction_id),
    status                  = EXCLUDED.status,
    auto_renew              = EXCLUDED.auto_renew,
    starts_at               = LEAST(t_billing_entitlement.starts_at, EXCLUDED.starts_at),
    expires_at              = EXCLUDED.expires_at,
    last_signed_date        = EXCLUDED.last_signed_date
WHERE t_billing_entitlement.last_signed_date < EXCLUDED.last_signed_date
RETURNING id, user_id, entitlement_key, status, expires_at, last_signed_date;

-- name: UpdateEntitlementByOTID :one
UPDATE t_billing_entitlement
SET status           = $2,
    expires_at       = COALESCE($3, expires_at),
    auto_renew       = COALESCE($4, auto_renew),
    last_signed_date = $5
WHERE original_transaction_id = $1 AND last_signed_date < $5
RETURNING id, user_id, entitlement_key, status, expires_at, last_signed_date;

-- name: GetEntitlementByOTID :one
SELECT id, user_id, entitlement_key, environment, product_id, original_transaction_id,
       status, auto_renew, starts_at, expires_at, last_signed_date
FROM t_billing_entitlement
WHERE original_transaction_id = $1
ORDER BY last_signed_date DESC
LIMIT 1;

-- name: ListUserEntitlements :many
SELECT id, user_id, entitlement_key, environment, product_id, original_transaction_id,
       status, auto_renew, starts_at, expires_at, last_signed_date
FROM t_billing_entitlement
WHERE user_id = $1;

-- name: DeleteEntitlementByID :exec
DELETE FROM t_billing_entitlement WHERE id = $1;

-- name: ListExpiredActiveEntitlements :many
SELECT id, user_id, entitlement_key, environment, product_id, original_transaction_id,
       status, auto_renew, expires_at, last_signed_date
FROM t_billing_entitlement
WHERE status IN ('active', 'grace_period', 'billing_retry')
  AND expires_at IS NOT NULL
  AND expires_at < $1
ORDER BY expires_at
LIMIT $2;

-- name: MarkEntitlementExpired :exec
UPDATE t_billing_entitlement
SET status = 'expired'
WHERE id = $1 AND status IN ('active', 'grace_period', 'billing_retry');

-- name: ListActivePlusUsers :many
SELECT DISTINCT ON (e.user_id) e.user_id, e.product_id
FROM t_billing_entitlement e
JOIN t_user_account a ON a.id = e.user_id AND a.status = 'active'
WHERE e.entitlement_key = 'plus'
  AND e.status IN ('active', 'grace_period', 'billing_retry')
  AND (e.expires_at IS NULL OR e.expires_at > now())
ORDER BY e.user_id, e.last_signed_date DESC;

-- name: InsertBillingTransaction :one
INSERT INTO t_billing_transaction (
  user_id, environment, store, kind, transaction_id, original_transaction_id,
  product_id, product_type, quantity, price_milli, currency, storefront,
  grants, purchased_at, revocation_reason, source, signed_payload
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17
)
ON CONFLICT (environment, transaction_id, kind) DO NOTHING
RETURNING id;

-- name: GetPurchaseTransaction :one
SELECT id, user_id, environment, transaction_id, original_transaction_id,
       product_id, product_type, quantity, grants, purchased_at
FROM t_billing_transaction
WHERE environment = $1 AND transaction_id = $2 AND kind IN ('purchase', 'renewal')
ORDER BY created_at DESC
LIMIT 1;

-- name: HasOtherPurchaseOfProduct :one
SELECT EXISTS (
  SELECT 1 FROM t_billing_transaction
  WHERE user_id = $1
    AND product_id = $2
    AND kind = 'purchase'
    AND NOT (environment = $3 AND transaction_id = $4)
);

-- name: FindUserByOTID :one
SELECT user_id
FROM t_billing_transaction
WHERE original_transaction_id = $1 AND user_id IS NOT NULL
ORDER BY created_at DESC
LIMIT 1;

-- name: ListUserTransactionsSummary :many
SELECT id, environment, kind, product_id, product_type, quantity, price_milli, currency, purchased_at
FROM t_billing_transaction
WHERE user_id = $1
ORDER BY purchased_at DESC
LIMIT 500;

-- name: InsertWebhookEvent :one
INSERT INTO t_billing_webhook_event (
  notification_uuid, environment, notification_type, subtype,
  original_transaction_id, transaction_id, signed_date, payload
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8
)
ON CONFLICT (notification_uuid) DO NOTHING
RETURNING notification_uuid;

-- name: GetWebhookEvent :one
SELECT notification_uuid, environment, notification_type, subtype,
       original_transaction_id, transaction_id, signed_date, payload,
       status, attempts, last_error, received_at, processed_at
FROM t_billing_webhook_event
WHERE notification_uuid = $1;

-- name: LockWebhookEvent :one
SELECT notification_uuid, environment, notification_type, subtype,
       original_transaction_id, transaction_id, signed_date, payload,
       status, attempts, last_error, received_at, processed_at
FROM t_billing_webhook_event
WHERE notification_uuid = $1
FOR UPDATE;

-- name: MarkWebhookProcessed :exec
UPDATE t_billing_webhook_event
SET status = $2,
    attempts = attempts + 1,
    last_error = NULL,
    processed_at = now()
WHERE notification_uuid = $1;

-- name: MarkWebhookFailed :exec
UPDATE t_billing_webhook_event
SET status = 'failed',
    attempts = attempts + 1,
    last_error = $2
WHERE notification_uuid = $1;

-- name: ResetWebhookForReplay :one
UPDATE t_billing_webhook_event
SET status = 'received',
    last_error = NULL,
    processed_at = NULL
WHERE notification_uuid = $1
RETURNING notification_uuid, status;

-- name: DeleteOldWebhookEvents :execrows
DELETE FROM t_billing_webhook_event
WHERE received_at < now() - interval '90 days'
  AND status IN ('processed', 'skipped');
