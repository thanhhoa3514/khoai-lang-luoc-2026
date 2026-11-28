-- +goose Up
-- Lưu khóa công khai App Attest (xác thực assertion sau này) và ngày bắn push nhắc streak gần nhất (tránh lặp trong 19h).
ALTER TABLE t_user_device
  ADD COLUMN attest_public_key bytea,
  ADD COLUMN last_streak_push_date date;

-- +goose Down
ALTER TABLE t_user_device
  DROP COLUMN IF EXISTS last_streak_push_date,
  DROP COLUMN IF EXISTS attest_public_key;
