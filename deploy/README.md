# Deploy — Good Neighbors trên một VPS

Stack: PostgreSQL 19 (có pgBackRest và các extension đo hiệu năng) · Redis 8 · Go api/worker · Prometheus + Grafana (truy cập quản trị qua Tailscale).
Đề xuất VPS: 4 vCPU / 8 GB RAM / 80 GB NVMe, Ubuntu 24.04 (ví dụ Hetzner CX32). Các thông số trong `postgres/postgresql.conf` được tính cho cấu hình này.

## Mạng

```
Tailscale / Host reverse proxy ──► ops (${API_BIND_IP:-127.0.0.1}:8080) ──► api ─────────┐
                                                             data (internal, không ra internet) │
                                postgres ◄── api, worker, exporters ──► redis                   │
                                   │ egress (pgBackRest → R2)        worker ── egress (Apple, APNs)
                           monitor (internal): exporters ◄── prometheus ◄── grafana ── ops ── 127.0.0.1:3000
```

| Network | internal | Thành viên | Mục đích |
|---|---|---|---|
| `data` | **có** | postgres, redis, api, worker, migrate, exporter | DB và cache không có đường ra internet |
| `egress` | không | postgres, worker | Chỉ những service thật sự cần gọi ra ngoài |
| `monitor` | **có** | exporter, prometheus, grafana, api, worker | Thu thập metric |
| `ops` | không | api, postgres, grafana | Publish cổng ở 127.0.0.1 (hoặc IP Tailscale), không mở thẳng ra internet |

Lưu ý: Docker **tự chèn rule iptables, bỏ qua UFW**, nên nếu `ports:` không ghi `127.0.0.1:` thì cổng mở thẳng ra internet. File compose này chỉ bind localhost.

## Lần đầu trên VPS

1. **Hardening:** tạo user không phải root, chỉ cho đăng nhập SSH bằng key (`PasswordAuthentication no`), `ufw allow OpenSSH && ufw enable` (không cần mở 80/443 vì dùng Tunnel), bật `unattended-upgrades`, cài Docker Engine kèm compose plugin.
2. Chuẩn bị bí mật:
   - `cp .env.example .env && chmod 600 .env`, rồi điền mật khẩu bằng `openssl rand -hex 32` (dùng hex để không có ký tự phá URL).
   - Tạo bucket R2 riêng cho backup, kèm token chỉ có quyền trên bucket đó.
   - Cất `PGBACKREST_CIPHER_PASS` ở một nơi ngoài VPS.
3. `make up`: build image Postgres, chạy init (tạo role, DB, extension), Redis và phần monitoring.
4. `make stanza-create && make backup-check && make backup-full`. Cần làm ngay sau bước 3, vì trước khi có stanza thì `archive_command` sẽ lỗi và WAL dồn trên đĩa.
5. Chạy schema:
   - Khi đã có backend, `make up-app` sẽ tự chạy migration.
   - Trước đó có thể chạy tay: `docker compose exec -T postgres psql -U gn_owner -d goodneighbors < ../db/schema.sql`.
6. Grafana: `ssh -L 3000:localhost:3000 <vps>` rồi mở http://localhost:3000. Import các dashboard **9628** (PostgreSQL), **763** (Redis), **1860** (Node Exporter Full). Cấu hình Alerting gửi về Telegram hoặc Discord.

## Lịch sao lưu (crontab của user deploy)

```cron
0 3 * * 0   cd /opt/gn/deploy && make backup-full  >> /var/log/gn-backup.log 2>&1
0 3 * * 1-6 cd /opt/gn/deploy && make backup-diff  >> /var/log/gn-backup.log 2>&1
```
WAL được đẩy lên R2 liên tục, tối đa chậm 5 phút (`archive_timeout`), nên khôi phục được về bất kỳ thời điểm nào trong khoảng 4 bản full gần nhất.

**Tập khôi phục mỗi tháng** (sao lưu chưa từng khôi phục thử thì coi như chưa có):
```bash
# trên một VPS/container nháp, cùng image và cùng env PGBACKREST_*
pgbackrest --stanza=gn --delta --type=time --target="2026-12-01 10:00:00+00" restore
# khởi động Postgres, đếm dòng ở vài bảng, so với prod
```

## Đo hiệu năng

| Công cụ | Trả lời câu hỏi | Xem nhanh |
|---|---|---|
| `pg_stat_statements` | Query nào tốn thời gian nhất | `make top-queries` |
| `auto_explain` | Vì sao query > 500ms lại chậm (kế hoạch thực thi) | `make logs s=postgres` |
| `pg_wait_sampling` | Postgres đang chờ gì: lock, IO hay CPU | `make waits` |
| `pg_stat_user_tables` | fillfactor có tác dụng không (tỷ lệ HOT update) | `make hot-ratio`: `t_user_progress` nên đạt > 90% |
| `pgstattuple` | Bloat thật của bảng/index | `SELECT * FROM pgstattuple('t_user_progress');` |
| `pg_buffercache` | Bảng nào chiếm RAM cache | |
| postgres/redis/node exporter | Biểu đồ và cảnh báo (`prometheus/alerts.yml`) | Grafana |

JIT: PG 19 đã tắt mặc định, nên config không đặt gì. `pg_stat_kcache` sẽ thêm vào Dockerfile khi PGDG phát hành gói cho PG 19.

## Rủi ro đã biết
- **Một VPS là một điểm hỏng duy nhất.** Nếu máy chết, phải khôi phục từ R2 sang VPS mới: tốn khoảng 30–60 phút và mất tối đa 5 phút dữ liệu. Chấp nhận được ở giai đoạn soft launch. Khi qua Cổng C thì thêm một replica streaming.
- Các image monitoring đang dùng tag `latest` cho tiện. Trước khi lên prod, nên ghim phiên bản cụ thể.
