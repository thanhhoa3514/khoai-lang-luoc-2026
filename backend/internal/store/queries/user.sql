-- name: CreateAccount :one
INSERT INTO t_user_account DEFAULT VALUES
RETURNING id, status, created_at;

-- name: GetAccountByID :one
SELECT id, apple_sub_id, google_player_id, apple_refresh_token_enc, status, merged_into_user_id, created_at, updated_at, deleted_at
FROM t_user_account
WHERE id = $1;

-- name: GetAccountByAppleSub :one
SELECT id, apple_sub_id, status, merged_into_user_id, created_at
FROM t_user_account
WHERE apple_sub_id = $1;

-- name: LinkAppleAccount :exec
UPDATE t_user_account
SET apple_sub_id = $2,
    apple_refresh_token_enc = COALESCE($3, apple_refresh_token_enc)
WHERE id = $1;

-- name: UpdateAppleRefreshToken :exec
UPDATE t_user_account
SET apple_refresh_token_enc = $2
WHERE id = $1;

-- name: SetAccountStatus :exec
UPDATE t_user_account
SET status = $2,
    deleted_at = CASE WHEN $2 = 'deleted' THEN now() ELSE deleted_at END
WHERE id = $1;

-- name: MarkAccountMerged :exec
UPDATE t_user_account
SET status = 'merged',
    merged_into_user_id = $2
WHERE id = $1;

-- name: DeleteAccount :exec
DELETE FROM t_user_account
WHERE id = $1;

-- name: CreateProgress :exec
INSERT INTO t_user_progress (user_id) VALUES ($1)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetProgress :one
SELECT user_id, highest_level, levels_completed, current_streak, max_streak,
       last_daily_date, freeze_week_key, hint_free_day, hint_free_used,
       interstitial_last_at, sync_version, last_active_at, updated_at
FROM t_user_progress
WHERE user_id = $1;

-- name: LockProgress :one
SELECT user_id, highest_level, levels_completed, current_streak, max_streak,
       last_daily_date, freeze_week_key, hint_free_day, hint_free_used,
       interstitial_last_at, sync_version, last_active_at, updated_at
FROM t_user_progress
WHERE user_id = $1
FOR UPDATE;

-- name: UpdateProgressSync :one
UPDATE t_user_progress
SET highest_level        = GREATEST(highest_level, @highest_level::int),
    levels_completed     = GREATEST(levels_completed, @levels_completed::int),
    hint_free_day        = COALESCE(@hint_free_day, hint_free_day),
    hint_free_used       = CASE
                             WHEN @hint_free_day::date IS NULL THEN hint_free_used
                             WHEN hint_free_day IS NULL OR @hint_free_day::date > hint_free_day THEN @hint_free_used::smallint
                             WHEN @hint_free_day::date = hint_free_day THEN GREATEST(hint_free_used, @hint_free_used::smallint)
                             ELSE hint_free_used
                           END,
    interstitial_last_at = CASE
                             WHEN @interstitial_last_at::timestamptz IS NULL THEN interstitial_last_at
                             WHEN interstitial_last_at IS NULL THEN @interstitial_last_at::timestamptz
                             ELSE GREATEST(interstitial_last_at, @interstitial_last_at::timestamptz)
                           END,
    sync_version         = sync_version + 1,
    last_active_at       = now(),
    updated_at           = now()
WHERE user_id = @user_id AND sync_version = @expected_sync_version
RETURNING user_id, highest_level, levels_completed, current_streak, max_streak,
          last_daily_date, freeze_week_key, hint_free_day, hint_free_used,
          interstitial_last_at, sync_version, last_active_at, updated_at;

-- name: UpdateProgressStreak :exec
UPDATE t_user_progress
SET current_streak  = @current_streak,
    max_streak      = GREATEST(max_streak, @max_streak::int, @current_streak::int),
    last_daily_date = @last_daily_date,
    freeze_week_key = @freeze_week_key,
    updated_at      = now()
WHERE user_id = @user_id;

-- name: MergeProgress :exec
UPDATE t_user_progress
SET highest_level    = GREATEST(highest_level, @highest_level::int),
    levels_completed = GREATEST(levels_completed, @levels_completed::int),
    max_streak       = GREATEST(max_streak, @max_streak::int),
    sync_version     = sync_version + 1,
    updated_at       = now()
WHERE user_id = @user_id;

-- name: GetDeviceByHash :one
SELECT id, user_id, device_hash, platform, app_version, app_build, os_version,
       country_code, locale, timezone, push_token, push_enabled,
       attest_key_id, attest_sign_count, attest_public_key, last_streak_push_date,
       last_seen_at, revoked_at, created_at
FROM t_user_device
WHERE device_hash = $1;

-- name: GetDeviceByID :one
SELECT id, user_id, device_hash, platform, app_version, app_build, os_version,
       country_code, locale, timezone, push_token, push_enabled,
       attest_key_id, attest_sign_count, attest_public_key, last_streak_push_date,
       last_seen_at, revoked_at, created_at
FROM t_user_device
WHERE id = $1;

-- name: ListUserDevices :many
SELECT id, user_id, platform, app_version, app_build, os_version,
       country_code, locale, timezone, push_enabled, last_seen_at, revoked_at, created_at
FROM t_user_device
WHERE user_id = $1
ORDER BY created_at;

-- name: CreateDevice :one
INSERT INTO t_user_device (
  user_id, device_hash, platform, app_version, app_build, os_version,
  country_code, locale, timezone, attest_key_id, attest_public_key
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
)
RETURNING id, user_id, device_hash, platform, app_version, app_build, os_version,
          country_code, locale, timezone, push_token, push_enabled,
          attest_key_id, attest_sign_count, attest_public_key, last_streak_push_date,
          last_seen_at, revoked_at, created_at;

-- name: TouchDeviceAuth :exec
UPDATE t_user_device
SET app_version       = $2,
    app_build         = $3,
    os_version        = COALESCE($4, os_version),
    country_code      = COALESCE($5, country_code),
    locale            = COALESCE($6, locale),
    timezone          = COALESCE($7, timezone),
    attest_key_id     = COALESCE($8, attest_key_id),
    attest_public_key = COALESCE($9, attest_public_key),
    last_seen_at      = now(),
    revoked_at        = NULL
WHERE id = $1;

-- name: ClearPushTokenFromOtherDevices :exec
UPDATE t_user_device
SET push_token = NULL, push_enabled = false
WHERE push_token = $1 AND id <> $2 AND revoked_at IS NULL;

-- name: UpdateDeviceSettings :one
UPDATE t_user_device
SET push_token   = COALESCE(sqlc.narg('push_token'), push_token),
    push_enabled = COALESCE(sqlc.narg('push_enabled'), push_enabled),
    timezone     = COALESCE(sqlc.narg('timezone'), timezone),
    app_version  = COALESCE(sqlc.narg('app_version'), app_version),
    app_build    = COALESCE(sqlc.narg('app_build'), app_build),
    os_version   = COALESCE(sqlc.narg('os_version'), os_version),
    country_code = COALESCE(sqlc.narg('country_code'), country_code),
    locale       = COALESCE(sqlc.narg('locale'), locale),
    last_seen_at = now()
WHERE id = @device_id AND user_id = @user_id
RETURNING id, user_id, platform, app_version, app_build, os_version,
          country_code, locale, timezone, push_enabled, last_seen_at;

-- name: DisableDevicePush :exec
UPDATE t_user_device
SET push_token = NULL, push_enabled = false
WHERE id = $1;

-- name: MarkDeviceStreakPushed :exec
UPDATE t_user_device
SET last_streak_push_date = $2
WHERE id = $1;

-- name: ReassignDeviceUser :exec
UPDATE t_user_device
SET user_id = $2
WHERE id = $1;

-- name: ReassignAllUserDevices :exec
UPDATE t_user_device
SET user_id = $2
WHERE user_id = $1;

-- name: ListStreakPushCandidates :many
SELECT d.id AS device_id, d.user_id, d.push_token, d.timezone, d.locale,
       d.last_streak_push_date, d.last_seen_at,
       p.current_streak, p.last_daily_date, p.freeze_week_key, p.last_active_at
FROM t_user_device d
JOIN t_user_account a ON a.id = d.user_id AND a.status = 'active'
JOIN t_user_progress p ON p.user_id = d.user_id
WHERE d.push_enabled = true
  AND d.push_token IS NOT NULL
  AND d.revoked_at IS NULL
  AND d.timezone IS NOT NULL
  AND p.last_daily_date IS NOT NULL
ORDER BY d.id
LIMIT $1;

-- name: CreateSession :one
INSERT INTO t_user_session (
  user_id, device_id, family_id, refresh_token_hash, expires_at
) VALUES (
  $1, $2, $3, $4, $5
)
RETURNING id, user_id, device_id, family_id, expires_at, created_at;

-- name: LockSessionByTokenHash :one
SELECT id, user_id, device_id, family_id, refresh_token_hash, expires_at, rotated_at, revoked_at, created_at
FROM t_user_session
WHERE refresh_token_hash = $1
FOR UPDATE;

-- name: MarkSessionRotated :exec
UPDATE t_user_session
SET rotated_at = now()
WHERE id = $1;

-- name: RevokeSessionFamily :exec
UPDATE t_user_session
SET revoked_at = now()
WHERE family_id = $1 AND revoked_at IS NULL;

-- name: RevokeUserSessions :exec
UPDATE t_user_session
SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: DeleteExpiredSessions :execrows
DELETE FROM t_user_session
WHERE expires_at < now() - interval '7 days';
