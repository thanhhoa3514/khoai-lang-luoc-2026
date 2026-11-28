# PuzzleCore: kỹ thuật suy luận và gợi ý — Good Neighbors (v0.1)

*28/11/2026 · Thiết kế game · Đầu vào cho giai đoạn A (PRD mục 10) · Mọi con số là giả thuyết*

Tài liệu này định nghĩa chính xác T1–T4 và cách sinh 3 bậc gợi ý, để PuzzleCore, công cụ dòng lệnh và client cho ra cùng một kết quả. Danh mục luật và công thức điểm độ khó nằm ở `design/01-level-roadmap.md` mục 2 và 3.1, không lặp lại ở đây.

## 1. Trạng thái của solver

- **Ứng viên** `C(r)`: tập căn mà cư dân `r` còn có thể ở. Ban đầu là mọi căn; cư dân dọn sẵn có đúng 1 căn.
- **Sức chứa:** mỗi căn tối đa một người. Khi có căn trống (từ L51), số căn > số cư dân; căn trống là căn không có ai.
- **Đã đặt:** `|C(r)| = 1`, và căn đó bị bỏ khỏi ứng viên của mọi người khác.
- **Mâu thuẫn:** có cư dân với `C(r)` rỗng, hoặc một luật không thể thỏa với các ứng viên hiện có.
- **Một bước** = một lần áp dụng kỹ thuật làm thay đổi trạng thái (đặt được một người, hoặc loại được ít nhất một ứng viên). Mỗi bước ghi lại: kỹ thuật, luật dùng, cư dân và căn bị ảnh hưởng. Chuỗi bước này là nguồn cho điểm độ khó **và** cho gợi ý.

## 2. Bốn kỹ thuật (solver luôn dùng kỹ thuật thấp nhất còn áp dụng được)

| | Tên | Định nghĩa chính xác | Ví dụ lời giải thích (bậc 3) |
|---|---|---|---|
| **T1** | Đọc thẳng | Một luật, **đứng một mình**, loại ứng viên của một cư dân. Luật đó là luật một ngôi (`FLOOR`, `END`), hoặc luật hai ngôi mà người kia **đã đặt**. | "Boris lives on the top floor. Only units 3-1 to 3-4 are left for him." |
| **T2** | Loại trừ | Đặt một người nhờ gom các loại trừ đã có: cư dân chỉ còn **một** căn (naked single), hoặc một căn chỉ còn **một** người có thể ở mà căn đó không được bỏ trống (hidden single). | "Every other unit is taken or ruled out. Mabel must go in 2-3." |
| **T3** | Đối chiếu hai luật | Loại ứng viên bằng cách xét **hai cư dân chưa đặt** cùng lúc: bỏ căn `u` khỏi `C(a)` nếu không căn nào trong `C(b)` thỏa luật giữa `a` và `b`. Gồm cả trường hợp hai người cùng chỉ còn đúng hai căn giống nhau (cặp khóa), nên người khác không được ở hai căn đó. | "Nora won't live next to Dex, and Dex can only be in 1-2 or 1-3. Either way, 1-2 is next to Dex, so Nora can't be there." |
| **T4** | Phản chứng một bước | Giả sử `r` ở `u`, rồi chỉ chạy T1–T3. Nếu sinh ra mâu thuẫn thì bỏ `u` khỏi `C(r)`. **Đúng một tầng giả sử, không lồng nhau.** | "Suppose Dex is in 2-2. Then Nora has nowhere left. So Dex is not in 2-2." |

**Quy tắc của solver:**
1. Thứ tự cố định: thử T1 cho mọi luật → T2 → T3 → T4. Có bước nào thì áp dụng rồi **quay lại T1**. Thứ tự duyệt luật và cư dân cố định theo `id` để kết quả tất định.
2. Level hợp lệ = solver T1–T4 giải xong **và** một bộ tìm kiếm quay lui đầy đủ (chỉ dùng để kiểm tra) xác nhận có **đúng một** lời giải. Level cần nhiều hơn một tầng giả sử thì loại.
3. `Tmax` của level = kỹ thuật cao nhất xuất hiện trong chuỗi bước.

## 3. Gợi ý: luôn tính từ bàn cờ hiện tại của người chơi

**Đầu vào:** các cư dân người chơi đã đặt. **Ghi chú bút chì của người chơi bị bỏ qua**, vì có thể sai.
PuzzleCore chạy solver từ trạng thái đó và lấy **đoạn chuỗi bước tới lần đặt người kế tiếp**.

| Bậc | Hiện gì | Chi phí (theo `02-item-economy.md`) |
|---|---|---|
| **1** | Làm sáng **luật và cư dân** của bước đầu tiên trong đoạn. Không chỉ căn nào. | Hạn mức 3/ngày |
| **2** | Làm sáng **cư dân và căn** của lần đặt kế tiếp. Người chơi tự kéo vào (không tự đặt hộ), để vẫn có cảm giác tự làm. | 1 `hint`, hoặc 1 ad khi ví = 0 |
| **3** | Lời giải thích từng bước của đoạn đó, kèm làm sáng luật và căn theo từng câu. | 1 ad, hoặc miễn phí với Plus |

**Độ dài lời giải thích bậc 3:** tối đa **3 câu** mỗi lần hiện. Đoạn dài hơn thì hiện 2 câu đầu và nút "Next" (miễn phí, cùng lượt gợi ý). Các bước T1 liên tiếp của cùng một luật gộp thành một câu.

**Khi người chơi đã đặt sai** (solver gặp mâu thuẫn từ bàn cờ hiện tại):
- Bậc 1 và 3 nói thật nhưng **không chỉ ra ai sai**: "With the current placements, Nora has nowhere to go. Someone is in the wrong unit." Chỉ ra ai sai là việc của `check_mistakes`.
- Bậc 2 **không trừ vật phẩm**: hiện câu trên và gợi ý hoàn tác hoặc `check_mistakes`. Không bao giờ thu phí cho một gợi ý không đưa ra được nước đặt.
- Người đặt vi phạm một luật đang hiện (cư dân khó chịu) thì người chơi đã thấy, nên gợi ý bậc 1 làm sáng chính luật đó trước.

## 4. Vật phẩm dựa trên solver

- **`smart_pencil`:** với một cư dân người chơi chọn, ghi chú mọi căn bị loại bằng **T1 và T2** từ bàn cờ hiện tại. Không dùng T3/T4, để vật phẩm này giúp "dọn bảng" chứ không giải hộ.
- **`check_mistakes`:** so mọi cư dân đã đặt với lời giải, đánh dấu những người sai. Không xét ghi chú.
- PuzzleCore không gửi lời giải xuống client (`01-level-roadmap.md` mục 9); client tự giải lại lúc mở level và so với `solution_hash`.

## 5. Mẫu câu giải thích

- Câu viết bằng **tiếng Anh đơn giản, có chỗ trống**, lưu theo key `hint.t3.<technique>.<rule>`, ví dụ `hint.t3.T3.NOT_ADJ`. Dịch theo key, không ghép chuỗi trong code.
- Tên căn hiển thị là "tầng-căn" (`2-3` = tầng 2, căn 3), khớp với nhãn nhỏ trên tòa nhà khi đang mở gợi ý.
- Mỗi loại luật × mỗi kỹ thuật cần một mẫu. 13 luật × T1/T3 + T2 (2 dạng) + T4 (1 dạng chung, chèn câu của bước dẫn tới mâu thuẫn) ≈ 30 mẫu cho bản đầu.
- Ví dụ:
  - `hint.t3.T1.FLOOR`: "{A} lives on the {floor} floor. Only units {units} are left."
  - `hint.t3.T1.NOT_ADJ`: "{B} is in {unit}. {A} won't live next to {B}, so not {units}."
  - `hint.t3.T2.naked`: "Every other unit is taken or ruled out. {A} must go in {unit}."
  - `hint.t3.T2.hidden`: "Nobody else can live in {unit}. It has to be {A}."
  - `hint.t3.T3.ADJ`: "{A} must live next to {B}, and {B} can only be in {units}. So {A} can only be in {result}."
  - `hint.t3.T4`: "Suppose {A} is in {unit}. Then {consequence}. That's impossible, so {A} is not in {unit}."

## 6. Yêu cầu kỹ thuật

- **Tất định:** cùng `seed` + `generator_version` thì ra cùng level trên mọi máy. Dùng bộ sinh số ngẫu nhiên tự cài (ví dụ SplitMix64), **không** dùng bộ sinh của hệ thống.
- **Tốc độ trên máy (iPhone đời cũ nhất hỗ trợ):** solver cho một gợi ý trên lưới 4×5 ≤ **50 ms**; giải lại toàn bộ lúc mở level ≤ **200 ms**. Bộ tìm kiếm quay lui chỉ chạy trong công cụ dòng lệnh.
- **Property test** (PRD mục 9), chạy trên 10.000 level sinh ngẫu nhiên:
  1. Mọi level xuất ra có đúng một lời giải.
  2. Solver T1–T4 giải xong mà không quay lui.
  3. Chạy lại cùng seed cho ra đúng chuỗi bước và đúng điểm.
  4. Từ **mọi** trạng thái trung gian đúng, gợi ý bậc 2 chỉ ra một nước đặt khớp lời giải.
  5. Từ một trạng thái có người đặt sai, gợi ý bậc 2 không bao giờ chỉ ra nước đặt (và không trừ vật phẩm).

## 7. Đo lường

| Chỉ số | Mục tiêu (giả thuyết) | Dùng để |
|---|---|---|
| Sau gợi ý bậc 3, nước tiếp theo của người chơi đúng | ≥ 80% | Đo lời giải thích có thật sự dạy được không. Mẫu câu nào < 60% thì viết lại |
| Tỷ lệ người chơi bấm "Next" ở bậc 3 | Theo dõi | Đoạn quá dài thì cân nhắc giảm còn 2 câu |
| Thời gian solver p95 trên máy | ≤ 50 ms | Hiệu năng |

Sự kiện analytics (tên chuẩn ở `07-softlaunch-analytics.md` mục 2.2): `hint_used` với `tier`, `technique`, `rule`, `level_ref`, `board_inconsistent` (true khi người chơi đang đặt sai), và `hint_next_move` (`correct`) gửi sau nước đi kế tiếp.

## Câu hỏi cần bạn chốt
Đã tự chốt theo ủy quyền, ưu tiên người chơi:
- Gợi ý bậc 2 không tự đặt hộ, chỉ làm sáng.
- Gợi ý bậc 2 không trừ vật phẩm khi bàn cờ đang có người đặt sai.
- Bậc 1 và 3 báo "có người đặt sai" nhưng không chỉ ra ai.

Không còn câu nào cần hỏi bạn.

## Backend cần làm
- Không cần đổi schema, không có API mới: gợi ý chạy hoàn toàn trên máy.
- Không nhận sự kiện analytics: `hint_used` gửi thẳng lên Firebase Analytics từ client (`07-softlaunch-analytics.md` mục 0).
