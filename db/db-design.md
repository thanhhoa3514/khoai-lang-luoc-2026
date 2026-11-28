# Thiết kế CSDL — Good Neighbors (bản phác thảo v0.2)

*28/11/2026 · PostgreSQL 19 · Backend Go (sqlc + pgx) · Thiết kế dựa trên PRD v1.0 cộng danh sách bảng bổ sung (có nhắc tới PRD v1.1)*

DDL: [schema.sql](schema.sql). Kiểm thử nhanh: [smoke_test.sql](smoke_test.sql). Kiến trúc backend: [../backend-architecture.md](../backend-architecture.md).

**Thay đổi so với v0.1:** chuyển lên PG 19 và dùng `DEFAULT uuidv7()`; thêm `t_user_session` và `t_inventory_ledger` (dùng vật phẩm khi offline); Daily tính ngày theo kiểu Wordle; streak tính lại từ lịch sử thay vì cộng dồn; device thêm khóa App Attest; account thêm trạng thái `merged`.

> **Lưu ý phiên bản:** file PRD trong thư mục là **v1.0**. Ở bản này gói thuê bao tên "Good Neighbors+" và không có Smart Pencil hay Check Mistakes. Danh sách bảng bạn gửi lại dẫn chiếu **PRD v1.1** (có `picky_plus`, Smart Pencil, Check Mistakes). Vì vậy schema để các khóa `item_type`, `entitlement_key` và `cosmetic_type` ở dạng `text + CHECK`, đổi tên hoặc thêm loại chỉ cần một câu `ALTER ... CHECK`. Tạm đặt khóa thuê bao là `plus` (trung tính), khi chốt tên thì đổi.

## 0. Quy ước chung

| Mục | Quyết định | Lý do |
|---|---|---|
| Khóa chính | `uuid DEFAULT uuidv7()` (native từ PG 18) | UUIDv7 tăng theo thời gian nên B-tree không bị phân mảnh. Go vẫn tự sinh được bằng `uuid.NewV7()` khi cần biết id trước lúc INSERT. |
| `user_id` = `appAccountToken` | Gửi kèm mỗi lần mua StoreKit 2 | Webhook Apple trả lại token này nên luôn biết giao dịch thuộc user nào. |
| Enum | `text + CHECK` | Thêm giá trị không phải ALTER TYPE, dễ migrate. |
| Thời gian | `timestamptz`, lưu UTC | |
| Tiền | `bigint` milliunits + `char(3)` currency | Khớp trường `price` của Apple, không dùng float. |
| Xóa tài khoản | CASCADE dữ liệu chơi; **billing chỉ ẩn danh** (`SET NULL`) | Apple bắt buộc có chức năng xóa tài khoản. Sổ cái tài chính vẫn phải giữ để đối soát. |
| Analytics | **Không** nằm trong Postgres này | Sự kiện gameplay đổ sang pipeline riêng: Firebase Analytics + BigQuery (đã chốt, xem `design/07-softlaunch-analytics.md`). OLTP chỉ lưu trạng thái. |
| Level thường | Không lưu kết quả từng level | PRD chỉ cần `highest_level`. Chi tiết từng level đi analytics. |

## 1. Sơ đồ quan hệ

```mermaid
erDiagram
  t_user_account ||--o{ t_user_device : "có"
  t_user_device ||--o{ t_user_session : "refresh token"
  t_inventory_wallet ||--o{ t_inventory_ledger : "lịch sử"
  t_billing_transaction |o--o{ t_inventory_ledger : "ref_txn_id"
  t_user_account ||--|| t_user_progress : "1-1"
  t_user_account ||--o{ t_inventory_wallet : "số dư"
  t_user_account ||--o{ t_inventory_cosmetic : "mở khóa"
  t_user_account ||--o{ t_billing_entitlement : "quyền lợi"
  t_user_account |o--o{ t_billing_transaction : "SET NULL khi xóa"
  t_billing_transaction |o--o{ t_inventory_cosmetic : "nguồn"
  t_billing_webhook_event }o..o{ t_billing_transaction : "original_transaction_id (logic)"
  t_user_account ||--o{ t_puzzle_daily_record : "giải"
  t_puzzle_daily ||--o{ t_puzzle_daily_record : "ngày"
  t_config_dynamic ||..o{ t_config_audit_log : "trigger ghi"
  t_puzzle_pack_manifest {
    text pack_key
    int version
    bool is_published
  }
```

Tổng cộng **15 bảng / 5 domain**: user 4 (thêm `t_user_session`), inventory 3 (thêm `t_inventory_ledger`), billing 3, puzzle 3, config 2.

## 2. Domain user

### t_user_account (bảng lạnh)
| Cột | Kiểu | Ghi chú |
|---|---|---|
| id | uuid PK | UUIDv7 |
| apple_sub_id | text UNIQUE NULL | NULL khi chơi ẩn danh. Người chơi vào game ngay, không bắt đăng nhập. |
| google_player_id | text UNIQUE NULL | Dành cho bản Android |
| apple_refresh_token_enc | bytea NULL | Mã hóa ở Go. Khi xóa tài khoản phải gọi Apple `/auth/revoke`, nên cần lưu token. |
| status | text | `active / banned / merged / pending_deletion / deleted` |
| merged_into_user_id | uuid NULL | Máy thứ hai chơi ẩn danh rồi mới Sign in with Apple: gộp vào tài khoản cũ (xem kiến trúc, mục 7) |
| created_at, updated_at, deleted_at | timestamptz | |

### t_user_device
- `device_hash` UNIQUE: hash của IDFV kèm salt, không lưu IDFV gốc.
- `app_build integer` dùng để so sánh phiên bản, còn `app_version` dạng text chỉ để hiển thị. Lý do: so text thì "1.10" nhỏ hơn "1.9".
- `timezone`: để bắn push nhắc streak vào 19h giờ địa phương.
- `attest_key_id`, `attest_sign_count`: App Attest, chặn script giả client gọi API.
- Có partial unique trên `push_token` cho các thiết bị chưa bị thu hồi.

### t_user_session (mới)
Lưu refresh token dạng hash, có xoay vòng theo `family_id`: nếu một token cũ bị dùng lại thì thu hồi cả family. Access token là JWT sống 15 phút, không lưu DB.

### t_user_progress (bảng nóng, `fillfactor = 80`)
Gồm highest_level, levels_completed, current_streak, max_streak, last_daily_date, freeze_week_key (YYYYWW), **hint_free_day + hint_free_used** (hạn mức gợi ý bậc 1 mỗi ngày, PRD 5.4), interstitial_last_at, sync_version (optimistic lock khi đồng bộ nhiều máy), last_active_at.

> ⚠️ **Không được tạo index trên bất kỳ cột nào của bảng này ngoài PK.** fillfactor 80 chỉ có tác dụng khi Postgres làm được *HOT update*. HOT update chỉ xảy ra khi cột bị UPDATE không nằm trong index nào. Chỉ cần thêm index trên `last_active_at` là mất toàn bộ lợi ích. Job tìm người chơi bỏ game nên đọc từ `t_user_device.last_seen_at` hoặc từ warehouse.

Đồng bộ nhiều thiết bị:
```sql
UPDATE t_user_progress
SET highest_level = GREATEST(highest_level, $2), sync_version = sync_version + 1, last_active_at = now()
WHERE user_id = $1 AND sync_version = $3;   -- 0 dòng => client tải lại rồi merge
```

## 3. Domain inventory

### t_inventory_wallet: PK (user_id, item_type), `CHECK (balance >= 0)`
item_type: `hint, smart_pencil, check_mistakes, skip_level`. Hoàn tác (undo) **miễn phí, không giới hạn**, không phải vật phẩm, vì nguyên tắc "không bị phạt". Danh mục sản phẩm xem mục 9.

**Tiêu dùng** (chống bấm nhanh hai lần, không lock bảng user):
```sql
UPDATE t_inventory_wallet SET balance = balance - 1, updated_at = now()
WHERE user_id = $1 AND item_type = $2 AND balance >= 1
RETURNING balance;           -- 0 dòng => hết lượt
```

**Cộng khi mua IAP.** Đây là chỗ dễ bị cộng hai lần, vì client verify và webhook Apple có thể đến cùng lúc. Trong Go, gói cả quy trình vào **một transaction** theo thứ tự sau:
```sql
-- 1) khóa ví (nhiều loại thì sắp theo item_type)
SELECT item_type, balance FROM t_inventory_wallet WHERE user_id = $1 AND item_type = ANY($2) ORDER BY item_type FOR UPDATE;
-- 2) ghi sổ cái billing; 0 dòng trả về => giao dịch đã xử lý, dừng ở đây
INSERT INTO t_billing_transaction (...) VALUES (...)
ON CONFLICT (environment, transaction_id, kind) DO NOTHING RETURNING id;
-- 3) chỉ khi bước 2 có dòng: ghi ledger (request_id = billing id, reason 'iap_grant') và cộng ví
INSERT INTO t_inventory_ledger (...) VALUES (...);
UPDATE t_inventory_wallet SET balance = balance + $qty, updated_at = now() WHERE user_id = $1 AND item_type = $3;
```

### t_inventory_ledger (mới): dùng vật phẩm khi offline
- `UNIQUE (user_id, request_id)`. Client sinh `request_id` (UUIDv7) cho mỗi thao tác và lưu vào hàng đợi cục bộ. Khi gửi lại, thao tác đã áp dụng sẽ bị bỏ qua.
- `delta` là số người chơi yêu cầu, còn `delta_applied` là số server thực sự áp dụng. Nếu hai máy cùng dùng offline vượt số dư, server **kẹp số dư về 0 và tha thứ** (`delta_applied = 0`), không trả lỗi và không làm mất màn chơi. Cách này khớp nguyên tắc PRD "bí thì được dạy, không bị phạt". Index `ix_ledger_overdraft` dùng để soi ai lợi dụng.
- Khóa ngoại `(user_id, item_type)` trỏ tới wallet. Wallet được **tạo sẵn đủ dòng** cho mọi `item_type` khi tạo tài khoản.
- Mua IAP cũng ghi ledger (với `request_id` = id giao dịch billing), nên mọi thay đổi số dư đều truy vết được.

Luồng sync một lô thao tác (Go, trong một transaction):
```sql
-- 1) khóa các dòng ví theo THỨ TỰ CỐ ĐỊNH để không deadlock giữa 2 request cùng user
SELECT item_type, balance FROM t_inventory_wallet
 WHERE user_id = $1 AND item_type = ANY($2) ORDER BY item_type FOR UPDATE;
-- 2) với từng op (sắp theo client_created_at):
INSERT INTO t_inventory_ledger (...) VALUES (...)
ON CONFLICT (user_id, request_id) DO NOTHING RETURNING id;   -- 0 dòng => đã áp dụng, bỏ qua
--    Go tính new = max(balance + delta, 0), delta_applied = new - balance
-- 3) UPDATE t_inventory_wallet SET balance = $new ... ; trả số dư chuẩn về client
```

### t_inventory_cosmetic: PK (user_id, cosmetic_type, cosmetic_id)
- `cosmetic_type`: `building_theme / avatar_frame / complete_fx`. Thêm loại mới không cần ALTER TABLE.
- **Mỗi loại chỉ trang bị một món:** `UNIQUE (user_id, cosmetic_type) WHERE is_equipped`. Khi đổi theme, trong một transaction bỏ trang bị món cũ trước rồi mới trang bị món mới.
- `source` và `source_txn_id`: khi Apple hoàn tiền thì biết thu hồi món nào (đặt `revoked_at`).
- Catalog theme (giá, ảnh) để trong config hoặc gói asset, không tạo bảng riêng.

## 4. Domain billing

### t_billing_entitlement
UNIQUE (user_id, entitlement_key, environment). Gồm status `active / grace_period / billing_retry / expired / revoked`, `expires_at` (NULL nghĩa là vĩnh viễn, dùng cho remove_ads) và **`last_signed_date`**.

- Partial index `ix_entitlement_active ... WHERE status IN ('active','grace_period','billing_retry')` cho `/v1/bootstrap`.
- Lúc đọc vẫn phải lọc `expires_at IS NULL OR expires_at > now()`, phòng trường hợp webhook EXPIRED đến trễ.
- **Webhook đến sai thứ tự:** chỉ áp dụng bản tin khi `signed_date > last_signed_date`, còn lại đánh dấu event là `skipped`.

```sql
UPDATE t_billing_entitlement
SET status = $status, expires_at = $exp, auto_renew = $ar, last_signed_date = $signed
WHERE original_transaction_id = $otid AND last_signed_date < $signed;
```

### t_billing_transaction (sổ cái, chỉ INSERT)
- Idempotency: `UNIQUE (environment, transaction_id, kind)`. Hoàn tiền là **một dòng mới** với `kind = 'refund'` trên cùng transaction_id, không sửa dòng mua. Nhờ vậy giữ được lịch sử để tính ROAS ròng.
- `grants jsonb` là snapshot những gì đã cấp, để khi refund trừ đúng số lượng, kể cả khi bảng giá đã đổi.
- `signed_payload jsonb`: JWS đã verify, dùng để đối soát với App Store Connect.
- `environment` tách Sandbox khỏi Production, tránh để giao dịch test lẫn vào báo cáo doanh thu.
- BRIN trên `purchased_at` cho báo cáo theo ngày (rẻ, phù hợp dữ liệu append-only).
- Khi số dư hint đã dùng hết mà bị refund: không cho balance âm (đã có CHECK), ghi nhận sự việc và có thể đánh dấu user. Đây là chính sách cần bạn quyết.

### t_billing_webhook_event: PK `notification_uuid`
- Luồng xử lý: `INSERT ... ON CONFLICT DO NOTHING` → trả 200 cho Apple → worker lấy event bằng `FOR UPDATE SKIP LOCKED` → `processed` hoặc `failed` (tăng `attempts`).
- **Không partition theo tháng.** Trên bảng partition, ràng buộc UNIQUE bắt buộc chứa partition key, nên không thể đặt `UNIQUE(notification_uuid)` đơn lẻ và mất idempotency. Ở quy mô này chỉ cần một job hằng ngày:
  `DELETE FROM t_billing_webhook_event WHERE received_at < now() - interval '90 days' AND status IN ('processed','skipped');`
- Replay: đặt lại `status = 'received'` rồi để worker chạy lại từ `payload`.

## 5. Domain puzzle

### t_puzzle_pack_manifest
- UNIQUE (pack_key, version). Partial unique `(pack_key) WHERE is_published` bảo đảm mỗi gói chỉ có một bản đang phát.
- **Rollback** dùng một transaction gồm hai câu (unique index không deferrable được kiểm theo từng dòng, nên gộp thành một câu UPDATE có thể vấp lỗi trùng ở trạng thái trung gian):
  `BEGIN; UPDATE t_puzzle_pack_manifest SET is_published = false WHERE pack_key = $k AND is_published; UPDATE t_puzzle_pack_manifest SET is_published = true, published_at = now() WHERE pack_key = $k AND version = $old; COMMIT;`
  Nếu backend cache manifest 60 giây thì rollback chỉ có hiệu lực sau 60 giây. Muốn "1 giây" thì phải chủ động xóa cache (dùng `LISTEN/NOTIFY` hoặc endpoint admin), và manifest trên CDN phải đặt TTL ngắn.
- `min_app_build integer`, không dùng text.
- `generator_version` + `sha256`: biết gói nào sinh từ phiên bản PuzzleCore nào, sinh lại được tất định.

### t_puzzle_daily: PK puzzle_date
seed, generator_version, difficulty, max_technique (T1–T4), kích thước lưới, `puzzle jsonb` (đề, không kèm lời giải), `solution_hash` để server kiểm kết quả gửi lên. Khoảng 365 dòng, Go nạp hết vào RAM.

### t_puzzle_daily_record: PK (user_id, puzzle_date)
Gồm solve_ms, hints_used, mistakes, `is_archive` (chơi lại từ kho cũ thì không tính streak), `streak_eligible`, `tz_offset_min`, `client_completed_at` và `received_at`. Index `(puzzle_date, solve_ms) WHERE NOT is_archive` để hiện "nhanh hơn X% người chơi". Phần thống kê nóng có thể chuyển sang Redis, xem tài liệu kiến trúc.

**Ngày theo kiểu Wordle (đã chốt):** cả thế giới chơi cùng một đề cho cùng một *ngày lịch*. `puzzle_date` là ngày địa phương của thiết bị lúc giải xong.
- **Phục vụ đề:** chỉ trả đề có `puzzle_date ≤ utc_date + 1` (UTC+14 là múi giờ sớm nhất). Client tải trước đề hôm nay và ngày mai để chơi được offline, nhưng chỉ mở khóa khi ngày địa phương tới.
- **Nhận kết quả:** chấp nhận mọi `puzzle_date` đã tồn tại và `≤ utc_date + 1`.
- `streak_eligible = true` khi thỏa cả hai điều kiện: (a) `puzzle_date` khớp ngày địa phương suy ra từ `client_completed_at + tz_offset_min`, và (b) `received_at − client_completed_at ≤ 72 giờ` (cửa sổ cho phép nộp muộn khi offline; ngưỡng này để trong remote config).
- Không tin tuyệt đối giờ máy. Đây là game thư giãn nên chấp nhận gian lận nhỏ, và `received_at` được lưu lại để soi khi cần.

**Streak tính lại từ lịch sử (sửa lỗi của v0.1).** Cách cộng dồn `WHERE last_daily_date < $d` sẽ **bỏ sót** ngày d−1 nếu ngày d được đồng bộ trước (do offline hoặc chơi trên hai máy). Vì vậy mỗi lần nộp Daily, trong cùng transaction:
```sql
INSERT INTO t_puzzle_daily_record (...) VALUES (...) ON CONFLICT DO NOTHING;
SELECT puzzle_date FROM t_puzzle_daily_record
 WHERE user_id = $1 AND streak_eligible ORDER BY puzzle_date;   -- PK range scan, ≤ 365 dòng/năm
-- Go tính streak (hàm thuần, dễ unit test), rồi:
UPDATE t_user_progress SET current_streak=$2, max_streak=$3, last_daily_date=$4, freeze_week_key=$5 WHERE user_id=$1;
```
> `current_streak` trong progress chỉ được tính lại khi nộp Daily, nên sẽ **cũ** nếu người chơi nghỉ nhiều ngày. Khi bootstrap hoặc job push đọc streak, phải suy ra streak còn sống hay không từ `last_daily_date` so với ngày địa phương hôm nay (có tính freeze), đứt thì hiển thị 0. Không ghi lại vào DB lúc đọc, để giữ HOT update.

Quy tắc tính (đi xuôi theo ngày, tất định):
```go
// dates đã sắp tăng dần; usedFreeze theo tuần ISO của NGÀY BỊ LỠ (không phải tuần nộp bài)
for i := 1; i < len(dates); i++ {
    gap := days(dates[i]) - days(dates[i-1]) - 1
    switch {
    case gap == 0: run++
    case gap == 1 && !usedFreeze[isoWeek(dates[i-1].AddDate(0,0,1))]:
        usedFreeze[isoWeek(dates[i-1].AddDate(0,0,1))] = true; run++
    default: run = 1
    }
    maxRun = max(maxRun, run)
}
// current_streak = run nếu ngày cuối ≥ hôm nay−1 (theo giờ địa phương của request),
// hoặc = hôm nay−2 và tuần của hôm qua còn freeze; ngược lại = 0
```

## 6. Domain config

### t_config_dynamic
`config_key` UNIQUE, `kind` (`remote_config / feature_flag / experiment`), `payload` mặc định, `rules jsonb` (nhắm theo country, app_build, ...), `variants` và `salt` cho A/B. Go chia nhóm ổn định bằng `hash(user_id + salt) % 100`, nên không cần bảng gán nhóm (nhóm A/B được gửi kèm sự kiện analytics). Cache trong RAM 60 giây.

### t_config_audit_log (ghi bằng **trigger**)
Trigger `f_config_audit` ghi lại cả INSERT, UPDATE và DELETE, kể cả khi ai đó sửa tay bằng psql. Trigger cũng tự tăng `version`. Go đặt người sửa và lý do như sau:
```sql
BEGIN;
SET LOCAL app.actor = 'hoa'; SET LOCAL app.reason = 'giảm tần suất interstitial CA';
UPDATE t_config_dynamic SET payload = $1, updated_by = 'hoa' WHERE config_key = 'ads.interstitial';
COMMIT;
```
Khôi phục: lấy `old_row->'payload'` từ log rồi UPDATE lại. Lần khôi phục đó cũng được ghi log.

## 7. Truy vấn nóng: /v1/bootstrap

Chạy ba câu song song, tất cả đều đi qua PK hoặc partial index:
```sql
SELECT * FROM t_user_progress WHERE user_id = $1;
SELECT item_type, balance FROM t_inventory_wallet WHERE user_id = $1;
SELECT entitlement_key, expires_at FROM t_billing_entitlement
 WHERE user_id = $1 AND status IN ('active','grace_period','billing_retry')
   AND (expires_at IS NULL OR expires_at > now());
-- config, daily hôm nay, pack manifest: lấy từ RAM cache của Go, không chạm DB
```

## 8. Việc còn mở

**Đã chốt:**
- PG 19.
- Daily theo kiểu Wordle.
- Cho phép dùng vật phẩm khi offline (ledger; thiếu số dư thì đưa về 0 và bỏ qua phần thiếu).
- **Hoàn tiền:** thu hồi đúng số vật phẩm đã cấp, số dư không xuống dưới 0, ghi ledger `refund_revoke` và không phạt thêm. Riêng theme thì đặt `revoked_at`; nếu đang trang bị thì chuyển về theme mặc định.
- Tên gói thuê bao và danh mục vật phẩm: xem mục 9.

**Còn mở:**
1. ~~Rewarded ad có cần xác thực S2S qua AppLovin không.~~ **Không cần**: ad chỉ mở một lần dùng ngay, không ghi ledger (xem `design/02-item-economy.md` mục 1).
2. Cửa sổ nộp Daily muộn (72 giờ) và hạn mức gợi ý bậc 1 mỗi ngày (đề xuất 3). Cả hai để trong remote config.

## 9. Danh mục sản phẩm v1 (giá là giả thuyết, cần test)

**Thuê bao:**
- Khóa `entitlement_key = 'plus'`, tên hiển thị **"Good Neighbors+"**.
- Tên hiển thị lấy từ remote config, vì tên game vẫn đang là tên tạm. Đổi tên thương hiệu không phải sửa DB.

**Vật phẩm tiêu hao (`item_type`):**

| item_type | Tác dụng | Kiếm bằng cách nào |
|---|---|---|
| `hint` | Gợi ý bậc 2 (chỉ căn hộ đặt tiếp) | IAP, quà theo level/tuần (rewarded ad chỉ mở 1 lần dùng ngay, không vào ví) |
| `smart_pencil` | Tự đánh dấu các căn hộ không thể đặt của một cư dân | IAP, thỉnh thoảng thưởng |
| `check_mistakes` | Chỉ ra các cư dân đang đặt sai | IAP, quà L30, Plus hàng tháng (ad: dùng ngay, không vào ví) |
| `skip_level` | Bỏ qua một level khó (từ L61, không dùng trong Daily) | IAP (ad: dùng ngay, tối đa 1/ngày) |

**Không phải vật phẩm:**
- Gợi ý bậc 1: miễn phí theo hạn mức mỗi ngày, đếm trong `t_user_progress`.
- Gợi ý bậc 3 (giải thích bằng lời): mở bằng một rewarded ad cho mỗi lần dùng, hoặc không giới hạn với `plus`.
- Hoàn tác: miễn phí, không giới hạn.

**Sản phẩm App Store** (tiền tố `{bundle}` lấy theo bundle id):

| product_id | Loại | Cấp gì | Giá thử |
|---|---|---|---|
| `{bundle}.hints.10` | consumable | 10 hint | 1,99 USD |
| `{bundle}.hints.35` | consumable | 35 hint | 4,99 USD |
| `{bundle}.toolkit` | consumable | 25 hint + 10 smart_pencil + 10 check_mistakes + 5 skip_level | 6,99 USD |
| `{bundle}.starter` | consumable, 1 lần/tài khoản | 15 hint + 3 smart_pencil + 3 check_mistakes + 1 skip_level | 2,99 USD |
| `{bundle}.remove_ads` | non_consumable | entitlement `remove_ads` + 5 hint | 4,99 USD |
| `{bundle}.theme.{id}` | non_consumable | cosmetic `building_theme` | 1,99 USD |
| `{bundle}.plus.monthly` | auto_renewable | `plus` | 3,99 USD/tháng |
| `{bundle}.plus.yearly` | auto_renewable | `plus` (có 7 ngày dùng thử) | 24,99 USD/năm |

**Quyền lợi của `plus`:**
- Không có quảng cáo xen kẽ.
- Gợi ý bậc 3 không giới hạn.
- Vào được kho Daily cũ.
- Gợi ý bậc 1 không giới hạn.
- Mỗi tháng nhận 5 smart_pencil + 5 check_mistakes (số lượng lấy từ `billing.catalog`), ghi ledger với lý do `subscription_grant`.

Cân bằng chi tiết và lý do: [design/02-item-economy.md](../design/02-item-economy.md).

Bảng ánh xạ `product_id` → vật phẩm được cấp nằm trong remote config (key `billing.catalog`). Mỗi giao dịch lưu snapshot vào `t_billing_transaction.grants`, nên đổi danh mục sau này không làm sai số khi hoàn tiền.
