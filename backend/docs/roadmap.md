# Backend: đã có và việc tiếp theo

## Đã có
- Binary: `serve --role=api|worker|all`, `migrate up|down|status` (goose + river), `healthcheck`.
- Hạ tầng: pgxpool (timeout session), Redis (fail-open, pub/sub `inv:*`, RAM `SnapshotCache` 60s), GCRA rate limit (`rl:ip:*`, `rl:u:*`), slog JSON, middleware (request id, recover, log, metrics, timeout), `:9090` metrics + pprof, graceful shutdown.
- `auth`: `GET /v1/auth/challenge`, `POST /v1/auth/anonymous` (App Attest), JWT 15 phút + `POST /v1/auth/refresh` (xoay vòng `family_id`, phát hiện reuse thu hồi cả family + `revoked:{uid}`), `POST /v1/auth/apple` (Sign in with Apple + kích hoạt gộp tài khoản), auth middleware fail-open.
- `inventory.ApplyOps`: ledger offline, clamp-and-forgive, có test 50 goroutine.
- `daily`: `Compute` / `Live` (streak + freeze tuần ISO), RAM cache đề Daily (`<= utc_date + 1`), `GET /v1/daily/{date}` (kho đề cũ: 2 ngày gần nhất miễn phí theo `daily.archive_free_days`, cũ hơn cần `plus`), `GET /v1/daily/{date}/stats` (ZSET `dstat:{date}`, fail-open).
- `syncsvc`: `POST /v1/sync` (1 transaction đúng thứ tự khóa `wallet → ledger → progress → daily_record`, optimistic lock `sync_version`, kiểm tra quà theo level `levels.rewards` + `UUIDv5(user_id, "level_reward:L<n>")` + mở cosmetic L50, tự cấp quà mốc streak `daily.streak_milestones` vào `t_inventory_cosmetic`, tự cấp quà tuần khi ≥ 5 Daily `streak_eligible` trong tuần ISO bằng `UUIDv5(user_id, "daily_week:YYYYWW")` / `level_ref = 'WYYYYWW'`, bỏ qua `hint_free_used` với Plus, Redis idempotency nhanh fail-open, `ZADD dstat:{date}` sau commit).
- `bootstrap`: `GET /v1/bootstrap` (truy vấn song song qua `errgroup`, cache `ent:{uid}` 10 phút fail-open, config + ETag + A/B, manifest pack, daily hôm nay/ngày mai từ RAM).
- `billing`: `POST /v1/billing/verify` + `POST /webhooks/appstore` (xác thực JWS ES256 + chuỗi chứng chỉ `x5c` bằng stdlib `crypto/x509`), danh mục mặc định khớp `design/02-item-economy.md` (`toolkit` 25/10/10/5, `starter` 15/3/3/1 mua 1 lần/tài khoản — lần 2 cấp thay bằng `hints.10` + log cảnh báo, `plus` +5 `smart_pencil` + 5 `check_mistakes`/tháng; cảnh báo khi `billing.catalog` sai JSON), worker xử lý webhook + hoàn tiền thu hồi đúng snapshot `grants` + job đối chiếu entitlement quá hạn + job cấp quà tháng `plus_monthly_grant` dùng chung `UUIDv5(user_id, "sub_grant:YYYYMM[:<item>]")`.
- `user` & `push`: `PUT /v1/device`, `DELETE /v1/account` (+ job revoke Apple & xóa/ẩn danh billing), `GET /v1/account/export` (GDPR), job gộp tài khoản idempotent, APNs nhắc giữ streak vào 19h giờ địa phương (nhóm câu `streak_at_risk` khi streak ≥ 3, xoay vòng theo nhân vật từ `push.copy`, giảm tần suất khi bị lờ theo `push.ignore_backoff`).
- `legal`: `GET /privacy`, `GET /terms`, `GET /support` (HTML tĩnh nhúng qua `embed`, công khai có rate limit nhẹ, `Cache-Control: public, max-age=3600`).
- `admin`: `/admin/*` (token riêng `ADMIN_TOKEN`), CRUD config + audit trigger + rollback + `inv:config`, publish/rollback pack 2 bước + `inv:pack`, nạp lô đề Daily (chặn T4 & lưới > 4×4) + `inv:daily`, replay webhook, ban user, adjust wallet.
- Jobs nền (`internal/jobs`): `cleanup`, `billing_webhook`, `account_delete`, `account_merge`, `streak_reminder` (15m), `daily_supply_check` (24h), `daily_stats_rebuild` (1h), `entitlement_reconcile` (24h), `plus_monthly_grant` (24h).
- Migrations: `00001_init.sql`, `00002_device_attest_and_push.sql`. Biến môi trường mẫu: `../deploy/.env.app.example`.

## Việc tiếp theo (vận hành / tích hợp)
1. Nạp Apple Root CA G3 thật (`APPLE_ROOT_CA_PEM`) và khóa `.p8` (Sign in with Apple, APNs) ở staging/production.
2. Nạp cấu hình `levels.rewards`, `billing.catalog`, `levels.curve` và dữ liệu đề Daily 365 ngày qua `/admin/*`.
3. Thiết lập GitHub Actions CI chạy `make check` và build image distroless.
