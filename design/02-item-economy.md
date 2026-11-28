# Kinh tế vật phẩm — Good Neighbors (v0.1)

*28/11/2026 · Thiết kế game · Dựa trên PRD mục 5.4 và 6, `db/db-design.md` mục 9, `design/01-level-roadmap.md` · Mọi con số là giả thuyết, hiệu chỉnh sau soft launch*

## 0. Trả lời nhanh: chỉ một gói Plus

Chỉ có **một quyền lợi `plus`, bán theo hai kỳ hạn** (tháng và năm), trong một subscription group của App Store. Không chia bậc (Plus/Pro), và không có gói tuần.

| Lựa chọn | Quyết định | Lý do |
|---|---|---|
| Số bậc thuê bao | **1** | Game thư giãn, nội dung đơn giản. Hai bậc buộc người chơi so sánh quyền lợi, làm giảm tỷ lệ chuyển đổi. Thêm nữa, mỗi bậc phải có quyền lợi riêng, nghĩa là phải khóa thêm thứ gì đó, trái nguyên tắc "không bán lợi thế ép buộc" |
| Gói tuần | **Không** | Đối tượng 30–55 tuổi nhạy cảm với cảm giác bị "gài". Gói tuần hay bị đánh giá 1 sao và dễ bị Apple soi khi review. Doanh thu thuê bao của game puzzle chủ yếu đến từ gói năm |
| Dùng thử | **7 ngày, chỉ gói năm** | Đẩy người chơi về gói năm (rẻ hơn khoảng 48% so với 12 tháng). Gói tháng là lựa chọn cho người không muốn cam kết |
| Mở rộng sau | Có thể làm | Có thể thêm bậc *cùng subscription group* mà không đổi schema, vì `entitlement_key` mới chỉ là một dòng config. Chỉ làm khi số liệu cho thấy có nhóm sẵn sàng trả nhiều hơn |

`remove_ads` (mua một lần) vẫn giữ, làm **bậc thang giá** cho người ghét thuê bao. Không coi nó là bậc Plus thứ hai.

## 1. Nguyên tắc cân bằng

1. **Không bao giờ bí mà không có lối ra miễn phí.** Ở mọi level luôn có ít nhất một cách mở gợi ý không tốn tiền: gợi ý bậc 1 trong hạn mức, hoặc xem rewarded ad để mở bậc 2 hay bậc 3.
2. **Rewarded ad chỉ mở một lần dùng ngay, không cộng vào ví.** Nhờ đó không cần xác thực S2S, đồng thời gian lận quảng cáo không làm phình số dư. Câu hỏi mở số 1 trong `db/db-design.md` vì vậy được trả lời là *không cần*. Ví chỉ được nạp từ: IAP, thuê bao, và quà theo level hoặc theo tuần.
3. **Bán việc "được dạy", không bán "qua màn".** Gợi ý bậc 3 (giải thích bằng lời) dễ tiếp cận nhất: một ad, hoặc không giới hạn với Plus. `skip_level` là lối thoát cuối cùng, bị giới hạn chặt và không có trong Daily.
4. **Hoàn tác luôn miễn phí và không giới hạn.** PRD mục 6 có nhắc "hoàn tác thêm bằng rewarded ad"; tài liệu này **bỏ** ý đó, vì giới hạn hoàn tác là trừng phạt người thử sai, trái nguyên tắc 2 của PRD.
5. **Không có tiền tệ.** Mọi IAP cộng thẳng vật phẩm cụ thể.

## 2. Vật phẩm và lúc xuất hiện

| `item_type` | Tác dụng | Lực | Xuất hiện (theo `01-level-roadmap.md`) | Dùng trong Daily |
|---|---|---|---|---|
| (không phải vật phẩm) gợi ý bậc 1 | Làm sáng luật hoặc cư dân liên quan | Yếu | L3 | Có, tính vào lưới chia sẻ |
| `hint` (gợi ý bậc 2) | Chỉ một căn hộ đặt được ngay | Mạnh | L15, tặng 3 | Có, tính vào lưới chia sẻ |
| (không phải vật phẩm) gợi ý bậc 3 | Giải thích bằng lời bước suy luận tiếp theo | Dạy | L22, lần đầu miễn phí | Có |
| `check_mistakes` | Chỉ ra cư dân đặt sai so với lời giải | Mạnh | L30, tặng 2 | Có, tính là 1 gợi ý |
| `smart_pencil` | Tự ghi chú mọi căn không thể ở cho 1 cư dân | Trung bình | L40, tặng 2 | Có |
| `skip_level` | Bỏ qua level, tòa nhà vẫn sáng nhưng không có huy hiệu "tự giải" | Thoát | L61 | **Không** |

Trước L61 người chơi vẫn được tặng vật phẩm, nhưng **level nào cũng giải được mà không cần chúng**. Quà ở đây chỉ để dạy cách dùng.

## 3. Nguồn và đích

| Vật phẩm | Nguồn miễn phí (vào ví) | Rewarded ad (dùng ngay) | IAP và thuê bao | Đích |
|---|---|---|---|---|
| Gợi ý bậc 1 | **3 lần/ngày** (`hint_free_used`). Plus: không giới hạn | — | — | Dùng |
| `hint` | 3 ở L15; 1 ở mỗi tòa đặc biệt (level 9 của mỗi phố); 1 cho mỗi tuần hoàn thành ≥ 5 Daily | 1 ad = 1 gợi ý bậc 2 **khi ví = 0** | `hints.10`, `hints.35`, toolkit, `remove_ads` (+5), starter | Dùng |
| Gợi ý bậc 3 | Lần đầu ở L22 | 1 ad = 1 lần | Plus: không giới hạn | Dùng |
| `check_mistakes` | 2 ở L30 | 1 ad = 1 lần **khi ví = 0** | toolkit, starter, Plus +5/tháng | Dùng |
| `smart_pencil` | 2 ở L40 | — (giữ làm giá trị riêng của IAP và Plus) | toolkit, starter, Plus +5/tháng | Dùng |
| `skip_level` | — | 1 ad = 1 lần, **tối đa 1 lần/ngày**, chỉ sau khi đã dùng ≥ 1 gợi ý ở level đó | toolkit, starter | Dùng |

**Giới hạn rewarded ad** (giữ eCPM và tránh cảm giác "game toàn quảng cáo"):
- Mỗi level tối đa **3 lượt xem ad**, mỗi ngày tối đa **12 lượt**. Hết lượt thì nút ad đổi thành nút IAP hoặc Plus.
- Quảng cáo xen kẽ **không hiện trong 90 giây sau** khi người chơi vừa xem rewarded ad, để không bị dội hai quảng cáo liền nhau.
- Thứ tự gợi ý trên nút ? luôn là: bậc 1 (nếu còn lượt) → bậc 3 → bậc 2. Đẩy người chơi về "được dạy" trước "được chỉ".

## 4. Mô phỏng ví của người không trả tiền (giả thuyết)

Giả định: chơi **8 level/ngày** (khoảng 3 phiên × 2–3 level), **4 Daily/tuần**.

| Phân khúc | Nhu cầu gợi ý bậc 2 mỗi level | Nhu cầu/ngày | Nguồn miễn phí/ngày | Thiếu hụt/ngày | Bù bằng |
|---|---|---|---|---|---|
| L15–60 | 0,10 | 0,8 | 0,8 (quà tòa đặc biệt) + quà tặng một lần | ≈ 0 | — |
| S1 (L61–150) | 0,25 | 2,0 | 0,8 + 0,1 (quà tuần) | ≈ 1,1 | Khoảng 1 ad, hoặc bậc 1 và bậc 3 |
| S2 (L151–300) | 0,45 | 3,6 | 0,9 | ≈ 2,7 | Khoảng 2–3 ad |

Đọc bảng:
- **Trước L61 hầu như không cần ad.** Người chơi học mà không bị nhắc mua, phù hợp cổng A.
- **Từ S1 trung bình khoảng 1–3 ad/ngày** cho người cần gợi ý. Con số này đủ để chạm cổng B (≥ 25% DAU xem ≥ 1 rewarded ad/ngày), vì ad xuất phát từ nhu cầu thật chứ không bị ép.
- **Ví không nên phình ra.** Trung vị số dư `hint` của người không trả tiền nên **≤ 5**. Nếu vượt 15 thì nguồn miễn phí đang quá hào phóng, làm mất lý do mua.

## 5. Danh mục IAP (bản cân lại)

Giá tham chiếu để so: 1 `hint` ≈ 0,20 USD (theo `hints.10`), `check_mistakes` ≈ 0,20, `smart_pencil` ≈ 0,15, `skip_level` ≈ 0,40.

| product_id | Loại | Cấp | Giá thử | Giá trị danh nghĩa | Thay đổi |
|---|---|---|---|---|---|
| `{bundle}.hints.10` | consumable | 10 hint | 1,99 | 2,00 | giữ (gói neo giá) |
| `{bundle}.hints.35` | consumable | 35 hint | 4,99 | 7,00 | giữ, gắn nhãn "Phổ biến" |
| `{bundle}.toolkit` | consumable | **25 hint + 10 smart_pencil + 10 check_mistakes + 5 skip_level** | 6,99 | 10,50 | **tăng lượng**: bản cũ (10+5+5+3) chỉ trị giá 4,95, rẻ hơn khi mua lẻ |
| `{bundle}.starter` | consumable, **1 lần/tài khoản** | 15 hint + 3 smart_pencil + 3 check_mistakes + 1 skip_level | 2,99 | 4,90 | **mới**. Chỉ chào một lần sau L40 hoặc ngay sau lần đầu hết lượt ad trong ngày, hết hạn sau 48 giờ |
| `{bundle}.remove_ads` | non_consumable | Tắt quảng cáo xen kẽ + 5 hint | 4,99 | — | giữ; A/B với 6,99 |
| `{bundle}.theme.{id}` | non_consumable | Theme tòa nhà | 1,99 | — | giữ |
| `{bundle}.plus.monthly` | auto_renewable | `plus` | 3,99/tháng | — | giữ |
| `{bundle}.plus.yearly` | auto_renewable | `plus`, dùng thử 7 ngày | 24,99/năm | — | giữ |

`remove_ads` **không tắt rewarded ad**, vì đó là lựa chọn của người chơi. Paywall phải ghi rõ điều này để không bị đánh giá 1 sao.

## 6. Quyền lợi của Plus (bản cân lại)

| Quyền lợi | Trước | Đề xuất |
|---|---|---|
| Không quảng cáo xen kẽ | ✓ | ✓ |
| Gợi ý bậc 3 không giới hạn | ✓ | ✓ |
| Kho Daily cũ | ✓ | ✓ |
| Gợi ý bậc 1 không giới hạn | — | **✓ mới** (rẻ cho mình, nhưng người chơi cảm nhận rõ) |
| Vật phẩm mỗi tháng (`subscription_grant`) | 5 smart_pencil | **5 smart_pencil + 5 check_mistakes** |
| Gợi ý bậc 2 không giới hạn | — | **Không**: giữ `hint` làm mặt hàng IAP, và bậc 3 đã đủ giúp người chơi không bị bí |

**Khi nào hiện paywall Plus** (tối đa 1 lần mỗi phiên, không bao giờ giữa level):
1. Sau lần thứ 3 dùng gợi ý bậc 3 bằng ad (từ L22).
2. Khi bấm vào kho Daily cũ.
3. Sau khi hoàn thành L50, cùng lúc ăn mừng khu phố đầu tiên. Đây là lúc người chơi gắn bó nhất.
4. Màn "hết lượt ad hôm nay": hiện Plus và `hints.35` cạnh nhau.

## 7. Hoàn tiền và các trường hợp biên

- **Hoàn tiền:** thu hồi vật phẩm đã cấp, số dư trừ tối đa về 0 (giữ nguyên `db/db-design.md`). Người đã dùng hết vật phẩm không bị âm.
- **Plus hết hạn:** vật phẩm đã nhận từ `subscription_grant` vẫn giữ, chỉ mất các quyền lợi không giới hạn.
- **Offline:** dùng vật phẩm offline vẫn trừ ví cục bộ, đồng bộ sau (đã có `inventory.ApplyOps`). Rewarded ad cần mạng, nên offline chỉ còn gợi ý bậc 1 và vật phẩm trong ví. Gợi ý bậc 1 tính theo ngày địa phương trên máy, máy chủ chốt lại khi đồng bộ.
- **Gợi ý bậc 2 khi bàn cờ có người đặt sai:** không trừ `hint`, không tính lượt ad. Chi tiết ở `design/05-puzzlecore-hints.md` mục 3.

## 8. Remote config

```json
"economy.free": { "tier1_daily_cap": 3, "tier1_daily_cap_plus": null,
                  "weekly_daily_reward": { "min_dailies": 5, "grant": { "hint": 1 } } },
"economy.rewarded": { "per_level_cap": 3, "per_day_cap": 12, "interstitial_cooldown_s": 90,
                      "unlocks": { "tier2": "wallet_empty", "tier3": "always",
                                   "check_mistakes": "wallet_empty", "skip_level": { "min_level": 61, "per_day": 1, "requires_hint_used": true } } },
"levels.rewards": { "byLevel": { "L15": { "item": "hint", "qty": 3 }, "L30": { "item": "check_mistakes", "qty": 2 },
                                  "L40": { "item": "smart_pencil", "qty": 2 },
                                  "L50": { "cosmeticType": "building_theme", "cosmeticId": "theme_neighborhood_1" } },
                    "streetSpecialHintQty": 1 },
"tutorial.free_tier3_at": "L22",
"billing.catalog": {
  "{bundle}.toolkit": { "productType": "consumable",
    "items": [{"item": "hint", "qty": 25}, {"item": "smart_pencil", "qty": 10}, {"item": "check_mistakes", "qty": 10}, {"item": "skip_level", "qty": 5}] },
  "{bundle}.starter": { "productType": "consumable", "oncePerAccount": true,
    "items": [{"item": "hint", "qty": 15}, {"item": "smart_pencil", "qty": 3}, {"item": "check_mistakes", "qty": 3}, {"item": "skip_level", "qty": 1}] },
  "{bundle}.plus.yearly": { "productType": "auto_renewable", "entitlementKey": "plus",
    "monthlyItems": [{"item": "smart_pencil", "qty": 5}, {"item": "check_mistakes", "qty": 5}] },
  "{bundle}.theme.cozy": { "productType": "non_consumable", "cosmeticType": "building_theme", "cosmeticId": "cozy" }
},
"paywall.plus": { "max_per_session": 1, "triggers": ["tier3_ad_3rd", "daily_archive", "L50_complete", "rewarded_cap_hit"] },
"offers.starter": { "price_tier": 2.99, "show_after": ["L40", "rewarded_cap_hit"], "ttl_h": 48, "once_per_account": true }
```

## 9. Đo lường

| Chỉ số | Mục tiêu (giả thuyết) | Nếu lệch |
|---|---|---|
| % DAU xem ≥ 1 rewarded ad/ngày | ≥ 25% (cổng B) | Thấp: nhu cầu gợi ý thấp hơn dự kiến, hoặc nút ad bị khuất |
| Trung vị số dư `hint` của người không trả tiền | ≤ 5 | > 15: giảm quà tòa đặc biệt hoặc quà tuần |
| % level kết thúc bằng thoát mà không dùng lối ra miễn phí nào | < 3% | Cao: bậc 1 và bậc 3 khó tìm, xem lại UI nút ? |
| Tỷ lệ chuyển đổi paywall Plus | 2–4% lượt hiện | Thấp: thử bỏ dùng thử, đổi thời điểm hiện |
| Tỷ lệ mua starter trên lượt chào | ≥ 5% | Thấp: đổi giá 1,99 hoặc đổi nội dung gói |
| Tỷ lệ hoàn tiền | < 2% doanh thu | Cao: xem lại mô tả paywall |
| Doanh thu: ads / IAP / thuê bao | Theo dõi, chưa đặt mục tiêu | Cần cho cổng C |

Sự kiện analytics bổ sung: `rewarded_offer_shown` và `rewarded_completed` (kèm `unlock`: tier2, tier3, check, skip), `paywall_shown` (kèm trigger), `offer_starter_shown`, `wallet_snapshot` (gửi 1 lần/ngày).

## Câu hỏi cần bạn chốt
Đã chốt cả 5 câu theo đề xuất (28/11/2026):
1. Một quyền lợi `plus`, hai kỳ hạn tháng và năm, dùng thử 7 ngày chỉ cho gói năm, không có gói tuần.
2. Rewarded ad chỉ mở một lần dùng ngay, không cộng vào ví.
3. Bỏ "hoàn tác thêm bằng ad"; hoàn tác miễn phí, không giới hạn (đã sửa PRD mục 6).
4. Thêm `{bundle}.starter` giá 2,99 USD, mỗi tài khoản mua một lần.
5. Plus có gợi ý bậc 1 không giới hạn, cộng 5 `smart_pencil` và 5 `check_mistakes` mỗi tháng.

## Backend cần làm
Gemini đã review ngày 28/11/2026. Các mục đã làm đúng:
- Không xác thực S2S cho rewarded ad. Ad không bao giờ ghi ledger.
- Kiểm tra quà theo level (`internal/syncsvc/rewards.go`).
- Quà tuần Daily (`"daily_week:YYYYWW"`, `level_ref = 'WYYYYWW'`).
- Starter một lần/tài khoản: lần hai cấp như `hints.10`, ghi log.
- Danh mục mặc định trong `internal/billing/catalog.go` khớp số mới.
- Plus bỏ qua `hint_free_used`.

**Còn cần làm (đã chốt):**
- **Quà tháng cho `plus.yearly`:** periodic job (River) chạy hằng ngày, cấp `subscription_grant` = `monthlyItems` cho mọi user có entitlement `plus` còn hiệu lực. `request_id` = UUIDv5(user_id, `"sub_grant:YYYYMM"`), tháng theo UTC.
  - Chỗ xử lý giao dịch purchase/renewal **dùng chung đúng khóa đó**, nên gói tháng nhận quà từ cả hai đường cũng chỉ được cộng một lần mỗi tháng.
  - **Dùng thử 7 ngày của gói năm được nhận quà ngay khi bắt đầu.** Lý do: người chơi thấy giá trị của Plus ngay. Apple chỉ cho mỗi Apple ID dùng thử một lần trong một subscription group, nên lạm dụng tối đa là 5+5 vật phẩm.
- **Log cảnh báo khi `billing.catalog` sai JSON** (`slog.WarnContext`) trước khi rơi về danh mục mặc định. Định dạng đúng là `ProductSpec`, ví dụ ở mục 8.
- **Starter sau khi hoàn tiền:** giữ nguyên hành vi hiện tại (giao dịch đã hoàn tiền vẫn tính là đã mua, lần sau cấp như `hints.10`). Đúng ý thiết kế: chống mua–hoàn tiền–mua lại.
- Không cần đổi schema.
