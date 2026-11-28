# Kiến trúc Backend — Good Neighbors (bản phác thảo v0.1)

*28/11/2026 · Go · PostgreSQL 19 · Redis · sqlc + pgx v5 · Thiết kế DB: [db/db-design.md](db/db-design.md)*

## 1. Tổng quan

Backend là **modular monolith**: một binary Go, chạy theo hai vai trò.
- `--role=api`: phục vụ HTTP, không giữ trạng thái, nhân bản ngang được.
- `--role=worker`: chạy job nền.

Với lượng người chơi giai đoạn soft launch, tách microservice chỉ làm tăng chi phí vận hành mà không có lợi gì.

```mermaid
flowchart LR
  iOS[iOS client<br/>SwiftUI + PuzzleCore] -->|HTTPS| CF[Cloudflare<br/>WAF · DDoS · TLS]
  iOS -->|tải gói level| R2[(Cloudflare R2 + CDN<br/>level packs JSON)]
  iOS -.->|SDK trực tiếp| ADS[AppLovin MAX<br/>Analytics · Attribution]
  CF --> API1[Go API #1]
  CF --> API2[Go API #N]
  API1 & API2 --> RDS[(Redis<br/>rate limit · cache · pub/sub)]
  API1 & API2 --> PG[(PostgreSQL 19<br/>nguồn sự thật)]
  APPLE[Apple<br/>App Store Server Notifications V2] -->|webhook| CF
  WK[Go Worker<br/>river jobs] --> PG
  WK --> RDS
  WK --> APNS[APNs push]
  WK --> ASAPI[App Store Server API<br/>Sign in with Apple revoke]
  WK -->|publish pack| R2
```

**Hai tầng phòng thủ.** Tầng ngoài cùng là **Cloudflare**, lo WAF, chặn bot và DDoS, không tốn gì cho Go. **Redis** là tầng phòng thủ đầu tiên *bên trong* hệ thống, gồm rate limit, cache và chống trùng nhanh. Postgres luôn là nguồn sự thật.

## 2. Redis làm gì và không làm gì

| Việc | Key | TTL | Khi Redis chết |
|---|---|---|---|
| Rate limit (GCRA, `go-redis/redis_rate`) theo IP và theo user + route | `rl:ip:{ip}`, `rl:u:{uid}:{route}` | theo cửa sổ | **Fail-open**: cho request đi qua, ghi metric |
| Chống trùng nhanh cho `/v1/sync`, `/v1/billing/verify` | `idem:{uid}:{request_id}` → response | 24h | Bỏ qua. UNIQUE trong Postgres vẫn chặn trùng |
| Cache quyền lợi (entitlement) cho bootstrap | `ent:{uid}` | 10 phút | Đọc thẳng Postgres (partial index) |
| Phát tín hiệu xóa cache RAM: config, pack manifest, daily | kênh `inv:config`, `inv:pack`, `inv:daily` | n/a | Cache RAM tự hết hạn sau 60 giây |
| Thống kê Daily "nhanh hơn X%" | ZSET `dstat:{date}` (score = solve_ms) | 3 ngày | Ẩn chỉ số; job dựng lại từ `t_puzzle_daily_record` |
| Thu hồi access token ngay (ban, xóa tài khoản) | `revoked:{uid}` | 15 phút (= tuổi JWT) | Token tự hết hạn sau ≤ 15 phút |

**Không dùng Redis cho:** số dư vật phẩm, billing, streak, tiến độ. Redis sập thì người chơi **vẫn mua được và vẫn đồng bộ được**.

**Quy tắc cache:**
- Xóa key `ent:{uid}` **sau khi** transaction xử lý webhook hoặc verify đã commit. Không dùng kiểu cập nhật cache trước rồi mới ghi DB.
- Mọi key đều có TTL, Redis đặt `maxmemory-policy volatile-lru`.
- Pub/sub `inv:pack` giải quyết vấn đề "rollback gói level trong 1 giây" đã nêu trong thiết kế DB: admin rollback xong thì publish, mọi instance nạp lại manifest ngay.

Không cần thêm Redis Streams hay distributed lock. Hàng đợi job dùng **river** (chạy trên Postgres): enqueue được trong cùng transaction với dữ liệu, nên không có trường hợp ghi DB xong mà mất job.

## 3. Cấu trúc thư mục

Khung đã dựng ở `backend/` (module `github.com/goodneighbors/backend`, tên tạm), quy ước code trong [backend/AGENTS.md](backend/AGENTS.md).

```
backend/
├── cmd/server/main.go            # flag --role=api|worker|all
├── internal/
│   ├── app/                      # wiring, khởi tạo dependency, graceful shutdown
│   ├── platform/                 # pgxpool, redis, slog, otel, middleware, httpx
│   ├── auth/                     # App Attest, JWT, refresh rotation, Sign in with Apple
│   ├── user/                     # account, device, merge, deletion
│   ├── progress/                 # sync tiến độ
│   ├── inventory/                # wallet + ledger, áp dụng op offline
│   ├── billing/                  # verify JWS, webhook, entitlement
│   ├── daily/                    # phục vụ đề, nhận kết quả, tính streak (hàm thuần)
│   ├── puzzlepack/               # manifest, publish/rollback
│   ├── remoteconfig/             # đánh giá rules, chia nhóm A/B
│   ├── push/                     # APNs, lịch nhắc streak theo timezone
│   ├── jobs/                     # các river worker
│   └── store/
│       ├── queries/*.sql         # sqlc input
│       └── dbgen/                # sqlc output (không sửa tay)
├── migrations/                   # goose: 00001_init.sql ... (sqlc đọc trực tiếp)
├── sqlc.yaml · .golangci.yml · Makefile · Dockerfile
```

Mỗi module có `handler.go` (HTTP), `service.go` (nghiệp vụ, nhận `pgx.Tx` khi cần transaction) và `*_test.go`. Router dùng `net/http.ServeMux` của thư viện chuẩn (đã hỗ trợ method và path pattern), không cần framework.

## 4. API

| Method · Path | Mô tả |
|---|---|
| `GET /v1/auth/challenge` | Sinh challenge App Attest ký HMAC không trạng thái (sống 5 phút) |
| `POST /v1/auth/anonymous` | Lần mở app đầu: attestation App Attest → tạo account, device, session; tạo sẵn các dòng wallet |
| `POST /v1/auth/refresh` | Xoay vòng refresh token (dùng lại token cũ ⇒ thu hồi cả family + `revoked:{uid}`) |
| `POST /v1/auth/apple` | Liên kết Sign in with Apple; nếu `apple_sub` đã thuộc tài khoản khác ⇒ gộp (mục 8) |
| `DELETE /v1/account` | Đánh dấu `pending_deletion` → job xóa và revoke token Apple |
| `GET /v1/account/export` | Xuất dữ liệu cá nhân GDPR (EU) |
| `GET /v1/bootstrap` | progress + wallet + entitlement + cosmetic + config (ETag) + manifest + đề Daily hôm nay/ngày mai |
| `POST /v1/sync` | **Một endpoint cho mọi thứ offline**: tiến độ, lô op vật phẩm, lô kết quả Daily |
| `GET /v1/daily/{date}` | Lấy đề Daily cũ từ RAM cache: 2 ngày gần nhất miễn phí (`daily.archive_free_days`), cũ hơn yêu cầu `plus` |
| `GET /v1/daily/{date}/stats` | Percentile từ ZSET Redis |
| `POST /v1/billing/verify` | Client gửi JWS transaction của StoreKit 2 |
| `POST /webhooks/appstore` | App Store Server Notifications V2 |
| `PUT /v1/device` | push token, timezone, app_build |
| `GET /privacy`, `/terms`, `/support` | 3 trang HTML tĩnh nhúng sẵn bằng `embed` (công khai, `Cache-Control: public, max-age=3600`) |
| `/admin/*` | config (+ audit/rollback), publish/rollback pack, nạp daily, replay webhook, ban/adjust. Dùng `ADMIN_TOKEN` riêng, không chung auth với người chơi |

## 5. Các luồng chính

### 5.1 Đồng bộ offline (`POST /v1/sync`)
Client giữ một hàng đợi op cục bộ. Mỗi op có `request_id` (UUIDv7) và `client_created_at`. Khi có mạng, client gửi cả lô. Server xử lý trong **một transaction**:
1. **Vật phẩm:** khóa các dòng wallet bằng `ORDER BY item_type FOR UPDATE`. Với từng op: insert ledger `ON CONFLICT DO NOTHING`, rồi tính `new = max(balance + delta, 0)`. Thiếu số dư thì **tha thứ** (`delta_applied = 0`), không trả lỗi.
2. **Tiến độ:** `highest_level = GREATEST(...)`, kèm optimistic lock bằng `sync_version`.
3. **Daily:** insert record (có `streak_eligible`), tính lại streak từ lịch sử, cập nhật cache trong progress, `ZADD dstat:{date}` (làm sau commit, lỗi thì bỏ qua).
4. Trả về **trạng thái chuẩn** (số dư, streak, highest_level). Streak trả về phải tính theo ngày địa phương hiện tại, không lấy thẳng giá trị cache (xem db-design mục 5). Client ghi đè trạng thái cục bộ và xóa các op đã gửi.

Thứ tự khóa trong transaction luôn cố định: **wallet (theo item_type) → ledger → progress → daily_record**. Mọi endpoint khác chạm vào các bảng này cũng phải theo đúng thứ tự đó.

### 5.2 Daily kiểu Wordle
- Đề được sinh sẵn cho 365 ngày, nằm trong RAM. API chỉ trả đề có `date ≤ utc_date + 1`.
- Client mở khóa đề theo ngày địa phương. Bootstrap tải trước đề hôm nay và ngày mai để chơi được offline.
- Điều kiện được tính streak và cách tính streak (đi xuôi, freeze tính theo tuần ISO của ngày bị lỡ) xem ở [db-design.md mục 5](db/db-design.md).

### 5.3 Mua hàng (StoreKit 2)
1. Client mua với `appAccountToken = user_id` → gửi JWS lên `/v1/billing/verify`.
2. Server verify JWS bằng thư viện chính thức của Apple (`app-store-server-library-go`: kiểm chuỗi chứng chỉ, bundle id, environment).
3. Trong một transaction: insert `t_billing_transaction ON CONFLICT DO NOTHING`. Chỉ khi chèn được dòng mới mới cộng ledger và wallet, hoặc upsert entitlement.
4. Sau commit: `DEL ent:{uid}`.

### 5.4 Webhook Apple
1. Verify chữ ký → `INSERT t_billing_webhook_event ON CONFLICT DO NOTHING`, kèm `river.InsertTx` trong **cùng transaction** → trả 200 ngay, mục tiêu dưới 200ms.
2. Worker xử lý: bỏ bản tin cũ (`signed_date ≤ last_signed_date` ⇒ `skipped`), cập nhật entitlement, ghi transaction refund/renewal, rồi `DEL ent:{uid}`.
3. Lỗi thì river tự retry với backoff. Replay thủ công bằng cách đặt lại status rồi enqueue.

### 5.5 Job nền (river periodic jobs, mỗi job chỉ chạy một bản)
| Job | Lịch |
|---|---|
| Xử lý webhook | theo sự kiện |
| Nhắc giữ streak qua APNs: chọn thiết bị theo `timezone` đang là 19h, đã chơi hôm qua nhưng chưa chơi hôm nay | mỗi 15 phút |
| Xóa tài khoản: revoke token Apple, xóa dữ liệu, ẩn danh billing | theo sự kiện |
| Gộp tài khoản | theo sự kiện |
| Dọn webhook > 90 ngày, session hết hạn | hằng ngày |
| Kiểm tra còn đủ đề Daily cho ≥ 30 ngày tới, thiếu thì cảnh báo | hằng ngày |
| Dựng lại ZSET thống kê Daily nếu thiếu | hằng giờ |
| Quét entitlement quá hạn mà chưa nhận webhook EXPIRED (đối chiếu App Store Server API) | hằng ngày |

## 6. Postgres, sqlc và kiểm soát đồng thời

### 6.1 Cấu hình pool (pgx v5)
```go
cfg.ConnConfig.RuntimeParams["statement_timeout"] = "3000"                     // ms
cfg.ConnConfig.RuntimeParams["lock_timeout"] = "1000"                          // chờ khóa quá 1s thì lỗi, không treo
cfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "10000"
cfg.MaxConns = 20
```
Ngoài ra, `http.Server` cần đặt `ReadHeaderTimeout`, và mỗi handler cần `context.WithTimeout` khoảng 5 giây truyền xuống mọi lệnh gọi DB và Redis.

### 6.2 Về `-race` và deadlock (cần đính chính)
`go test -race` chỉ phát hiện **data race** (hai goroutine cùng đọc/ghi một biến mà không đồng bộ). Nó **không** phát hiện deadlock. Vẫn nên chạy `-race` cho mọi test, nhưng phải thêm các lớp sau:

| Loại lỗi | Công cụ |
|---|---|
| Data race | `go test -race` |
| Goroutine bị treo hoặc rò rỉ | `go.uber.org/goleak` trong `TestMain`; `go test -timeout 5m` (khi treo sẽ in toàn bộ stack goroutine) |
| Treo khi chạy thật | `context` có deadline ở mọi lệnh gọi chặn; endpoint `/debug/pprof/goroutine` (chỉ mở nội bộ) |
| Deadlock trong Postgres | Thứ tự khóa cố định (mục 5.1), `lock_timeout`, transaction ngắn, retry khi gặp SQLSTATE `40P01` / `55P03` |
| Deadlock trong Go | Không giữ mutex khi gọi I/O; ưu tiên truyền dữ liệu qua channel/context thay vì khóa lồng nhau |

### 6.3 sqlc.yaml
```yaml
version: "2"
sql:
  - engine: postgresql
    schema: migrations          # sqlc tự bỏ qua phần "-- +goose Down"
    queries: internal/store/queries
    gen:
      go:
        package: dbgen
        out: internal/store/dbgen
        sql_package: pgx/v5
        emit_interface: true          # dễ mock Querier trong unit test
        emit_empty_slices: true
        overrides:
          - db_type: uuid
            go_type: github.com/google/uuid.UUID
          - db_type: uuid
            nullable: true
            go_type: {import: github.com/google/uuid, type: NullUUID}
```
> ⚠️ sqlc phân tích SQL bằng parser riêng (libpg_query), thường đi sau phiên bản Postgres mới nhất. Schema hiện tại **không dùng cú pháp nào chỉ có ở PG 19**. `uuidv7()` có từ PG 18 và về mặt cú pháp chỉ là một lời gọi hàm, nên sqlc parse được. Trước khi dùng tính năng mới của PG 19 trong query, chạy `sqlc vet` để kiểm. CI chạy `sqlc diff` để bảo đảm code sinh ra luôn khớp với SQL.

### 6.4 .golangci.yml (golangci-lint v2)
golangci-lint không chỉ kiểm cú pháp mà là bộ phân tích tĩnh. Bộ linter đề xuất:
```yaml
version: "2"
linters:
  default: standard               # errcheck, govet, ineffassign, staticcheck, unused
  enable:
    - gosec                       # SQL/crypto/secret
    - bodyclose
    - noctx                       # gọi HTTP/DB mà không truyền context
    - rowserrcheck
    - sqlclosecheck
    - contextcheck
    - errorlint                   # dùng errors.Is/As
    - gocritic
    - revive
    - nilerr
    - exhaustive                  # switch trên enum phải đủ case
  exclusions:
    paths: [internal/store/dbgen]
formatters:
  enable: [gofumpt, goimports]
```

### 6.5 Makefile
```make
gen:      ; sqlc generate
lint:     ; golangci-lint run ./...
migrate:  ; go run ./cmd/server migrate up   # goose + river embed trong binary, không cần goose CLI
test:     ; go test -race -timeout 5m -count=1 ./...
check:    lint test ; sqlc diff && sqlc vet   # CI: không chạy gen trước, để diff bắt được code sinh chưa cập nhật
```

## 7. Hợp đồng của binary (khớp với deploy/compose.yaml)

| Mục | Giá trị |
|---|---|
| Image | distroless, binary tại `/app/server` |
| Subcommand | `serve --role=api|worker|all` · `migrate up|down|status` (goose embed) · `healthcheck` (gọi `/healthz` nội bộ, exit 0/1) |
| Cổng | HTTP `:8080` (Cloudflare Tunnel trỏ vào) · metrics và pprof `:9090` (chỉ nằm trong network monitor) |
| Env bắt buộc | `DATABASE_URL`, `REDIS_URL`; bí mật khác nằm trong `.env.app` |
| Role DB | `migrate` chạy bằng `gn_owner`; api và worker chạy bằng `gn_app` (chỉ có DML; với `t_billing_transaction` và `t_config_audit_log` thì không có UPDATE/DELETE) |
| Tắt máy | Bắt SIGTERM: ngừng nhận request, chờ request đang chạy xong (≤ 20s), river dừng job, đóng pool |

## 8. Danh sách còn thiếu (đã bổ sung hoặc cần làm)

**Đã thêm vào schema v0.2:**
- `t_user_session`: refresh token có xoay vòng.
- `t_inventory_ledger`: dùng vật phẩm offline, có idempotency.
- Khóa App Attest trên `t_user_device`.
- Trạng thái `merged` và cột `merged_into_user_id`.
- Các cột cho Daily kiểu Wordle.

**Cần làm khi code (chưa có trong thiết kế ban đầu):**
1. **App Attest / DeviceCheck:** nếu không có, ai cũng gọi được API bằng script.
2. **Gộp tài khoản:** máy B chơi ẩn danh, sau đó Sign in with Apple trùng với tài khoản A. Quy tắc đề xuất:
   - progress lấy max;
   - wallet cộng dồn và ghi ledger `admin_adjust`;
   - cosmetic lấy hợp;
   - daily record lấy hợp, trùng ngày thì giữ bản nhanh hơn;
   - tính lại streak;
   - entitlement tra theo `original_transaction_id` (vì các giao dịch cũ có `appAccountToken` = B, phải gắn lại sang A);
   - B chuyển trạng thái `merged`.
3. **Xóa tài khoản theo yêu cầu của Apple:** có nút xóa trong app, gọi Apple `/auth/revoke`, billing chỉ ẩn danh.
4. **GDPR (EU):** cho phép xuất dữ liệu cá nhân theo yêu cầu; consent quảng cáo do CMP trên client lo, server không lưu.
5. **Secrets:** khóa App Store Server API (.p8), khóa APNs, khóa ký JWT, khóa mã hóa refresh token Apple. Để trong secret manager, không để trong repo.
6. **Observability:** `log/slog` dạng JSON, có `request_id` và `user_id`; OpenTelemetry trace (HTTP → pgx → Redis); Prometheus metric. Cảnh báo tối thiểu khi: webhook lỗi > 1%, p95 bootstrap > 300ms, tỷ lệ ledger bị tha thứ tăng đột biến, đề Daily còn < 30 ngày.
7. **Sao lưu:** bật PITR, mỗi tháng tập khôi phục thử một lần.
8. **Môi trường:** tách local / staging (App Store Sandbox) / production.
9. **Kiểm thử:**
   - unit test cho các hàm thuần (streak, freeze, chia nhóm A/B, rules của config);
   - integration test bằng `testcontainers-go` với `postgres:19` và Redis;
   - test đồng thời: 50 goroutine cùng dùng một wallet; verify và webhook đến cùng lúc; replay một lô sync; Daily đến sai thứ tự;
   - tất cả chạy với `-race` và `goleak`.
10. **CI (GitHub Actions):** lint → `sqlc diff`/`vet` → goose up trên `postgres:19` → `go test -race` → build image distroless.
11. **Hosting PG 19:** bản 19 mới GA ngày 19/11/2026, nhiều dịch vụ managed (RDS, Cloud SQL, Neon, Supabase) có thể chưa hỗ trợ. Hai phương án: tự chạy PG 19 trên VPS với pgBackRest sao lưu lên R2, hoặc dùng managed PG 18 trước. Schema hiện tại chạy được trên PG 18, nên sau này nâng lên 19 không phải sửa gì.
12. **Analytics:** client gửi thẳng lên SDK analytics. Backend chỉ gửi sự kiện doanh thu đã xác thực (từ webhook) nếu cần đối soát ROAS.
