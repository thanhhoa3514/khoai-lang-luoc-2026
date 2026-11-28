ARG PG_MAJOR=19
FROM postgres:${PG_MAJOR}
ARG PG_MAJOR

# Image chính thức (Debian) đã cấu hình repo PGDG => cài thẳng gói đúng bản major.
#  - pgbackrest       : sao lưu + WAL archive lên R2 (hỗ trợ PG 19 từ bản 2.59)
#  - pg_wait_sampling : lấy mẫu wait event theo thời gian (query đang chờ lock/IO/CPU gì)
# Thêm sau khi PGDG có bản cho PG 19: postgresql-${PG_MAJOR}-pg-stat-kcache (CPU/IO thật theo query)
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        pgbackrest \
        "postgresql-${PG_MAJOR}-pg-wait-sampling"; \
    rm -rf /var/lib/apt/lists/*; \
    mkdir -p /var/spool/pgbackrest /var/log/pgbackrest /tmp/pgbackrest; \
    chown -R postgres:postgres /var/spool/pgbackrest /var/log/pgbackrest /tmp/pgbackrest
