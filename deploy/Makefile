# Chạy trên VPS, trong thư mục deploy/
DC = docker compose --env-file .env

up:            ; $(DC) up -d --build
up-app:        ; $(DC) --profile app up -d --build
down:          ; $(DC) down
ps:            ; $(DC) ps
logs:          ; $(DC) logs -f --tail=200 $(s)
psql:          ; $(DC) exec postgres psql -U postgres -d goodneighbors
config:        ; $(DC) config --quiet && echo OK

# --- sao lưu (pgBackRest -> R2)
stanza-create: ; $(DC) exec -u postgres postgres pgbackrest stanza-create
backup-check:  ; $(DC) exec -u postgres postgres pgbackrest check
backup-full:   ; $(DC) exec -u postgres postgres pgbackrest backup --type=full
backup-diff:   ; $(DC) exec -u postgres postgres pgbackrest backup --type=diff
backup-info:   ; $(DC) exec -u postgres postgres pgbackrest info

# --- xem nhanh hiệu năng
top-queries:
	$(DC) exec postgres psql -U postgres -d goodneighbors -c "SELECT calls, round(total_exec_time) total_ms, round(mean_exec_time::numeric,2) mean_ms, rows, left(query,90) q FROM pg_stat_statements ORDER BY total_exec_time DESC LIMIT 15"
hot-ratio:
	$(DC) exec postgres psql -U postgres -d goodneighbors -c "SELECT relname, n_tup_upd, n_tup_hot_upd, round(100.0*n_tup_hot_upd/nullif(n_tup_upd,0),1) hot_pct, n_dead_tup FROM pg_stat_user_tables ORDER BY n_tup_upd DESC LIMIT 10"
waits:
	$(DC) exec postgres psql -U postgres -d goodneighbors -c "SELECT event_type, event, sum(count) samples FROM pg_wait_sampling_profile WHERE event IS NOT NULL GROUP BY 1,2 ORDER BY 3 DESC LIMIT 15"
