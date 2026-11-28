#!/usr/bin/env bash
# Chỉ chạy MỘT LẦN khi volume trống (lần khởi tạo cluster đầu tiên).
set -euo pipefail

psql -v ON_ERROR_STOP=1 --username postgres --dbname postgres \
  -v db="$GN_DB" \
  -v owner_pw="$GN_OWNER_PASSWORD" \
  -v app_pw="$GN_APP_PASSWORD" \
  -v mon_pw="$GN_MONITOR_PASSWORD" <<'EOSQL'
-- gn_owner: sở hữu schema, chạy migration (goose). Không dùng trong app.
CREATE ROLE gn_owner LOGIN PASSWORD :'owner_pw';
-- gn_app: api/worker. Chỉ DML, không DDL.
CREATE ROLE gn_app LOGIN PASSWORD :'app_pw' CONNECTION LIMIT 80;
-- gn_monitor: postgres-exporter.
CREATE ROLE gn_monitor LOGIN PASSWORD :'mon_pw' CONNECTION LIMIT 3;
GRANT pg_monitor TO gn_monitor;

CREATE DATABASE :"db" OWNER gn_owner;

-- Lưới an toàn phía server (pool trong Go đặt timeout chặt hơn)
ALTER ROLE gn_app SET statement_timeout = '5s';
ALTER ROLE gn_app SET lock_timeout = '2s';
ALTER ROLE gn_app SET idle_in_transaction_session_timeout = '15s';
ALTER ROLE gn_owner SET lock_timeout = '5s';     -- migration không được treo cả hệ thống vì chờ khóa
ALTER ROLE gn_monitor SET statement_timeout = '10s';
EOSQL

psql -v ON_ERROR_STOP=1 --username postgres --dbname "$GN_DB" -v db="$GN_DB" <<'EOSQL'
-- Extension đo hiệu năng (superuser tạo)
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;   -- top query
CREATE EXTENSION IF NOT EXISTS pg_buffercache;       -- bảng nào đang chiếm shared_buffers
CREATE EXTENSION IF NOT EXISTS pgstattuple;          -- đo bloat thật (kiểm fillfactor/HOT)
CREATE EXTENSION IF NOT EXISTS pg_wait_sampling;     -- lịch sử wait event

REVOKE ALL ON DATABASE :"db" FROM PUBLIC;
GRANT CONNECT ON DATABASE :"db" TO gn_owner, gn_app, gn_monitor;

GRANT USAGE ON SCHEMA public TO gn_app, gn_monitor;
GRANT CREATE ON SCHEMA public TO gn_owner;
-- Bảng/sequence do gn_owner tạo sau này (qua migration) tự cấp quyền cho app và monitor
ALTER DEFAULT PRIVILEGES FOR ROLE gn_owner IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO gn_app;
ALTER DEFAULT PRIVILEGES FOR ROLE gn_owner IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO gn_app;
-- gn_monitor KHÔNG được đọc dữ liệu bảng (push token, billing...). pg_monitor đã đủ cho thống kê
-- và pgstattuple (qua pg_stat_scan_tables).
EOSQL
