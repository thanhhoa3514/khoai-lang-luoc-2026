# Soft launch và từ điển sự kiện analytics — Good Neighbors (v0.1)

*28/11/2026 · Thiết kế game · Giai đoạn C của PRD mục 10 · Cổng A/B/C theo PRD mục 8 · Mọi con số là giả thuyết*

Tài liệu này gom mọi sự kiện analytics đang rải ở `design/01`–`06` về **một danh sách duy nhất**, và nói rõ mỗi cổng được tính bằng sự kiện nào. Sự kiện nào không có ở đây thì client không gửi.

## 0. Nguyên tắc

- **Analytics không đi qua backend của mình.** `db/db-design.md` đã chốt: Postgres chỉ lưu trạng thái, sự kiện đi pipeline riêng. Client gửi thẳng tới SDK analytics.
- **Đã chốt ngày 28/11/2026: Firebase Analytics + xuất sang BigQuery, kèm Firebase Crashlytics.**
  - Miễn phí ở quy mô soft launch.
  - Có sẵn retention, funnel và sự kiện doanh thu quảng cáo từ AppLovin MAX.
  - BigQuery cho phép viết SQL tính đúng từng cổng.
  - Crashlytics đo tỷ lệ phiên không crash cho cổng A.
  - Người dùng tự tạo tài khoản Google Cloud/Firebase. Bật xuất BigQuery có thể cần gắn thẻ thanh toán (Blaze); ở quy mô soft launch nằm trong hạn mức miễn phí (10 GB lưu trữ, 1 TB truy vấn mỗi tháng).
  - Nhãn quyền riêng tư trên App Store khai báo: "Usage Data" và "Diagnostics", gắn với ID ẩn danh, không dùng để theo dõi (tracking).
- **Không gửi dữ liệu cá nhân:** không email, không tên, không Apple ID. Dùng `user_id` ẩn danh của server (UUID). Không cần ATT để gửi sự kiện (không dùng IDFA cho analytics).
- **Tên sự kiện:** `snake_case`, động từ ở cuối (`level_complete`). Tối đa 25 tham số mỗi sự kiện (giới hạn của Firebase).

## 1. Tham số chung (gắn vào mọi sự kiện)

| Tham số | Ví dụ | Ghi chú |
|---|---|---|
| `user_id` | UUID | Từ `/v1/auth/anonymous`. Đặt làm user ID của SDK |
| `app_build` | `1.0.3 (57)` | |
| `highest_level` | 42 | |
| `segment` | `curated` / `S1` / `S2` / `S3` | Theo `01-level-roadmap.md` mục 5.1 |
| `is_plus`, `has_remove_ads` | true/false | |
| `exp_*` | `exp_auto_hint_delay=B` | Lấy từ `experiments` mà `/v1/bootstrap` trả về. Đặt làm user property, không lặp ở từng sự kiện |
| `days_since_install` | 0 | Để tính retention theo ngày cài |

## 2. Từ điển sự kiện

### 2.1 Vòng đời và FTUE (`03-ftue-l1-10.md`)
| Sự kiện | Khi nào | Tham số riêng |
|---|---|---|
| `app_first_open` | Lần mở đầu tiên | — |
| `session_start` | Mỗi phiên (app vào foreground sau ≥ 30 giây ở background) | — |
| `first_drag` | Lần kéo cư dân đầu tiên trong đời | `ms_since_first_open` |
| `att_prompt_result` | Sau hộp thoại ATT | `result`: authorized / denied |
| `push_prompt_result` | Sau hộp thoại thông báo | `result` |
| `apple_link` | Liên kết Sign in with Apple xong | `highest_level` |

### 2.2 Level (`01-level-roadmap.md` mục 8, `05-puzzlecore-hints.md` mục 7)
| Sự kiện | Khi nào | Tham số riêng |
|---|---|---|
| `level_start` | Mở level | `level_ref`, `score`, `tmax`, `grid` |
| `level_complete` | Giải xong | `level_ref`, `solve_ms`, `hints_t1`, `hints_t2`, `hints_t3`, `undos`, `items_used`, `auto_hint_shown`, `skipped` |
| `level_quit` | Rời level chưa xong (về bản đồ hoặc app vào background > 5 phút) | `level_ref`, `elapsed_ms`, `placed` |
| `hint_used` | Mỗi lượt gợi ý | `tier`, `technique`, `rule`, `level_ref`, `board_inconsistent`, `source` (free / item / ad / plus / tutorial) |
| `hint_next_move` | Nước đi ngay sau gợi ý bậc 3 | `correct` (true/false) |
| `item_used` | Dùng `smart_pencil`, `check_mistakes`, `skip_level` | `item`, `source` (wallet / ad), `level_ref` |

### 2.3 Kinh tế và kiếm tiền (`02-item-economy.md` mục 9)
| Sự kiện | Khi nào | Tham số riêng |
|---|---|---|
| `rewarded_offer_shown` | Nút ad hiện ra | `unlock`: tier2 / tier3 / check / skip |
| `rewarded_completed` | Xem hết ad | `unlock`, `revenue_usd` |
| `interstitial_shown` | Quảng cáo xen kẽ hiện | `level_ref`, `revenue_usd` |
| `ad_impression` | Mỗi lượt hiển thị (MAX gửi doanh thu theo từng lượt) | chuẩn của Firebase cho doanh thu quảng cáo |
| `paywall_shown` | Paywall Plus hiện | `trigger` |
| `offer_starter_shown` | Chào gói starter | `trigger` |
| `purchase_complete` | `/v1/billing/verify` trả về thành công | `product_id`, `price_usd`, `is_trial` |
| `wallet_snapshot` | 1 lần/ngày, lúc mở app | số dư từng `item_type` |

### 2.4 Daily (`06-daily-share-streak.md` mục 8)
| Sự kiện | Khi nào | Tham số riêng |
|---|---|---|
| `daily_start` | Mở đề Daily | `daily_n`, `is_archive` |
| `daily_complete` | Giải xong | `daily_n`, `solve_ms`, `hints`, `mistakes`, `streak`, `is_archive` |
| `daily_share` | Bấm Share | `daily_n` |
| `streak_broken` | Lần mở app đầu tiên sau khi streak đứt | `lost_streak`, `max_streak` |
| `push_open` | Mở app từ thông báo | `copy_id` |

### 2.5 Nhân vật (`04-characters.md` mục 7)
| Sự kiện | Khi nào | Tham số riêng |
|---|---|---|
| `npc_favorite_vote` | Trả lời khảo sát sau L30 | `npc_id` |

**Tổng: 26 sự kiện.** Tên trong các tài liệu 01–06 đã khớp với danh sách này.

## 3. Cổng tính bằng gì

| Cổng | Chỉ số | Công thức (trên nhóm người cài theo ngày) |
|---|---|---|
| **A** | D1 ≥ 38% | người có `session_start` ở `days_since_install = 1` / người có `app_first_open` |
| **A** | ≥ 70% hoàn thành L10 | người có `level_complete` L10 trong 7 ngày đầu / người có `app_first_open` |
| **A** | Phiên không crash ≥ 99,5% | Firebase Crashlytics |
| **B** | D7 ≥ 14% | như D1, với `days_since_install = 7` |
| **B** | ≥ 3 phiên/ngày | trung bình số `session_start` mỗi người hoạt động mỗi ngày |
| **B** | ≥ 25% DAU xem ≥ 1 rewarded ad | người có `rewarded_completed` trong ngày / DAU |
| **C** | Doanh thu D30 ≥ 100% chi phí mua người | (Σ `ad_impression.revenue` + Σ `purchase_complete.price_usd` × 0,85, đã trừ hoàn tiền) / chi tiêu quảng cáo, theo nhóm creative và thị trường |

**Cổng C chỉ đo khi đã chi tiền mua người** (giai đoạn C4 ở mục 4). Khi chưa chạy quảng cáo, chỉ theo dõi doanh thu/người để chuẩn bị.

**Cỡ mẫu khi đi đường 0 đồng:** người chơi đến tự nhiên ít, nên đo cổng bằng mẫu nhỏ và kết luận theo 3 mức:

| Mẫu | Sai số D1 (95%) | Kết luận |
|---|---|---|
| ≥ 400 lượt cài | khoảng ±5 điểm % | **Trượt rõ** khi D1 < 30% hoặc hoàn thành L10 < 55%: sửa ngay, không chờ thêm |
| ≥ 400 lượt cài | | **Đạt sơ bộ** khi D1 ≥ 38% và hoàn thành L10 ≥ 70% |
| Ở giữa hai mức trên | | Tiếp tục gom người chơi, chưa kết luận |
| ≥ 2.500 lượt cài | khoảng ±2 điểm % | Kết luận chắc chắn. Chỉ cần trước khi chi tiền lớn |

## 4. Kế hoạch soft launch: đi đường 0 đồng trước

Đã chốt ngày 28/11/2026: **không chi tiền quảng cáo cho tới khi đạt cổng A.** Lý do: nếu FTUE còn lỗi thì tiền quảng cáo chỉ mua về người cài rồi bỏ. Chi phí bắt buộc duy nhất là tài khoản Apple Developer (99 USD/năm).

| Giai đoạn | Chi phí | Việc | Qua khi |
|---|---|---|---|
| **C0 · thử kỹ thuật** | 0 | TestFlight nội bộ và bạn bè, ~20–50 người. Kiểm từng sự kiện ở mục 2 có tới BigQuery đúng tham số | Crash-free ≥ 99,5%, đủ 26 sự kiện |
| **C1 · cổng A sơ bộ** | 0 | **TestFlight công khai** (link mời, tối đa 10.000 người). Mời qua cộng đồng: Reddit (r/puzzles, r/iosgaming, r/TestFlight), Discord về puzzle, nhóm Facebook giải đố, bạn bè | ≥ 400 người chơi, "đạt sơ bộ" cổng A (mục 3) |
| **C2 · lên App Store, tự nhiên** | 0 | Phát hành **ở mọi nước được phép** (đã chốt 28/11/2026, xem mục 4.1). Chạy ASO, chia sẻ Daily, và tự đăng video ngắn có nhân vật lên TikTok/Instagram/YouTube Shorts. Cổng chỉ tính trên nhóm nước nói tiếng Anh (Mỹ, Canada, Anh, Úc, New Zealand) | Cổng A và B "đạt sơ bộ" trên nhóm tiếng Anh |
| **C3 · thử hook miễn phí** | 0 | Đăng đều ~5 video/tuần theo 4 họ hook ở `04-characters.md` mục 5. Lượt xem và lượt bấm link là tín hiệu rẻ để biết hook nào đáng chi tiền sau này | Có ít nhất 1–2 hook nổi bật so với phần còn lại |
| **C4 · mở ngân sách nhỏ** | Cần bạn duyệt | Chỉ khi C1–C3 đạt. Bắt đầu với Apple Search Ads vài trăm USD để đo CPI thật, rồi mới tính TikTok/Meta. Đo cổng C ở giai đoạn này | Đạt cổng C ở ít nhất một nhóm creative |

### 4.1 Phát hành rộng: điều kiện và ngoại lệ

Mở rộng giúp gom người chơi nhanh hơn khi không có ngân sách. Đổi lại:
- Game chỉ có tiếng Anh. Người chơi không đọc được tiếng Anh sẽ bỏ sớm và làm số liệu xấu đi, nên **mọi cổng chỉ tính trên nhóm nước nói tiếng Anh**. Các nước khác chỉ theo dõi.
- Bản đầu còn lỗi sẽ nhận đánh giá thấp ở cả Mỹ. Khi ra bản đã sửa, dùng tùy chọn đặt lại điểm sao của App Store Connect.
- Mất cơ hội đề cử Apple feature "game mới" ở Mỹ. Chấp nhận, vì người chơi sớm quan trọng hơn.

**Trước khi bật các khu vực sau phải làm xong:**

| Khu vực | Cần gì | Nếu chưa làm |
|---|---|---|
| EU, khối EEA, Anh, Thụy Sĩ | **CMP (hộp thoại đồng ý quảng cáo theo GDPR).** Dùng "Terms and Privacy Policy Flow" của AppLovin MAX (bên dưới là Google UMP): tạo thông điệp GDPR trong mục Privacy & messaging của AdMob, bật flow khi khởi tạo SDK trong app, kèm link chính sách quyền riêng tư (`GET /privacy` do backend phát). Thời điểm hiện: `03-ftue-l1-10.md` mục 2. Anh cũng cần, vì có luật riêng giống GDPR | Tắt các nước này |
| EU | Khai báo "trader status" theo luật DSA trong App Store Connect: **đã xong** (tài khoản developer đã khai báo, 28/11/2026) | — |

**Không phát hành** (cần giấy phép game của nhà nước, Apple chặn nếu thiếu):
- **Trung Quốc đại lục:** cần giấy phép (ISBN) cho game.
- **Việt Nam:** game có kết nối mạng và thanh toán cần giấy phép phát hành game G1.

Hai điểm này cần kiểm lại với quy định mới nhất trước khi phát hành. Các nước còn lại bật hết trong App Store Connect (Pricing and Availability).

- **Không qua cổng A sau 2 lần sửa FTUE:** quay lại `03-ftue-l1-10.md` dựa trên funnel. Điều kiện dừng hẳn hoặc đổi vỏ theo PRD mục 8.
- Mời người chơi qua cộng đồng thì **nói thật đây là bản thử**, không đăng bài giả làm người chơi, không đổi quà lấy đánh giá (trái quy định của App Store).
- Người chơi đến từ cộng đồng puzzle thường giỏi hơn người chơi đại trà, nên số liệu cổng A có thể **đẹp hơn thực tế**. Khi mở ngân sách ở C4, phải đo lại cổng A trên người chơi mua về.

## 5. Thứ tự A/B

Chạy **lần lượt**, mỗi thử nghiệm đủ mẫu mới sang cái sau. Ưu tiên cái ảnh hưởng tới cổng đang đo.

**Khi đi đường 0 đồng, mẫu nhỏ chỉ đủ cho 1–2 thử nghiệm đầu** (cần khoảng 400 người mỗi nhóm để thấy chênh lệch 8–10 điểm %). Thử nghiệm 3–6 để tới C4.

| # | Thử nghiệm | Key | Chỉ số chính | Nguồn |
|---|---|---|---|---|
| 1 | Gợi ý tự sáng sau 8 giây hay 15 giây | `exp.auto_hint_delay` | Hoàn thành L10 | `03` mục 6 |
| 2 | Có thoại "khó chịu" hay không ở L2–9 | `exp.npc_annoyed_lines` | Hoàn thành L10, `auto_hint_shown` | `04` mục 7 |
| 3 | Mở Daily ở L12 hay L8 | `exp.daily_unlock_level` | D1, D7 | `03` mục 6 |
| 4 | Hỏi ATT sau L10 hay sau L20 | `exp.att_timing` | Tỷ lệ đồng ý, doanh thu quảng cáo/người | `03` mục 6 |
| 5 | `remove_ads` 4,99 hay 6,99 USD | `exp.remove_ads_price` | Doanh thu/người | `02` mục 5 |
| 6 | Trọng số luật đặc trưng 0 hay 0,6 | `exp.npc_signature_weight` | Tỷ lệ `level_complete` ở S1 | `04` mục 4 |

Nhóm A/B do server chia (`hash(user_id + salt) % 100`, đã có trong `internal/remoteconfig`) và trả về trong `/v1/bootstrap`.

## Câu hỏi cần bạn chốt
Đã chốt:
- Đi đường 0 đồng trước, chỉ mở ngân sách ở C4 khi đạt cổng A.
- Analytics dùng Firebase Analytics + BigQuery + Crashlytics.
- C2 phát hành ở mọi nước được phép, trừ các nước ở mục 4.1. Cổng tính trên nhóm nước nói tiếng Anh.

Còn cần bạn quyết (việc ra bên ngoài):
1. **Ngân sách ở C4:** chỉ hỏi lại khi đã tới đó.

## Backend cần làm
- Không nhận sự kiện analytics.
- **Trang pháp lý do backend phát** (không làm website riêng): `GET /privacy`, `GET /terms`, `GET /support`, là HTML tĩnh nhúng vào binary Go (`embed`), trên tên miền API hiện có. App Store Connect cần link Privacy Policy và Support URL; CMP của AppLovin MAX cần link Privacy Policy. Nội dung và yêu cầu chi tiết ở `08-legal-pages.md`.
- **`/v1/bootstrap` đang bỏ `experiments` khi ETag không đổi** (`internal/bootstrap/service.go`). Client phải lưu lại nhóm A/B từ lần trước. Gemini xác nhận đây là hành vi đúng, và ETag có đổi khi nhóm A/B của người dùng đổi.
- Tạo sẵn các key thử nghiệm ở mục 5 trong `t_config_dynamic` với `kind = 'experiment'` khi bắt đầu C2.
- Không cần đổi schema.
