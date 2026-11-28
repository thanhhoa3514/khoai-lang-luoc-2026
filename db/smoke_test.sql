
\set ON_ERROR_STOP on
BEGIN;
INSERT INTO t_user_account(id) VALUES ('0193a0c0-0000-7000-8000-000000000001');
INSERT INTO t_user_progress(user_id) VALUES ('0193a0c0-0000-7000-8000-000000000001');
INSERT INTO t_inventory_wallet(user_id,item_type,balance) VALUES ('0193a0c0-0000-7000-8000-000000000001','hint',1);
SELECT uuidv7() IS NOT NULL AS has_uuidv7;
INSERT INTO t_user_device(user_id,device_hash,platform,app_version,app_build) VALUES ('0193a0c0-0000-7000-8000-000000000001','dev1','ios','1.0.0',100);
-- ledger replay: same request_id twice => second insert does nothing
INSERT INTO t_inventory_ledger(user_id,request_id,item_type,delta,delta_applied,balance_after,reason,source)
VALUES ('0193a0c0-0000-7000-8000-000000000001','0193a0c0-0000-7000-8000-00000000f001','hint',-1,-1,0,'use','offline_sync')
ON CONFLICT (user_id,request_id) DO NOTHING;
INSERT INTO t_inventory_ledger(user_id,request_id,item_type,delta,delta_applied,balance_after,reason,source)
VALUES ('0193a0c0-0000-7000-8000-000000000001','0193a0c0-0000-7000-8000-00000000f001','hint',-1,-1,0,'use','offline_sync')
ON CONFLICT (user_id,request_id) DO NOTHING;
SELECT count(*) AS ledger_rows_after_replay FROM t_inventory_ledger;
-- out-of-order daily submit: day 28 arrives before day 27, both accepted
INSERT INTO t_puzzle_daily(puzzle_date,seed,generator_version,difficulty,max_technique,grid_rows,grid_cols,puzzle,solution_hash)
VALUES ('2026-11-27',1,'0.1.0',10,1,3,3,'{}',repeat('c',64)),('2026-11-28',2,'0.1.0',12,2,3,3,'{}',repeat('d',64));
INSERT INTO t_puzzle_daily_record(user_id,puzzle_date,solve_ms,streak_eligible,tz_offset_min,client_completed_at)
VALUES ('0193a0c0-0000-7000-8000-000000000001','2026-11-28',90000,true,-300,now());
INSERT INTO t_puzzle_daily_record(user_id,puzzle_date,solve_ms,streak_eligible,tz_offset_min,client_completed_at)
VALUES ('0193a0c0-0000-7000-8000-000000000001','2026-11-27',80000,true,-300,now()-interval '1 day');
SELECT puzzle_date FROM t_puzzle_daily_record ORDER BY puzzle_date;
-- spend twice: second must affect 0 rows
UPDATE t_inventory_wallet SET balance=balance-1 WHERE user_id='0193a0c0-0000-7000-8000-000000000001' AND item_type='hint' AND balance>=1;
UPDATE t_inventory_wallet SET balance=balance-1 WHERE user_id='0193a0c0-0000-7000-8000-000000000001' AND item_type='hint' AND balance>=1;
SELECT balance AS after_double_spend FROM t_inventory_wallet;
-- idempotency của sổ cái billing (minh họa bằng SQL thuần; trong Go: khóa ví → insert billing → nếu có dòng mới thì ghi ledger + cộng ví)
WITH ins AS (
  INSERT INTO t_billing_transaction(id,user_id,environment,kind,transaction_id,original_transaction_id,product_id,product_type,price_milli,currency,storefront,grants,purchased_at,source,signed_payload)
  VALUES ('0193a0c0-0000-7000-8000-0000000000a1','0193a0c0-0000-7000-8000-000000000001','Production','purchase','2000001','2000001','hints.10','consumable',1990,'USD','USA','[{"item":"hint","qty":10}]',now(),'client_verify','{}')
  ON CONFLICT (environment, transaction_id, kind) DO NOTHING RETURNING id)
INSERT INTO t_inventory_wallet(user_id,item_type,balance)
SELECT '0193a0c0-0000-7000-8000-000000000001','hint',10 FROM ins
ON CONFLICT (user_id,item_type) DO UPDATE SET balance=t_inventory_wallet.balance+EXCLUDED.balance, updated_at=now();
WITH ins AS (
  INSERT INTO t_billing_transaction(id,user_id,environment,kind,transaction_id,original_transaction_id,product_id,product_type,price_milli,currency,storefront,grants,purchased_at,source,signed_payload)
  VALUES ('0193a0c0-0000-7000-8000-0000000000a2','0193a0c0-0000-7000-8000-000000000001','Production','purchase','2000001','2000001','hints.10','consumable',1990,'USD','USA','[{"item":"hint","qty":10}]',now(),'webhook','{}')
  ON CONFLICT (environment, transaction_id, kind) DO NOTHING RETURNING id)
INSERT INTO t_inventory_wallet(user_id,item_type,balance)
SELECT '0193a0c0-0000-7000-8000-000000000001','hint',10 FROM ins
ON CONFLICT (user_id,item_type) DO UPDATE SET balance=t_inventory_wallet.balance+EXCLUDED.balance, updated_at=now();
SELECT balance AS after_double_grant FROM t_inventory_wallet;
-- cosmetics equip uniqueness
INSERT INTO t_inventory_cosmetic(user_id,cosmetic_type,cosmetic_id,is_equipped,source) VALUES ('0193a0c0-0000-7000-8000-000000000001','building_theme','default',true,'default');
INSERT INTO t_inventory_cosmetic(user_id,cosmetic_type,cosmetic_id,is_equipped,source) VALUES ('0193a0c0-0000-7000-8000-000000000001','building_theme','autumn',false,'iap');
SAVEPOINT s1;
\set ON_ERROR_STOP off
UPDATE t_inventory_cosmetic SET is_equipped=true WHERE cosmetic_id='autumn';
ROLLBACK TO s1;
\set ON_ERROR_STOP on
-- config audit
SET LOCAL app.actor='tester';
INSERT INTO t_config_dynamic(config_key,kind,payload,updated_by) VALUES ('ads.interstitial','remote_config','{"min_level":10,"gap_s":90}','tester');
UPDATE t_config_dynamic SET payload='{"min_level":12,"gap_s":90}' WHERE config_key='ads.interstitial';
SELECT config_key, action, changed_by, (SELECT version FROM t_config_dynamic) AS ver FROM t_config_audit_log ORDER BY id;
-- pack publish uniqueness + rollback
INSERT INTO t_puzzle_pack_manifest(pack_key,version,level_from,level_to,r2_key,sha256,size_bytes,generator_version,is_published,created_by)
VALUES ('gen-0001',1,61,560,'k1',repeat('a',64),100,'0.1.0',true,'t'),('gen-0001',2,61,560,'k2',repeat('b',64),100,'0.1.1',false,'t');
UPDATE t_puzzle_pack_manifest SET is_published=false WHERE pack_key='gen-0001' AND is_published;
UPDATE t_puzzle_pack_manifest SET is_published=true WHERE pack_key='gen-0001' AND version=2;
SELECT pack_key, version, is_published FROM t_puzzle_pack_manifest ORDER BY version;
-- user deletion: billing anonymized, rest cascaded
DELETE FROM t_user_account;
SELECT (SELECT count(*) FROM t_billing_transaction WHERE user_id IS NULL) AS anonymized_txn,
       (SELECT count(*) FROM t_inventory_wallet) AS wallets_left;
SELECT reloptions FROM pg_class WHERE relname='t_user_progress';
ROLLBACK;
