# Daily, chia sẻ và streak — Good Neighbors (v0.1)

*28/11/2026 · Thiết kế game · Mục tiêu: thói quen hằng ngày (D7, cổng B) và kênh organic (PRD mục 5.6, 7.3) · Mọi con số là giả thuyết*

Độ khó Daily theo thứ trong tuần và các bảo vệ cho người mới nằm ở `design/01-level-roadmap.md` mục 6. Cách server tính streak nằm ở `db/db-design.md` (`t_puzzle_daily_record`). Tài liệu này mô tả trải nghiệm.

## 0. Mục tiêu

- **Daily là lý do mở app mỗi ngày**, kể cả khi người chơi không muốn chơi level thường.
- **Chỉ số (giả thuyết):**
  - ≥ 40% DAU chơi Daily (trong số người đã qua L12);
  - người chơi Daily có D7 cao hơn người không chơi ít nhất 1,5 lần;
  - ≥ 3% lượt hoàn thành Daily bấm chia sẻ.
- **Không tạo áp lực.** Streak để vui, không để dọa. Không bán gì để giữ streak.

## 1. Luật chơi

- **Mỗi ngày một đề, giống nhau với mọi người trên thế giới theo ngày địa phương** (kiểu Wordle). Đề mới lúc 00:00 giờ máy.
- **Số thứ tự đề:** `#N`, N = số ngày từ ngày ra mắt (`daily.epoch_date` trong remote config). Dùng trên thẻ chia sẻ.
- **Gợi ý trong Daily:** dùng được bậc 1, 2, 3 và `check_mistakes`, chung hạn mức bậc 1 với chế độ thường. Mọi lượt gợi ý đều hiện trên thẻ chia sẻ. Không có `skip_level`, không có quảng cáo xen kẽ.
- **Một lần duy nhất mỗi ngày:** giải xong thì khóa đề. Có thể xem lại tòa nhà đã giải, không chơi lại.
- **Không có thua:** không giới hạn thời gian, không giới hạn số lần sai. Số lần đặt sai chỉ là thống kê (`mistakes`).

## 2. Streak

| Thứ | Thiết kế | Lý do |
|---|---|---|
| Tăng streak | Hoàn thành Daily của ngày hôm đó (`streak_eligible` do server quyết) | Có dùng gợi ý vẫn tính. Streak thưởng cho thói quen, không thưởng cho trình độ |
| Đóng băng | **Tự động**, 1 lần mỗi tuần ISO, đúng như logic server đã có. Lịch hiện bông tuyết ở ngày được đóng băng | Người chơi không phải nhớ bật |
| Mua hoặc xem ad để cứu streak | **Không có** | Bán sự sợ mất streak là gây áp lực, trái nguyên tắc PRD |
| Đứt streak | Một câu nhẹ: "New streak starts today. Your best is still 23." | Giữ `max_streak` để người chơi không thấy mất hết |
| Chơi muộn khi offline | Nộp trong 72 giờ vẫn tính (đã có trong server) | Đi máy bay, mất mạng không bị phạt |

**Mốc streak** (quà làm đẹp, không phải vật phẩm, để không làm lệch kinh tế ở `02-item-economy.md`):

| Mốc | Quà | `cosmetic_type` |
|---|---|---|
| 7 ngày | Khung avatar "Good neighbor" | `avatar_frame` |
| 30 ngày | Hiệu ứng hoàn thành "Lanterns" | `complete_fx` |
| 100 ngày | Theme tòa nhà "Starlight" (Walt thiết kế) | `building_theme` |
| 365 ngày | Khung avatar vàng | `avatar_frame` |

Mốc tính theo `max_streak`, nên streak đứt rồi đạt lại cũng không nhận hai lần. Quà tuần cho người hoàn thành ≥ 5 Daily (1 `hint`) giữ nguyên như `02-item-economy.md`.

## 3. Màn hình sau khi giải xong

Thứ tự từ trên xuống:
1. Tòa nhà sáng đèn, cư dân của đề hôm nay nói câu ăn mừng.
2. **Thời gian, số gợi ý, streak** (🔥 12).
3. **"Nhanh hơn X% người chơi hôm nay"**: chỉ hiện khi ngày đó có ≥ 100 lượt giải (`daily.percentile_min_solves`), lấy từ `GET /v1/daily/{date}/stats`. Ít người hơn thì con số dễ gây hiểu lầm.
4. Nút **Share** (lớn) và **đếm ngược tới đề ngày mai**.
5. Lịch tháng có dấu các ngày đã giải. Ngày cũ chưa giải dẫn vào kho đề (mục 5).

**Không có bảng xếp hạng toàn cầu.** Dễ bị gian lận, và tạo áp lực cho người chơi 30–55 tuổi chơi để thư giãn. Phần trăm là đủ.

## 4. Thẻ chia sẻ

```
Good Neighbors #142 🏠
⏱ 2:41  💡 1
🟩🟩🟩🟩
🟩🟨🟩⬜
🟩🟩🟧🟩
🔥 12
apps.apple.com/app/id<APP_ID>
```

- **Mỗi ô là một căn hộ**, xếp theo tầng (tầng trên cùng ở dòng đầu, như nhìn tòa nhà):
  - 🟩 đặt đúng ngay lần đầu;
  - 🟧 có đổi chỗ trước khi đúng (đặt sai rồi hoàn tác);
  - 🟨 đặt nhờ gợi ý bậc 2;
  - ⬜ căn trống.
- **Không lộ đáp án:** không có tên cư dân, không có luật. Người khác chỉ thấy hình dạng tòa nhà và độ "vất vả".
- **Link:** link App Store của game (`apps.apple.com/app/id<APP_ID>`). Không làm website riêng, không cần tên miền hay Universal Link. Không chứa ID người chơi.
- Chia sẻ qua share sheet của iOS dạng **chữ** (dán được vào mọi app chat), không phải ảnh. Bản ảnh để sau, nếu dữ liệu cho thấy cần.

## 5. Kho đề cũ

| Ai | Được chơi |
|---|---|
| Mọi người | **2 ngày gần nhất** đã lỡ (hôm qua, hôm kia), miễn phí. Không tính streak |
| Plus | Toàn bộ đề từ ngày ra mắt. Không tính streak |

- **Lý do có 2 ngày miễn phí:** người lỡ một hôm vẫn muốn "bắt kịp", và đó là lúc họ hiểu giá trị của kho đề. Mở thêm từ ngày thứ 3 trở về trước là chỗ hiện paywall `daily_archive` (`02-item-economy.md` mục 6).
- Chơi kho đề ghi `is_archive = true` (đã có trong schema).

## 6. Thông báo nhắc

- **19h giờ địa phương**, chỉ khi hôm đó chưa giải Daily, tối đa 1 lần/ngày (server đã có `last_streak_push_date`).
- Câu thông báo xoay vòng theo nhân vật (`push.copy` ở `03-ftue-l1-10.md`). Khi streak ≥ 3 dùng nhóm câu `streak_at_risk`, giọng nhẹ nhàng:
  - "Your 12-day streak is waiting. Mabel saved you a seat."
- **Tự giảm khi bị lờ:** 3 ngày liền không mở app sau thông báo thì chuyển sang 1 lần/tuần. Mở lại app thì quay về hằng ngày. Người chơi tắt được trong Cài đặt.

## 7. Remote config

```json
"daily.epoch_date": "2027-03-01",
"daily.percentile_min_solves": 100,
"daily.archive_free_days": 2,
"daily.streak_milestones": { "7": { "cosmeticType": "avatar_frame", "cosmeticId": "frame_good_neighbor" },
                             "30": { "cosmeticType": "complete_fx", "cosmeticId": "fx_lanterns" },
                             "100": { "cosmeticType": "building_theme", "cosmeticId": "theme_starlight" },
                             "365": { "cosmeticType": "avatar_frame", "cosmeticId": "frame_gold" } },
"push.copy": { "streak_reminder": { "en": ["..."] }, "streak_at_risk": { "en": ["Your {streak}-day streak is waiting. Mabel saved you a seat."] } },
"push.ignore_backoff": { "ignored_days": 3, "fallback_interval_days": 7 }
```

`daily.epoch_date` là giả định, chốt khi có ngày ra mắt.

## 8. Đo lường

| Chỉ số | Mục tiêu | Sự kiện |
|---|---|---|
| Tỷ lệ DAU (đã qua L12) chơi Daily | ≥ 40% | `daily_start`, `daily_complete` |
| D7 của người chơi Daily so với người không chơi | ≥ 1,5 lần | nhóm theo `daily_complete` trong D0–D2 |
| Tỷ lệ chia sẻ | ≥ 3% lượt hoàn thành | `daily_share` |
| Lượt cài từ link chia sẻ | Theo dõi | Không đo trực tiếp được (link App Store thường). Ước lượng bằng số lượt cài tự nhiên so với số `daily_share` |
| Đứt streak rồi bỏ game | Theo dõi. Cao thì xem lại câu "đứt streak" | `streak_broken` + không quay lại trong 7 ngày |

## Câu hỏi cần bạn chốt
Đã tự chốt theo ủy quyền, ưu tiên người chơi:
- Không bán và không dùng ad để cứu streak.
- Không có bảng xếp hạng toàn cầu.
- Kho đề: 2 ngày gần nhất miễn phí, còn lại thuộc Plus.

Không làm website (người dùng chốt 28/11/2026: chỉ có app và backend). Link chia sẻ là link App Store.

## Backend cần làm
- **Quà mốc streak:** khi tính lại streak lúc nộp Daily, nếu `max_streak` chạm một mốc trong `daily.streak_milestones` thì cấp cosmetic vào `t_inventory_cosmetic` với `source = 'reward'`. Idempotent nhờ PK `(user_id, cosmetic_type, cosmetic_id)`.
- **Lấy đề cũ:** cần endpoint trả đề của một ngày đã qua, ví dụ `GET /v1/daily/{date}`. Ngày trong 2 ngày gần nhất thì ai cũng lấy được, cũ hơn thì cần entitlement `plus`. Hiện chưa thấy endpoint này trong `internal/app/routes.go`. Nếu bootstrap đã trả sẵn đề hôm qua/hôm kia thì chỉ cần thêm phần cho Plus.
- **Thông báo:** thêm nhóm câu `streak_at_risk` (streak ≥ 3) và giảm tần suất khi bị lờ (`push.ignore_backoff`). Theo dõi "bị lờ" bằng `last_active_at` so với `last_streak_push_date`.
- Không cần đổi schema: `t_inventory_cosmetic` đã có PK `(user_id, cosmetic_type, cosmetic_id)` (đã đối chiếu `backend/migrations/00001_init.sql`).
