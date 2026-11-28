-- +goose Up
-- Nguồn sự thật của schema từ đây là thư mục migrations/. db/schema.sql chỉ còn để tham khảo (v0.2).
-- Migration mới: thêm file 0000N_<tên>.sql, KHÔNG sửa file đã chạy trên prod.
-- =====================================================================
-- Good Neighbors — PostgreSQL schema v0.2 (bản phác thảo)
-- Target: PostgreSQL 19. Cột id dùng DEFAULT uuidv7() (native từ PG 18).
--         Go vẫn có thể tự truyền id (uuid.NewV7) khi cần biết id trước khi INSERT.
-- Quy ước: tiền tố t_<domain>_<tên>; mọi thời gian là timestamptz (UTC);
--          enum viết bằng text + CHECK để dễ mở rộng (ALTER CHECK rẻ hơn ALTER TYPE).
-- =====================================================================


-- ---------------------------------------------------------------------
-- Hàm dùng chung
-- ---------------------------------------------------------------------
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION f_touch_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- =====================================================================
-- 1. DOMAIN USER (3 bảng)
-- =====================================================================

-- Bảng lạnh: định danh gốc. Gần như chỉ INSERT + thỉnh thoảng UPDATE status.
CREATE TABLE t_user_account (
  id                       uuid        PRIMARY KEY DEFAULT uuidv7(), -- cũng là appAccountToken gửi StoreKit
  apple_sub_id             text        UNIQUE,                    -- NULL khi chơi ẩn danh (chưa Sign in with Apple)
  google_player_id         text        UNIQUE,                    -- dành cho port Android sau Cổng C
  apple_refresh_token_enc  bytea,                                 -- mã hóa AES-GCM ở Go; cần để revoke token khi xóa tài khoản
  status                   text        NOT NULL DEFAULT 'active'
                           CHECK (status IN ('active','banned','merged','pending_deletion','deleted')),
  merged_into_user_id      uuid        REFERENCES t_user_account(id) ON DELETE SET NULL, -- máy thứ 2 ẩn danh rồi Sign in with Apple => gộp vào tài khoản cũ
  created_at               timestamptz NOT NULL DEFAULT now(),
  updated_at               timestamptz NOT NULL DEFAULT now(),
  deleted_at               timestamptz
);
CREATE TRIGGER trg_user_account_touch BEFORE UPDATE ON t_user_account
  FOR EACH ROW EXECUTE FUNCTION f_touch_updated_at();

-- Một user nhiều thiết bị (iPhone + iPad).
CREATE TABLE t_user_device (
  id               uuid        PRIMARY KEY DEFAULT uuidv7(),
  user_id          uuid        NOT NULL REFERENCES t_user_account(id) ON DELETE CASCADE,
  device_hash      text        NOT NULL,                          -- hash(identifierForVendor + salt), không lưu IDFV thô
  platform         text        NOT NULL CHECK (platform IN ('ios','ipados','android')),
  app_version      text        NOT NULL,                          -- "1.10.2" để hiển thị
  app_build        integer     NOT NULL,                          -- số build tăng dần để so sánh (1.10 > 1.9)
  os_version       text,
  country_code     char(2),                                       -- ISO 3166-1, từ storefront hoặc IP
  locale           text,                                          -- "en-US"
  timezone         text,                                          -- "America/New_York": để bắn push giữ streak đúng giờ địa phương
  push_token       text,
  push_enabled     boolean     NOT NULL DEFAULT false,
  attest_key_id    text        UNIQUE,                            -- App Attest key id (chống client giả gọi API)
  attest_sign_count bigint     NOT NULL DEFAULT 0,                -- counter của assertion, phải tăng dần
  last_seen_at     timestamptz NOT NULL DEFAULT now(),
  revoked_at       timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT uq_user_device_hash UNIQUE (device_hash)
);
CREATE INDEX ix_user_device_user ON t_user_device (user_id);
CREATE UNIQUE INDEX uq_user_device_push ON t_user_device (push_token)
  WHERE push_token IS NOT NULL AND revoked_at IS NULL;

-- Refresh token (access token là JWT ngắn hạn 15 phút, không lưu DB).
-- Xoay vòng: mỗi lần refresh tạo dòng mới cùng family_id; dùng lại token cũ => thu hồi cả family.
CREATE TABLE t_user_session (
  id                  uuid        PRIMARY KEY DEFAULT uuidv7(),
  user_id             uuid        NOT NULL REFERENCES t_user_account(id) ON DELETE CASCADE,
  device_id           uuid        NOT NULL REFERENCES t_user_device(id) ON DELETE CASCADE,
  family_id           uuid        NOT NULL,
  refresh_token_hash  bytea       NOT NULL UNIQUE,                -- sha256(token), không lưu token thô
  expires_at          timestamptz NOT NULL,
  rotated_at          timestamptz,                                -- đã đổi sang token mới
  revoked_at          timestamptz,
  created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ix_user_session_user ON t_user_session (user_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_user_session_family ON t_user_session (family_id);
CREATE INDEX ix_user_session_expiry ON t_user_session USING brin (expires_at);

-- Bảng nóng: mọi UPDATE thường xuyên dồn vào đây.
-- fillfactor=80 chỉ có lợi nhờ HOT update => KHÔNG tạo index trên cột nào ngoài PK.
-- Job "tìm user không hoạt động để bắn push" đọc từ t_user_device.last_seen_at hoặc data warehouse.
CREATE TABLE t_user_progress (
  user_id             uuid        PRIMARY KEY REFERENCES t_user_account(id) ON DELETE CASCADE,
  highest_level       integer     NOT NULL DEFAULT 0 CHECK (highest_level >= 0),
  levels_completed    integer     NOT NULL DEFAULT 0 CHECK (levels_completed >= 0),
  current_streak      integer     NOT NULL DEFAULT 0 CHECK (current_streak >= 0),
  max_streak          integer     NOT NULL DEFAULT 0 CHECK (max_streak >= current_streak),
  -- 4 cột streak dưới đây là CACHE, tính lại từ t_puzzle_daily_record mỗi lần nộp Daily (chịu được đồng bộ sai thứ tự)
  last_daily_date     date,                                       -- ngày (địa phương) gần nhất có kết quả tính streak
  freeze_week_key     integer,                                    -- tuần ISO gần nhất đã tiêu freeze, dạng YYYYWW (202648)
  hint_free_day       date,                                       -- ngày (địa phương) của bộ đếm gợi ý bậc 1
  hint_free_used      smallint    NOT NULL DEFAULT 0 CHECK (hint_free_used >= 0),
  interstitial_last_at timestamptz,                               -- hỗ trợ luật "cách nhau ≥ 90 giây" nếu server cần kiểm
  sync_version        bigint      NOT NULL DEFAULT 0,             -- optimistic lock khi đồng bộ nhiều thiết bị
  last_active_at      timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now()
) WITH (fillfactor = 80, autovacuum_vacuum_scale_factor = 0.02, autovacuum_vacuum_threshold = 200);

-- =====================================================================
-- 2. DOMAIN INVENTORY (2 bảng)
-- =====================================================================

-- Số dư vật phẩm tiêu hao. Tạo sẵn đủ dòng cho mọi item_type khi tạo tài khoản,
-- để luồng sync luôn SELECT ... FOR UPDATE được (khóa theo thứ tự item_type => không deadlock).
CREATE TABLE t_inventory_wallet (
  user_id     uuid        NOT NULL REFERENCES t_user_account(id) ON DELETE CASCADE,
  item_type   text        NOT NULL
              CHECK (item_type IN ('hint','smart_pencil','check_mistakes','skip_level')),
  balance     integer     NOT NULL DEFAULT 0 CHECK (balance >= 0),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, item_type)
) WITH (fillfactor = 90);

-- Sổ cái vật phẩm: mọi thay đổi số dư (dùng offline/online, cộng IAP, thu hồi khi refund, admin).
-- request_id do client sinh (UUIDv7) cho thao tác của người chơi => gửi lại bao nhiêu lần cũng chỉ áp dụng 1 lần.
CREATE TABLE t_inventory_ledger (
  id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
  user_id            uuid        NOT NULL REFERENCES t_user_account(id) ON DELETE CASCADE,
  request_id         uuid        NOT NULL,                        -- client op id; với IAP = t_billing_transaction.id
  item_type          text        NOT NULL,
  delta              integer     NOT NULL CHECK (delta <> 0),     -- yêu cầu: -1 dùng, +10 mua
  delta_applied      integer     NOT NULL,                        -- thực tế: có thể 0 khi thiếu số dư (tha thứ)
  balance_after      integer     NOT NULL CHECK (balance_after >= 0),
  reason             text        NOT NULL
                     CHECK (reason IN ('use','iap_grant','refund_revoke','reward','subscription_grant','admin_adjust','signup_gift')),
  source             text        NOT NULL CHECK (source IN ('online','offline_sync','iap','webhook','admin','system')),
  device_id          uuid        REFERENCES t_user_device(id) ON DELETE SET NULL,
  level_ref          text,                                        -- "L245" hoặc "D2026-11-28": dùng ở đâu
  ref_txn_id         uuid,                                        -- FK tới t_billing_transaction (thêm ở dưới)
  client_created_at  timestamptz,                                 -- giờ máy lúc thao tác (offline)
  created_at         timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT uq_ledger_request UNIQUE (user_id, request_id),
  CONSTRAINT fk_ledger_wallet FOREIGN KEY (user_id, item_type)
    REFERENCES t_inventory_wallet(user_id, item_type) ON DELETE CASCADE
);
CREATE INDEX ix_ledger_user_time ON t_inventory_ledger (user_id, created_at DESC);
CREATE INDEX ix_ledger_overdraft ON t_inventory_ledger (user_id) WHERE delta_applied <> delta; -- soi lạm dụng offline

-- Vật phẩm làm đẹp đã mở khóa.
CREATE TABLE t_inventory_cosmetic (
  user_id        uuid        NOT NULL REFERENCES t_user_account(id) ON DELETE CASCADE,
  cosmetic_type  text        NOT NULL
                 CHECK (cosmetic_type IN ('building_theme','avatar_frame','complete_fx')),
  cosmetic_id    text        NOT NULL,                            -- "theme_autumn", khớp catalog trong config
  is_equipped    boolean     NOT NULL DEFAULT false,
  source         text        NOT NULL CHECK (source IN ('default','iap','subscription','reward','promo')),
  source_txn_id  uuid,                                            -- FK mềm tới t_billing_transaction.id (thêm FK ở dưới)
  unlocked_at    timestamptz NOT NULL DEFAULT now(),
  revoked_at     timestamptz,                                     -- khi bị refund
  PRIMARY KEY (user_id, cosmetic_type, cosmetic_id)
);
-- Mỗi loại chỉ trang bị đúng 1 món.
CREATE UNIQUE INDEX uq_inventory_cosmetic_equipped
  ON t_inventory_cosmetic (user_id, cosmetic_type) WHERE is_equipped;

-- =====================================================================
-- 3. DOMAIN BILLING (3 bảng)
-- =====================================================================

-- Trạng thái quyền lợi hiện tại (đọc trong /v1/bootstrap).
CREATE TABLE t_billing_entitlement (
  id                       uuid        PRIMARY KEY DEFAULT uuidv7(),
  user_id                  uuid        NOT NULL REFERENCES t_user_account(id) ON DELETE CASCADE,
  entitlement_key          text        NOT NULL CHECK (entitlement_key IN ('remove_ads','plus')),
  environment              text        NOT NULL CHECK (environment IN ('Production','Sandbox')),
  product_id               text        NOT NULL,                  -- com.x.goodneighbors.plus.yearly
  original_transaction_id  text,                                  -- NULL nếu cấp tay/promo
  status                   text        NOT NULL
                           CHECK (status IN ('active','grace_period','billing_retry','expired','revoked')),
  auto_renew               boolean,
  starts_at                timestamptz NOT NULL,
  expires_at               timestamptz,                           -- NULL = vĩnh viễn (remove_ads)
  last_signed_date         timestamptz NOT NULL,                  -- signedDate của bản tin Apple mới nhất đã áp dụng
  updated_at               timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT uq_entitlement_user_key UNIQUE (user_id, entitlement_key, environment)
);
CREATE TRIGGER trg_entitlement_touch BEFORE UPDATE ON t_billing_entitlement
  FOR EACH ROW EXECUTE FUNCTION f_touch_updated_at();
-- Bootstrap: chỉ đọc dòng còn hiệu lực.
CREATE INDEX ix_entitlement_active ON t_billing_entitlement (user_id)
  INCLUDE (entitlement_key, expires_at)
  WHERE status IN ('active','grace_period','billing_retry');
-- Tra ngược từ webhook Apple (chỉ có originalTransactionId).
CREATE INDEX ix_entitlement_otid ON t_billing_entitlement (original_transaction_id)
  WHERE original_transaction_id IS NOT NULL;

-- Sổ cái giao dịch: chỉ INSERT (append-only), không UPDATE số tiền.
CREATE TABLE t_billing_transaction (
  id                       uuid        PRIMARY KEY DEFAULT uuidv7(),
  user_id                  uuid        REFERENCES t_user_account(id) ON DELETE SET NULL, -- xóa user => ẩn danh, giữ sổ cái
  environment              text        NOT NULL CHECK (environment IN ('Production','Sandbox')),
  store                    text        NOT NULL DEFAULT 'app_store' CHECK (store IN ('app_store','google_play')),
  kind                     text        NOT NULL
                           CHECK (kind IN ('purchase','renewal','refund','revoke','refund_reversed')),
  transaction_id           text        NOT NULL,
  original_transaction_id  text        NOT NULL,
  product_id               text        NOT NULL,
  product_type             text        NOT NULL
                           CHECK (product_type IN ('consumable','non_consumable','auto_renewable')),
  quantity                 integer     NOT NULL DEFAULT 1 CHECK (quantity > 0),
  price_milli              bigint,                                -- Apple trả price theo milliunits: 3.99 USD = 3990
  currency                 char(3),                               -- ISO 4217
  storefront               char(3),                               -- ISO 3166-1 alpha-3, ví dụ USA, CAN
  grants                   jsonb       NOT NULL DEFAULT '[]',     -- snapshot đã cấp: [{"item":"hint","qty":10}] để refund trừ đúng
  purchased_at             timestamptz NOT NULL,
  revocation_reason        smallint,
  source                   text        NOT NULL CHECK (source IN ('client_verify','webhook','admin')),
  signed_payload           jsonb       NOT NULL,                  -- JWS transaction đã decode và verify
  created_at               timestamptz NOT NULL DEFAULT now(),
  -- Chìa khóa idempotency: client verify và webhook đến cùng lúc thì chỉ 1 dòng thắng.
  CONSTRAINT uq_billing_txn UNIQUE (environment, transaction_id, kind)
);
CREATE INDEX ix_billing_txn_user ON t_billing_transaction (user_id, purchased_at DESC);
CREATE INDEX ix_billing_txn_otid ON t_billing_transaction (original_transaction_id);
CREATE INDEX ix_billing_txn_purchased ON t_billing_transaction USING brin (purchased_at); -- báo cáo doanh thu theo ngày

ALTER TABLE t_inventory_ledger
  ADD CONSTRAINT fk_ledger_txn FOREIGN KEY (ref_txn_id)
  REFERENCES t_billing_transaction(id) ON DELETE SET NULL;

ALTER TABLE t_inventory_cosmetic
  ADD CONSTRAINT fk_cosmetic_txn FOREIGN KEY (source_txn_id)
  REFERENCES t_billing_transaction(id) ON DELETE SET NULL;

-- Nhật ký webhook App Store Server Notifications V2.
-- KHÔNG partition: UNIQUE trên bảng partition phải chứa partition key, sẽ phá idempotency theo notification_uuid.
-- Dọn bằng job: DELETE ... WHERE received_at < now() - interval '90 days' AND status IN ('processed','skipped').
CREATE TABLE t_billing_webhook_event (
  notification_uuid        uuid        PRIMARY KEY,
  environment              text        NOT NULL CHECK (environment IN ('Production','Sandbox')),
  notification_type        text        NOT NULL,                  -- SUBSCRIBED, DID_RENEW, REFUND, ...
  subtype                  text,
  original_transaction_id  text,
  transaction_id           text,
  signed_date              timestamptz NOT NULL,                  -- so với entitlement.last_signed_date để bỏ bản tin cũ đến muộn
  payload                  jsonb       NOT NULL,                  -- toàn bộ payload đã decode, dùng để replay
  status                   text        NOT NULL DEFAULT 'received'
                           CHECK (status IN ('received','processing','processed','failed','skipped')),
  attempts                 smallint    NOT NULL DEFAULT 0,
  last_error               text,
  received_at              timestamptz NOT NULL DEFAULT now(),
  processed_at             timestamptz
);
CREATE INDEX ix_webhook_pending ON t_billing_webhook_event (received_at)
  WHERE status IN ('received','failed');
CREATE INDEX ix_webhook_otid ON t_billing_webhook_event (original_transaction_id, signed_date);
CREATE INDEX ix_webhook_received ON t_billing_webhook_event USING brin (received_at);

-- =====================================================================
-- 4. DOMAIN PUZZLE (3 bảng)
-- =====================================================================

-- Phiên bản các gói level trên Cloudflare R2 (file JSON không nằm trong DB).
CREATE TABLE t_puzzle_pack_manifest (
  id                 bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  pack_key           text        NOT NULL,                        -- "curated-001" (1-60), "gen-0002" (561-1060)
  version            integer     NOT NULL CHECK (version > 0),
  level_from         integer     NOT NULL,
  level_to           integer     NOT NULL,
  r2_key             text        NOT NULL,                        -- packs/gen-0002/v3.json.gz; URL CDN ghép ở Go
  sha256             char(64)    NOT NULL,
  size_bytes         integer     NOT NULL,
  generator_version  text        NOT NULL,                        -- commit/semver của PuzzleCore, để sinh lại tất định
  min_app_build      integer     NOT NULL DEFAULT 0,
  is_published       boolean     NOT NULL DEFAULT false,
  published_at       timestamptz,
  created_by         text        NOT NULL,
  notes              text,
  created_at         timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT ck_pack_range CHECK (level_to >= level_from),
  CONSTRAINT uq_pack_version UNIQUE (pack_key, version)
);
-- Mỗi pack_key chỉ có đúng 1 bản đang publish => rollback = 1 transaction đổi cờ.
CREATE UNIQUE INDEX uq_pack_published ON t_puzzle_pack_manifest (pack_key) WHERE is_published;

-- Daily puzzle sinh sẵn (nạp trước 365 ngày). Bảng nhỏ, Go cache toàn bộ.
CREATE TABLE t_puzzle_daily (
  puzzle_date        date        PRIMARY KEY,
  seed               bigint      NOT NULL,
  generator_version  text        NOT NULL,
  difficulty         smallint    NOT NULL CHECK (difficulty BETWEEN 1 AND 100),
  max_technique      smallint    NOT NULL CHECK (max_technique BETWEEN 1 AND 4), -- T1..T4
  grid_rows          smallint    NOT NULL CHECK (grid_rows BETWEEN 2 AND 6),
  grid_cols          smallint    NOT NULL CHECK (grid_cols BETWEEN 2 AND 6),
  puzzle             jsonb       NOT NULL,                        -- đề bài (không chứa lời giải)
  solution_hash      char(64)    NOT NULL,                        -- sha256 lời giải, server kiểm kết quả gửi lên
  created_at         timestamptz NOT NULL DEFAULT now()
);

-- Kết quả Daily của từng user. Kiểu Wordle: puzzle_date = NGÀY ĐỊA PHƯƠNG của thiết bị lúc giải.
CREATE TABLE t_puzzle_daily_record (
  user_id              uuid        NOT NULL REFERENCES t_user_account(id) ON DELETE CASCADE,
  puzzle_date          date        NOT NULL REFERENCES t_puzzle_daily(puzzle_date),
  solve_ms             integer     NOT NULL CHECK (solve_ms > 0),
  hints_used           smallint    NOT NULL DEFAULT 0 CHECK (hints_used >= 0),
  mistakes             smallint    NOT NULL DEFAULT 0 CHECK (mistakes >= 0),
  is_archive           boolean     NOT NULL DEFAULT false,        -- chơi từ kho cũ (thuê bao), không tính streak
  streak_eligible      boolean     NOT NULL,                      -- server quyết lúc nhận: đúng cửa sổ ngày + nộp trong hạn
  tz_offset_min        smallint    NOT NULL CHECK (tz_offset_min BETWEEN -720 AND 840),
  client_completed_at  timestamptz NOT NULL,                      -- giờ máy lúc giải xong (có thể offline)
  received_at          timestamptz NOT NULL DEFAULT now(),        -- giờ server nhận
  device_id            uuid        REFERENCES t_user_device(id) ON DELETE SET NULL,
  PRIMARY KEY (user_id, puzzle_date),
  CONSTRAINT ck_daily_archive_no_streak CHECK (NOT (is_archive AND streak_eligible))
);
-- Thống kê/percentile "bạn nhanh hơn X% người chơi hôm nay".
CREATE INDEX ix_daily_record_date ON t_puzzle_daily_record (puzzle_date, solve_ms) WHERE NOT is_archive;

-- =====================================================================
-- 5. DOMAIN CONFIG (2 bảng)
-- =====================================================================

CREATE TABLE t_config_dynamic (
  id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  config_key   text        NOT NULL UNIQUE,                       -- "ads.interstitial", "paywall.plus", "exp.hint_tier3_price"
  kind         text        NOT NULL CHECK (kind IN ('remote_config','feature_flag','experiment')),
  payload      jsonb       NOT NULL,                              -- giá trị mặc định
  rules        jsonb       NOT NULL DEFAULT '[]',                 -- [{"if":{"country":["CA"],"min_build":120},"value":{...}}]
  variants     jsonb,                                             -- experiment: [{"name":"A","weight":50,"value":{...}}]
  salt         text,                                              -- băm user_id+salt để chia nhóm A/B ổn định
  is_active    boolean     NOT NULL DEFAULT true,
  version      integer     NOT NULL DEFAULT 1,
  updated_by   text        NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT ck_experiment_variants CHECK (kind <> 'experiment' OR variants IS NOT NULL)
);
CREATE TRIGGER trg_config_touch BEFORE UPDATE ON t_config_dynamic
  FOR EACH ROW EXECUTE FUNCTION f_touch_updated_at();

CREATE TABLE t_config_audit_log (
  id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  config_id    bigint,                                            -- không FK: vẫn giữ log khi config bị xóa
  config_key   text        NOT NULL,
  action       text        NOT NULL CHECK (action IN ('insert','update','delete')),
  changed_by   text        NOT NULL,
  old_row      jsonb,
  new_row      jsonb,
  reason       text,
  changed_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ix_config_audit_key ON t_config_audit_log (config_key, changed_at DESC);

-- Audit bằng trigger: kể cả ai sửa tay bằng psql cũng bị ghi lại.
-- Go đặt actor/lý do trong transaction: SET LOCAL app.actor = 'hoa'; SET LOCAL app.reason = '...';
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION f_config_audit() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  v_actor text := coalesce(nullif(current_setting('app.actor', true), ''), session_user);
  v_reason text := nullif(current_setting('app.reason', true), '');
BEGIN
  IF TG_OP = 'INSERT' THEN
    INSERT INTO t_config_audit_log(config_id, config_key, action, changed_by, new_row, reason)
    VALUES (NEW.id, NEW.config_key, 'insert', v_actor, to_jsonb(NEW), v_reason);
    RETURN NEW;
  ELSIF TG_OP = 'UPDATE' THEN
    NEW.version := OLD.version + 1;
    INSERT INTO t_config_audit_log(config_id, config_key, action, changed_by, old_row, new_row, reason)
    VALUES (NEW.id, NEW.config_key, 'update', v_actor, to_jsonb(OLD), to_jsonb(NEW), v_reason);
    RETURN NEW;
  ELSE
    INSERT INTO t_config_audit_log(config_id, config_key, action, changed_by, old_row, reason)
    VALUES (OLD.id, OLD.config_key, 'delete', v_actor, to_jsonb(OLD), v_reason);
    RETURN OLD;
  END IF;
END $$;
-- +goose StatementEnd
CREATE TRIGGER trg_config_audit BEFORE INSERT OR UPDATE OR DELETE ON t_config_dynamic
  FOR EACH ROW EXECUTE FUNCTION f_config_audit();

-- ---------------------------------------------------------------------
-- Quyền: bảng append-only thì app chỉ được INSERT/SELECT
-- (gn_app nhận DML mặc định qua ALTER DEFAULT PRIVILEGES trong deploy/postgres/initdb)
-- ---------------------------------------------------------------------
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'gn_app') THEN
    REVOKE UPDATE, DELETE ON t_billing_transaction, t_config_audit_log FROM gn_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS t_config_audit_log, t_config_dynamic, t_puzzle_daily_record, t_puzzle_daily, t_puzzle_pack_manifest, t_billing_webhook_event, t_billing_transaction, t_billing_entitlement, t_inventory_cosmetic, t_inventory_ledger, t_inventory_wallet, t_user_progress, t_user_session, t_user_device, t_user_account CASCADE;
DROP FUNCTION IF EXISTS f_config_audit();
DROP FUNCTION IF EXISTS f_touch_updated_at();
