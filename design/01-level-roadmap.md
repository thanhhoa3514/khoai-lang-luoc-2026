# Lộ trình level — Good Neighbors (v0.1)

*28/11/2026 · Thiết kế game · Dựa trên PRD mục 5 và db-design mục 9 · Mọi con số là giả thuyết, hiệu chỉnh sau soft launch*

## 0. Mục tiêu của lộ trình

| Mục tiêu | Ràng buộc từ PRD | Cách lộ trình đáp ứng |
|---|---|---|
| Cổng A: **≥ 70% người cài hoàn thành L1–10** | D1 ≥ 38% | L1–10 chỉ dùng T1–T2, lưới tối đa 2×3, mỗi level < 60 giây. Cổng tính trên **lượt cài**, nên: rơi trước L1 (tải, màn hình đầu, ATT) **≤ 5%**, và mỗi level L1–10 giữ **≥ 98%** người chơi đi tiếp (0,95 × 0,98¹⁰ ≈ 78%; nếu chỉ 97% thì còn ≈ 70%, sát ngưỡng) |
| "Thấy mình thông minh mà không mệt" | Phiên 3–5 phút | Thời gian giải trung vị tăng dần từ 20 giây lên 3–5 phút. Cứ 5 level có một level thả lỏng |
| Không bao giờ phải đoán | Nguyên tắc 1 | Mọi level, kể cả level tuyển tay, phải qua bộ kiểm của PuzzleCore: đúng một lời giải, giải được không cần quay lui |
| Bí thì được dạy | Nguyên tắc 2 | Mỗi kỹ thuật mới (T2, T3, T4) có một level "aha" riêng, đi kèm gợi ý bậc 3 dạy đúng kỹ thuật đó |
| Không bán lợi thế ép buộc | PRD mục 6 | **L1–60 giải được mà không cần vật phẩm nào.** Bỏ qua level (`skip_level`) chỉ xuất hiện từ L61 |

## 1. Khái niệm nền (cần chốt trước khi làm PuzzleCore)

- **Tòa nhà** = lưới *tầng × căn*. Tầng 1 là tầng trệt, căn 1 là căn bên trái. Ký hiệu `3×4` nghĩa là 3 tầng, mỗi tầng 4 căn.
- **Hàng xóm** = căn sát bên trái hoặc phải **trên cùng tầng**. Căn trên và dưới **không** tính là hàng xóm; quan hệ dọc có luật riêng. Đây là quyết định quan trọng nhất để câu luật không mơ hồ.
- **Cư dân dọn sẵn** (given): cư dân được đặt sẵn và khóa. Dùng nhiều ở level đầu và giảm dần về 0 ở L41.
- **Căn trống** (twist, xuất hiện từ L51): số cư dân ít hơn số căn. Nhờ vậy có thêm hướng suy luận mới mà không cần thêm loại luật.
- **Ghi chú (bút chì):** người chơi đánh dấu "người này không ở được căn này". Miễn phí, mở ở L18. Đây là công cụ để làm T2 trên lưới lớn. `smart_pencil` là bản tự động của tính năng này.

## 2. Danh mục luật

| ID | Câu luật (mẫu tiếng Anh, an toàn ngữ pháp để dịch) | Ngữ nghĩa | Mở ở |
|---|---|---|---|
| `ADJ` | "I want to live next to {B}." | Cùng tầng, căn cách nhau đúng 1 | L1 |
| `NOT_ADJ` | "I won't live next to {B}." | Không thỏa `ADJ` | L2 |
| `FLOOR` | "I live on the {top / ground / 2nd} floor." | Tầng = k | L4 |
| `END` | "I want an end unit." / "…not an end unit." | Căn 1 hoặc căn cuối (hoặc ngược lại) | L11 |
| `DIRECT_ABOVE` / `DIRECT_BELOW` | "I live right above {B}." | Cùng căn, tầng = tầng của B + 1 | L15 |
| `NOT_DIRECT_ABOVE` | "I won't live right above {B}." | Phủ định của `DIRECT_ABOVE` | L16 |
| `SAME_FLOOR` | "I live on the same floor as {B}." | Cùng tầng, căn bất kỳ | L17 |
| `DIFF_FLOOR` | "I won't share a floor with {B}." | Khác tầng | L22 |
| `HIGHER` / `LOWER` | "I live higher up than {B}." | Tầng lớn hơn, căn bất kỳ | L32 |
| `ATTR_ADJ` | "I want a neighbor with a {pet}." | Có ít nhất 1 hàng xóm mang thuộc tính đó | L35 |
| `ATTR_NOT_ADJ` | "No {musicians} next to me." | Không hàng xóm nào mang thuộc tính đó | L38 |
| `ATTR_SAME_FLOOR` | "I want another {cat owner} on my floor." | Cùng tầng có người khác mang thuộc tính đó | L42 |
| `EMPTY` (twist) | "I want an empty unit next to me." | Có ít nhất một căn trống cạnh mình | L51 |

**Thuộc tính** (từ L35): mỗi cư dân có 1–2 thuộc tính, hiện bằng icon trên thẻ. Có ba nhóm: nghề (musician, chef, nurse…), thú cưng (cat, dog, none) và sở thích (plants, gaming…). Một level dùng tối đa 2 nhóm thuộc tính để màn hình không rối.

Lý do thứ tự mở luật:
1. Luật ngang trước, vì chỉ cần nhìn một hàng.
2. `NOT_ADJ` ngay sau đó, vì đây là nguồn hài hước chính (kiểu "tôi không chịu nổi tay trống").
3. Rồi tới luật tầng, rồi luật dọc.
4. Thuộc tính để sau cùng, vì người chơi phải đọc thêm icon.

## 3. Độ khó

### 3.1 Điểm độ khó (PuzzleCore tính từ chuỗi bước của solver)
```
score = 10 × (Tmax − 1)  +  Σ chi phí bước  +  0,5 × số căn
chi phí bước:  T1 = 1 · T2 = 2 · T3 = 4 · T4 = 8
```
Một **bước** là một lần áp dụng kỹ thuật làm thay đổi trạng thái: đặt được một người, hoặc loại được ít nhất một khả năng.

| Dải | score | Ví dụ |
|---|---|---|
| Thư giãn | < 20 | 2×2, 4 bước T1 → 6 |
| Dễ | 20–35 | 3×3, 5 bước T1 + 4 bước T2 → 27,5 |
| Vừa | 35–55 | 3×4, Tmax T3, 12 bước → 48 |
| Khó | 55–75 | 4×4, có một bước T4 → ~75 |
| Chuyên gia | > 75 | 4×5, hai bước T4 |

> Đây là điểm khởi đầu. Sau soft launch, chỉnh hệ số sao cho **score tương quan tuyến tính với thời gian giải trung vị**, mục tiêu r ≥ 0,7. Level nào lệch quá ±40% so với đường hồi quy là level có "bẫy" mà solver không thấy, cần xem tay.

### 3.2 Hình răng cưa
Mỗi **con phố = 10 level**. Độ khó mục tiêu của level thứ i trong phố bằng *điểm giữa của dải phân khúc × hệ số[i]*:

| Vị trí trong phố | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 |
|---|---|---|---|---|---|---|---|---|---|---|
| Hệ số | 0,80 | 0,90 | 1,00 | 1,10 | **0,75** | 0,95 | 1,05 | 1,15 | **1,30** | **0,70** |
| Vai trò | khởi động | | | | thả lỏng | | | | **tòa đặc biệt** | ăn mừng |

- **Level 9 của mỗi phố** (L9, L19, …, L59, khớp `lvl % 10 == 9` trong `internal/syncsvc/rewards.go`) là "tòa đặc biệt": khung hình khác, nhạc khác, thưởng 1 `hint`. Đây là đỉnh khó có chủ đích.
- **Level 10** luôn dễ và kết thúc bằng hoạt ảnh con phố sáng đèn trên bản đồ khu phố, để phiên chơi kết thúc vui.
- **Khu phố = 5 phố = 50 level = 1 gói level** (`pack_key` trong `t_puzzle_pack_manifest`). Mỗi khu phố có một bảng màu và kiểu nhà riêng để chống nhàm.

## 4. Level 1–60 (tuyển chọn tay)

Cột **Tmax** là kỹ thuật cao nhất mà level đó cần. Cột **TG** là thời gian giải trung vị mục tiêu.

### Khu phố 1 · Phố 1 (L1–10): học kéo thả, hàng xóm, tầng
| L | Lưới | Cư dân | Điểm mới | Tmax | TG |
|---|---|---|---|---|---|
| 1 | 1×3 | 3 (dọn sẵn 1) | Kéo thả; `ADJ`. Chỉ có một nước đúng | T1 | 20s |
| 2 | 1×3 | 3 (1) | `NOT_ADJ` (cư dân Dex xuất hiện lần đầu) | T1 | 25s |
| 3 | 1×4 | 4 (1) | Kết hợp hai luật; **dạy gợi ý bậc 1** | T1 | 35s |
| 4 | 2×2 | 4 (1) | Nhà 2 tầng; `FLOOR` | T1 | 30s |
| 5 | 2×2 | 4 (0) | Thả lỏng | T1 | 30s |
| 6 | 2×3 | 6 (2) | **T2 aha**: "chỉ còn một chỗ cho Mabel" | T2 | 45s |
| 7 | 2×3 | 6 (1) | Hiện nút **Hoàn tác** (miễn phí, không giới hạn) | T2 | 50s |
| 8 | 2×2 | 4 (0) | Thả lỏng, câu thoại vui | T1 | 25s |
| 9 | 2×3 | 6 (0) | Tòa đặc biệt đầu tiên: đủ 3 loại luật | T2 | 60s |
| 10 | 2×3 | 6 (1) | Ăn mừng; mở bản đồ khu phố. **Quảng cáo xen kẽ chỉ bắt đầu sau L10** | T1 | 40s |

### Phố 2 (L11–20): căn góc, luật dọc, cùng tầng
| L | Lưới | Cư dân | Điểm mới | Tmax | TG |
|---|---|---|---|---|---|
| 11 | 2×3 | 6 (1) | `END` | T1 | 40s |
| 12 | 2×3 | 6 (0) | Kết hợp. **Mở Daily** sau khi hoàn thành | T2 | 60s |
| 13 | 2×4 | 8 (2) | Nhà rộng lần đầu | T2 | 70s |
| 14 | 2×3 | 6 (1) | Thả lỏng | T1 | 40s |
| 15 | 3×2 | 6 (1) | Nhà cao lần đầu; `DIRECT_ABOVE`. **Dạy gợi ý bậc 2**, tặng 3 `hint` (`reward`) | T1 | 50s |
| 16 | 3×2 | 6 (0) | `NOT_DIRECT_ABOVE` (Gus nướng thịt) + `FLOOR` | T2 | 70s |
| 17 | 2×4 | 8 (1) | `SAME_FLOOR` (Rosa) | T2 | 75s |
| 18 | 3×3 | 9 (2) | Lưới 3×3 lần đầu; **mở ghi chú (bút chì)** | T2 | 90s |
| 19 | 3×3 | 9 (0) | Tòa đặc biệt | T2 | 2 phút |
| 20 | 2×3 | 6 (1) | Ăn mừng hết phố 2 | T1 | 45s |

### Phố 3 (L21–30): khác tầng, T3, giải thích bằng lời
| L | Lưới | Cư dân | Điểm mới | Tmax | TG |
|---|---|---|---|---|---|
| 21 | 3×3 | 9 (2) | Thả lỏng | T1 | 60s |
| 22 | 3×3 | 9 (1) | `DIFF_FLOOR`. **Dạy gợi ý bậc 3** (lần đầu miễn phí, không cần xem quảng cáo) | T2 | 90s |
| 23 | 2×4 | 8 (0) | | T2 | 90s |
| 24 | 3×3 | 9 (1) | | T2 | 2 phút |
| 25 | 3×3 | 9 (1) | Thả lỏng | T2 | 75s |
| 26 | 3×3 | 9 (1) | **T3 aha**: hai luật cùng chỉ về một chỗ. Nếu người chơi bí quá 40 giây, gợi ý bậc 3 tự gợi ý mở | T3 | 2 phút |
| 27 | 3×3 | 9 (0) | Củng cố T3 | T3 | 2,5 phút |
| 28 | 3×4 | 12 (2) | Lưới 3×4 lần đầu | T2 | 2,5 phút |
| 29 | 3×4 | 12 (1) | Tòa đặc biệt | T3 | 3 phút |
| 30 | 3×3 | 9 (1) | Ăn mừng. **Giới thiệu `check_mistakes`**, tặng 2 | T2 | 90s |

### Phố 4 (L31–40): cao hơn/thấp hơn, thuộc tính
| L | Lưới | Cư dân | Điểm mới | Tmax | TG |
|---|---|---|---|---|---|
| 31 | 3×3 | 9 (1) | Thả lỏng | T2 | 75s |
| 32 | 3×4 | 12 (1) | `HIGHER` / `LOWER` | T2 | 2,5 phút |
| 33 | 3×4 | 12 (1) | | T3 | 3 phút |
| 34 | 3×3 | 9 (1) | Thả lỏng | T2 | 80s |
| 35 | 3×4 | 12 (1) | Icon thuộc tính; `ATTR_ADJ` (thú cưng) | T2 | 2,5 phút |
| 36 | 3×4 | 12 (0) | | T3 | 3 phút |
| 37 | 3×3 | 9 (1) | Thả lỏng | T2 | 90s |
| 38 | 3×4 | 12 (1) | `ATTR_NOT_ADJ` (nghề) | T2 | 2,5 phút |
| 39 | 3×4 | 12 (0) | Tòa đặc biệt | T3 | 3,5 phút |
| 40 | 3×3 | 9 (1) | Ăn mừng. **Giới thiệu `smart_pencil`**, tặng 2 | T2 | 90s |

### Phố 5 (L41–50): lưới 4×4, không còn cư dân dọn sẵn
| L | Lưới | Cư dân | Điểm mới | Tmax | TG |
|---|---|---|---|---|---|
| 41 | 4×4 | 16 (2) | Lưới 4×4 lần đầu (đây là lúc `smart_pencil` có ích) | T2 | 3 phút |
| 42 | 3×4 | 12 (0) | `ATTR_SAME_FLOOR` | T2 | 2,5 phút |
| 43 | 4×4 | 16 (1) | | T3 | 3,5 phút |
| 44 | 3×3 | 9 (0) | Thả lỏng | T2 | 80s |
| 45 | 4×4 | 16 (0) | | T3 | 3,5 phút |
| 46 | 3×4 | 12 (0) | | T2 | 2 phút |
| 47 | 4×4 | 16 (0) | | T3 | 4 phút |
| 48 | 3×4 | 12 (0) | Thả lỏng | T2 | 2 phút |
| 49 | 4×4 | 16 (0) | Tòa đặc biệt | T3 | 4,5 phút |
| 50 | 3×4 | 12 (1) | **Hoàn thành khu phố 1**: tặng theme miễn phí, mở khu phố 2 | T2 | 2 phút |

### Khu phố 2 · Phố 6 (L51–60): căn trống, T4
| L | Lưới | Cư dân | Điểm mới | Tmax | TG |
|---|---|---|---|---|---|
| 51 | 3×3 | 8 (1) + 1 trống | **Căn trống**; `EMPTY` | T2 | 2 phút |
| 52 | 3×4 | 10 + 2 trống | | T3 | 3 phút |
| 53 | 3×3 | 9 (0) | Thả lỏng | T2 | 80s |
| 54 | 4×4 | 16 (0) | | T3 | 4 phút |
| 55 | 3×4 | 12 (0) | **T4 aha** (đúng một bước phản chứng). Gợi ý bậc 3 viết "Giả sử Dex ở căn 2… thì Nora không còn chỗ" | T4 | 4 phút |
| 56 | 3×3 | 9 (0) | Thả lỏng | T2 | 80s |
| 57 | 4×4 | 16 (0) | | T3 | 4 phút |
| 58 | 4×4 | 14 + 2 trống | | T3 | 4,5 phút |
| 59 | 4×5 | 20 (0) | Lưới lớn nhất lần đầu; tòa đặc biệt | T4 | 5–6 phút |
| 60 | 3×4 | 12 (0) | Thả lỏng, chuyển sang level do bộ sinh tạo | T2 | 2 phút |

**Quy tắc khi làm level tay:**
1. Level giới thiệu một thứ mới thì **chỉ có đúng một thứ mới**, và thứ đó phải là chìa khóa của lời giải. Nếu bỏ luật mới đi mà level vẫn giải được, level đó dạy sai.
2. Câu luật đầu tiên người chơi đọc phải là luật dùng ngay được (T1).
3. Mỗi cư dân trong dàn nhân vật có một **luật đặc trưng** lặp lại qua nhiều level, tạo quen thuộc và làm chất liệu quảng cáo (xem mục 7).

## 5. Từ L61 trở đi (bộ sinh)

### 5.1 Phân khúc
| Phân khúc | Lưới (tỷ lệ) | Dải score | Tỷ lệ Tmax | Căn trống | Dọn sẵn |
|---|---|---|---|---|---|
| **S1** L61–150 | 3×3 25% · 3×4 45% · 4×4 30% | 30–60 | T1 5 · T2 40 · T3 45 · T4 10 | 15% số level | 0–2 |
| **S2** L151–300 | 3×4 30% · 4×4 45% · 4×5 25% | 40–75 | T2 25 · T3 50 · T4 25 | 25% | 0–1 |
| **S3** L301+ | 3×4 20% · 4×4 45% · 4×5 35% | 45–85 | T2 20 · T3 45 · T4 35 | 30% | 0 |

- Đến L300, mỗi level có **tối đa một bước T4**. Chuyên gia thật sự chỉ chiếm phần nhỏ người chơi.
- Hệ số răng cưa ở mục 3.2 áp dụng cho mọi phân khúc. Riêng level 5 và 10 của mỗi phố (thả lỏng) bị **chặn trần**: score ≤ `breather_max_score` (35) và Tmax ≤ `breather_max_tmax` (T2), kể cả ở S3. Trần này thắng hệ số răng cưa (ví dụ S2: 57,5 × 0,75 ≈ 43 → chặn còn 35). Vì một bước T4 đã ≥ 38 điểm, level thả lỏng không bao giờ có T4.

### 5.2 Bộ lọc tự động (thêm vào yêu cầu của PRD)
1. Có đúng một lời giải và giải được không cần đoán.
2. score nằm trong ±10% của mục tiêu.
3. **Không lặp cấu trúc:** băm cấu trúc gồm *(lưới, tập loại luật, số căn trống)*; không trùng với 10 level gần nhất.
4. **Đa dạng luật:** mỗi level dùng 3–5 loại luật, và không loại nào chiếm quá 50% số câu luật.
5. **Luật thừa ≤ 1:** bỏ đi một luật bất kỳ mà level vẫn có đúng một lời giải thì luật đó là luật thừa. Mỗi level chỉ được có tối đa một luật thừa, vì luật thừa làm người chơi đọc mà không dùng.
6. **Thứ tự hiển thị luật:** luật dùng được ở bước đầu (T1) đặt lên trên, để người chơi luôn biết bắt đầu từ đâu.
7. **Ngân sách chữ:** tổng số câu luật ≤ 1,2 × số cư dân, vì đọc trên điện thoại cầm một tay tốn sức.

### 5.3 Tham số đặt trong remote config (tinh chỉnh không cần ra bản mới)
```json
"levels.curve": {
  "street_size": 10,
  "sawtooth": [0.80, 0.90, 1.00, 1.10, 0.75, 0.95, 1.05, 1.15, 1.30, 0.70],
  "breather_positions": [5, 10], "breather_max_score": 35, "breather_max_tmax": "T2",
  "segments": [
    { "from": 61,  "to": 150, "score": [30, 60], "grid": {"3x3": 25, "3x4": 45, "4x4": 30},
      "tmax": {"T1": 5, "T2": 40, "T3": 45, "T4": 10}, "empty_prob": 0.15, "givens": [0, 2], "max_t4_steps": 1 },
    { "from": 151, "to": 300, "score": [40, 75], "grid": {"3x4": 30, "4x4": 45, "4x5": 25},
      "tmax": {"T2": 25, "T3": 50, "T4": 25}, "empty_prob": 0.25, "givens": [0, 1], "max_t4_steps": 1 },
    { "from": 301, "to": null, "score": [45, 85], "grid": {"3x4": 20, "4x4": 45, "4x5": 35},
      "tmax": {"T2": 20, "T3": 45, "T4": 35}, "empty_prob": 0.30, "givens": [0, 0], "max_t4_steps": 2 }
  ]
}
```
Level đã được sinh sẵn theo gói 50 level, nên đổi curve chỉ ảnh hưởng **các gói sinh sau**. Không sửa level người chơi đã thấy.

## 6. Daily

- **Mở ở L12.** Đó là lúc người chơi đã quen thao tác, và thường vẫn còn trong phiên đầu (khoảng 12 phút), nên streak bắt đầu ngay từ D0.
- **Độ khó theo thứ trong tuần:**

| Thứ | Lưới | Dải score | Luật được dùng |
|---|---|---|---|
| Thứ Hai | 2×3 / 3×3 | 15–25 | Chỉ các luật mở trước L22 |
| Thứ Ba, Thứ Tư | 3×3 | 25–35 | Như trên |
| Thứ Năm, Thứ Sáu | 3×4 | 35–50 | Mọi luật, kể cả thuộc tính |
| Thứ Bảy | 3×4 / 4×4 | 45–55 | Mọi luật, kể cả căn trống |
| Chủ Nhật | 4×4 | 50–60 | Mọi luật, Tmax ≤ T3 (Daily không bao giờ cần T4) |

- Người chơi gặp trong Daily một luật chưa học ở chế độ thường thì thẻ luật hiện chú thích một dòng ở lần đầu.
- Daily **không có** quảng cáo xen kẽ và không dùng được `skip_level`.
- **Người chơi chưa qua L26 (T3 aha) được gợi ý bậc 3 miễn phí trong Daily.** Daily phải là thói quen ai cũng hoàn thành được.
- **Ghi chú (bút chì) luôn bật trong Daily**, kể cả khi người chơi chưa tới L18 ở chế độ thường.
- Daily chỉ dạy luật, không dạy kỹ thuật. Vì vậy Daily không bao giờ cần T4, và người chưa học T3 có gợi ý bậc 3 miễn phí.

## 7. Dàn nhân vật khởi đầu (cho L1–60)

Đã chuyển sang `design/04-characters.md` (12 cư dân, luật đặc trưng, thoại, tạo hình). Tóm tắt luật mỗi cư dân giới thiệu:

| Luật | Cư dân | Level |
|---|---|---|
| `ADJ` | Mabel → June | L1 |
| `NOT_ADJ` | Nora → Dex | L2 |
| `FLOOR` | Boris (top) | L4 |
| `END` | Priya | L11 |
| `DIRECT_ABOVE` / `DIRECT_BELOW` | June ngay dưới Mabel | L15 |
| `NOT_DIRECT_ABOVE` | Nora không ở ngay trên Gus | L16 |
| `SAME_FLOOR` | Rosa → June | L17 |
| `DIFF_FLOOR` | Theo → Dex | L22 |
| `HIGHER` / `LOWER` | Walt cao hơn Priya | L32 |
| `ATTR_ADJ` | Mabel (pet) | L35 |
| `ATTR_NOT_ADJ` | Nora (musician) | L38 |
| `ATTR_SAME_FLOOR` | Bea (dog) | L42 |
| `EMPTY` | Nora | L51 |

## 8. Đo lường và tự sửa nội dung

| Chỉ số theo từng level | Ngưỡng cảnh báo |
|---|---|
| Tỷ lệ người chơi đi tiếp sang level sau | L1–10 < 98%; các level khác < 93% |
| Thời gian giải trung vị so với TG mục tiêu | Lệch > ±40% |
| Tỷ lệ dùng gợi ý bậc 3 | Gấp hơn 2 lần trung vị cùng dải score (level có bẫy) |
| Tỷ lệ thoát giữa level mà không quay lại trong 24 giờ | Gấp hơn 2 lần trung vị của phân khúc |

- **Level do bộ sinh tạo** chạm ngưỡng: thay bằng level khác cùng tham số trong gói tiếp theo, không cần người xem.
- **Level tuyển tay** chạm ngưỡng: đưa ra A/B test (remote config chọn biến thể), người xem lại.
- Sự kiện analytics cần có:
  - `level_start`, `level_complete` (kèm solve_ms, số gợi ý theo từng bậc, số lần hoàn tác, số vật phẩm đã dùng)
  - `level_quit`
  - `hint_used` (kèm bậc và kỹ thuật mà gợi ý dạy)

## 9. Bàn giao cho PuzzleCore và backend

**Mỗi level trong gói JSON cần có:**
```json
{ "id": "L245", "seed": 912384, "generator_version": "1.3.0",
  "grid": [3, 4], "empty": [[2, 4]], "givens": [{"resident": "dex", "at": [1, 1]}],
  "residents": [{"id": "dex", "attrs": ["musician"]}, "..."],
  "rules": [{"type": "NOT_ADJ", "subject": "nora", "object": "dex"}, "..."],
  "difficulty": {"score": 52.5, "tmax": "T3", "steps": 14, "by_technique": {"T1": 6, "T2": 5, "T3": 3, "T4": 0}},
  "solution_hash": "sha256:…" }
```
- Không gửi lời giải xuống client. Client tự giải lại bằng PuzzleCore để làm gợi ý; `solution_hash` dùng để kiểm tra.
- Kích thước gói tải xuống **độc lập** với khu phố 50 level (`level_from`/`level_to` trong `t_puzzle_pack_manifest` tự do). Theo quy ước hiện có: `curated-001` = L1–60, các gói `gen-xxxx` tiếp theo. Phải có sẵn ít nhất một gói phía trước tiến độ của người chơi nhanh nhất.
- **Schema hiện tại đủ dùng (đã đối chiếu `backend/migrations/00001_init.sql`):**
  - `t_puzzle_daily` đã có `difficulty` (1–100), `max_technique` (1–4), `grid_rows` và `grid_cols` (2–6). Lưới 1×n chỉ dùng ở L1–3, không bao giờ là Daily.
  - Các trường độ khó của level thường nằm trong JSON của gói trên R2.
  - Quà theo level ghi ledger bằng `reason = 'reward'`, `level_ref = 'L39'`. Theme tặng ở L50 ghi vào `t_inventory_cosmetic` với `source = 'reward'`.
- **Backend cần làm (cho Gemini):**
  - **Quà theo level phải idempotent khi offline:** `request_id` = UUIDv5(user_id, `"level_reward:L39"`), do client và server sinh giống nhau. Nhờ vậy nhận lại bao nhiêu lần, `uq_ledger_request` cũng chỉ cộng một lần.
  - **Server kiểm tra quà:** chỉ chấp nhận `reward` có `level_ref` nằm trong bảng quà ở remote config (`levels.rewards`), và chỉ khi tiến độ của người dùng ≥ level đó.
  - **Daily chặt hơn CHECK của DB:** `admin.UpsertDailyPuzzles` từ chối đề có `max_technique` > 3 hoặc lưới lớn hơn 4×4 (mục 6). Giữ CHECK rộng trong DB.
  - Quà 3 `hint` ở L15 dùng `reason = 'reward'`, **không** dùng `signup_gift`. `signup_gift` để dành cho quà lúc tạo tài khoản.

## 10. Câu hỏi cần bạn chốt
Đã chốt ngày 28/11/2026. Người dùng ủy quyền, tiêu chí là có lợi nhất cho người chơi.
1. **Hàng xóm chỉ tính theo chiều ngang: có.** Câu luật rõ nghĩa, không phải đoán "hàng xóm" là gì.
2. **L1–3 dùng nhà 1 tầng (1×3, 1×4): có.** Người chơi đặt được người đầu tiên trong vòng 10 giây. Phần sinh level của PuzzleCore phải hỗ trợ lưới 1 hàng. Daily không bao giờ dùng lưới 1 hàng (`grid_rows` ≥ 2).
3. **Giữ căn trống từ L51: có.** Thêm hướng suy luận mới mà không bắt người chơi đọc thêm loại luật.
4. **Daily mở ở L12, có bảo vệ người mới** (đã cập nhật mục 6):
   - Daily **không bao giờ cần T4**. Lưới tối đa 4×4, score ≤ 60.
   - Người chơi chưa qua L26 được **gợi ý bậc 3 miễn phí trong Daily**.
   - Lý do: streak bắt đầu ngay ngày đầu giúp D1, và Daily phải là thói quen ai cũng chơi được, giống Wordle.
