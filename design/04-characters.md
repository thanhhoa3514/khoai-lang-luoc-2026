# Dàn nhân vật — Good Neighbors (v0.1)

*28/11/2026 · Thiết kế game · Thay cho bản nháp ở `design/01-level-roadmap.md` mục 7 · Mọi con số là giả thuyết*

## 0. Nhân vật dùng để làm gì

1. **Dạy luật:** mỗi loại luật mới gắn với một cư dân. Người chơi nhớ "Nora ghét tiếng ồn" dễ hơn nhớ `NOT_ADJ`.
2. **Cảm xúc thay cho chữ:** đặt sai thì cư dân khó chịu, đặt đúng thì vui (PRD mục 5.1). Ở L1–10 đây là cách dạy chính (`design/03-ftue-l1-10.md`).
3. **Chất liệu quảng cáo:** PRD mục 7.1 cần 8–12 nhân vật, mỗi người một tính cách và một câu đặc trưng.

**Nguyên tắc chung:**
- **12 cư dân cố định** cho L1–60. Bộ sinh (L61+) dùng lại họ, cộng thêm cư dân phụ không tên riêng trên thẻ (chỉ có tên và icon).
- **Tuổi từ 25 đến 80**, đa dạng nghề và hoàn cảnh, gần với người chơi 30–55 tuổi. Không nhân vật trẻ em.
- **Hài hước nhẹ, không ác ý.** Cư dân khó chịu với *thói quen* của nhau (tiếng trống, khói nướng), không bao giờ với ngoại hình, tuổi, quốc tịch hay giới tính.
- **Không ai là phản diện.** Dex hay bị né nhưng tốt bụng. Mỗi người vừa có lúc gây phiền, vừa có lúc dễ thương.
- **Tạo hình nguyên bản**, không mô phỏng nhân vật của game hay phim nào.

## 1. Dàn 12 cư dân

Thuộc tính dùng cho luật `ATTR_*` (từ L35), theo ba nhóm trong `01-level-roadmap.md` mục 2: nghề, thú cưng, sở thích.

| # | Cư dân | Tuổi · nghề | Thuộc tính | Tính cách | Luật đặc trưng | Lần đầu |
|---|---|---|---|---|---|---|
| 1 | **Mabel** | 72 · nghỉ hưu | pet: cat | Ấm áp, nói nhiều về 3 con mèo | L1–34: `ADJ` June ("I want to live next to June."). Từ L35: `ATTR_ADJ` pet ("I want a neighbor with a pet.") | L1 |
| 2 | **June** | 68 · giáo viên nghỉ hưu | pet: cat | Bạn thân của Mabel, chu đáo | Từ L15: `DIRECT_BELOW` Mabel ("I live right below Mabel." — để đỡ lũ mèo nhảy xuống) | L1 |
| 3 | **Dex** | 29 · tay trống | job: musician | Ồn ào, tự tin, rất tốt bụng | Chủ yếu là **mục tiêu** của các luật né (Nora, Theo). Từ L38 có luật riêng: `ADJ` Felix ("I want to live next to Felix.") | L2 |
| 4 | **Nora** | 41 · nhà văn | hobby: reading | Cần yên tĩnh, châm biếm nhẹ | L2: `NOT_ADJ` Dex. L16: `NOT_DIRECT_ABOVE` Gus. Từ L38: `ATTR_NOT_ADJ` musician ("No musicians next to me."). Từ L51: `EMPTY` ("I want an empty unit next to me.") | L2 |
| 5 | **Boris** | 35 · huấn luyện viên thể hình | hobby: fitness | Hăng hái, coi cầu thang là phòng tập | `FLOOR` top ("Top floor, obviously.") | L4 |
| 6 | **Priya** | 33 · kỹ sư, trồng cây kín ban công | hobby: plants | Bình tĩnh, chu đáo | `END` ("I want an end unit." — thêm nắng cho cây) | L11 |
| 7 | **Gus** | 55 · đầu bếp nghỉ hưu, mê nướng thịt | job: chef | Hào sảng, hay mời mọi người ăn | Là mục tiêu của `NOT_DIRECT_ABOVE`: Nora nói "I won't live right above Gus." ở L16 (khói bay lên), về sau ai cũng có thể nói câu này | L16 |
| 8 | **Rosa** | 47 · thợ làm bánh, dậy lúc 4h | job: chef | Vui vẻ, dậy sớm | `SAME_FLOOR` June ("I live on the same floor as June." — mang bánh sang mỗi sáng) | L17 |
| 9 | **Theo** | 31 · y tá ca đêm | job: nurse | Hiền, lúc nào cũng buồn ngủ | `DIFF_FLOOR` Dex ("I won't share a floor with Dex.") | L22 |
| 10 | **Walt** | 64 · thích ngắm sao | hobby: stars | Mơ mộng, kể chuyện vũ trụ | `HIGHER` Priya ("I live higher up than Priya." — cây của cô che kính thiên văn) | L32 |
| 11 | **Felix** | 26 · DJ, thức đêm | job: musician | Thân thiện, rủ ai cũng đi tiệc | `ATTR_ADJ` musician ("I want a musician next to me.") | L38 |
| 12 | **Bea** | 38 · dắt chó thuê, nuôi chó Biscuit | pet: dog | Năng động, biết hết chuyện khu phố | `ATTR_SAME_FLOOR` dog ("I want another dog owner on my floor.") | L42 |

**Kiểm tra với lộ trình** (`01-level-roadmap.md` mục 2 và 4): mỗi luật có đúng một cư dân "giới thiệu" nó, đúng ở level mở luật đó. Riêng `LOWER` dùng chung với Walt (đảo vế), và `END` dạng phủ định ("not an end unit") dùng cho cư dân phụ.

**Vì sao Nora đổi luật qua các khu phố:** người chơi thấy nhân vật quen "lớn lên" cùng mình (né Dex → né mọi nhạc sĩ → muốn hẳn một căn trống). Học luật mới qua người quen dễ hơn qua người lạ.

## 2. Thoại

Mỗi cư dân có 4 câu, mỗi câu **≤ 6 từ**, tiếng Anh đơn giản để dịch an toàn. Không chơi chữ khó dịch.

| Cư dân | Vui (luật được thỏa) | Khó chịu (vi phạm) | Lúc chờ trong khay | Ăn mừng |
|---|---|---|---|---|
| Mabel | "The cats approve!" | "Where's June?" | "Room for three cats?" | "Tea for everyone!" |
| June | "Next to Mabel. Perfect." | "I'm too far away!" | "Somewhere cozy, please." | "Lovely building, dear." |
| Dex | "Let's rock, neighbor!" | "Hey, I'm nice!" | "Got soundproof walls?" | "Drum solo!" |
| Nora | "Finally. Silence." | "Is that drumming?" | "Quiet place, please." | "Chapter one, done." |
| Boris | "Stairs = free gym!" | "Too low. Too easy." | "Highest floor available?" | "Victory push-ups!" |
| Priya | "My plants love it." | "No sun here!" | "Corner unit, maybe?" | "Everything's blooming!" |
| Gus | "Burgers on me!" | "Nobody likes smoke?" | "Balcony with grill?" | "BBQ party tonight!" |
| Rosa | "Fresh bread, next door!" | "June's on another floor!" | "Early riser here." | "Cake for all!" |
| Theo | "Sleep, finally." | "Five more minutes..." | "Somewhere dark, please." | "Shift's over!" |
| Walt | "Clear view of Jupiter!" | "Leaves on my telescope!" | "Up high, please." | "Stars are out!" |
| Felix | "Let's jam tonight!" | "Where's the music?" | "Party floor?" | "Everybody dance!" |
| Bea | "Biscuit has friends!" | "Biscuit is lonely." | "Dogs allowed, right?" | "Walkies for everyone!" |

**Quy tắc thoại:**
- Câu "khó chịu" luôn nói **lý do**, giúp người chơi hiểu luật nào bị vi phạm. Đây là một kiểu gợi ý miễn phí ngay trong cảm xúc.
- Bong bóng thoại hiện tối đa 1,5 giây, không chặn thao tác, và chỉ một cư dân nói tại một thời điểm.
- Không lồng tiếng. Mỗi cư dân có một âm thanh ngắn riêng (Mabel: tiếng mèo, Dex: tiếng trống, Gus: tiếng xèo xèo…), tôn trọng nút gạt im lặng.
- Thoại để trong file chuỗi bản địa hóa theo key `npc.<id>.<state>` (ví dụ `npc.nora.annoyed`), không viết cứng trong level.

## 3. Tạo hình

- **Phong cách:** 2D phẳng, nét tròn, đầu to vừa phải. Nhận ra từng người ở kích thước thẻ 64pt.
- **Mỗi cư dân có một màu chủ đạo và một món đồ đặc trưng**, để phân biệt cả khi người chơi mù màu: Mabel cầm cuộn len, Dex đeo dùi trống sau tai, Nora đeo kính và cầm sổ, Boris đeo băng trán, Priya đội mũ làm vườn, Gus đeo tạp dề, Rosa đội mũ đầu bếp nhỏ, Theo đeo bịt mắt ngủ trên trán, Walt quàng khăn có hình sao, Felix đeo tai nghe, Bea cầm dây dắt chó, June đeo kính lão có dây.
- **Bộ biểu cảm tối thiểu (5 trạng thái):** đứng yên, chờ trong khay, vui, khó chịu, ăn mừng. Mỗi trạng thái là một hoạt ảnh ngắn (≤ 1 giây, vòng lặp nhẹ cho đứng yên). Reduce Motion bật thì chỉ đổi khuôn mặt, không nhún nhảy.
- **Thú cưng là một phần của nhân vật:** mèo của Mabel và Biscuit của Bea xuất hiện trong căn hộ khi chủ được đặt vào. Đây là chi tiết dễ thương, tốt cho video quảng cáo.

## 4. Cư dân phụ (cho bộ sinh L61+)

- Bộ sinh cần nhiều hơn 12 người cho lưới 4×5. Cư dân phụ dùng **tên ngắn ngẫu nhiên từ danh sách 60 tên**, ngoại hình ghép từ bộ phận (tóc, áo, phụ kiện), không có luật đặc trưng và không thoại riêng (dùng thoại chung theo loại luật).
- Mỗi level của bộ sinh **có ít nhất 2 cư dân chính** trong 12 người, để giữ cảm giác "khu phố quen".
- Luật đặc trưng của cư dân chính được ưu tiên khi bộ sinh chọn luật (trọng số `npc.signature_weight`, mặc định 0,6 — giả thuyết). Chỉ số kiểm tra: tỷ lệ `level_complete` không đổi so với nhóm trọng số 0 trong A/B.

## 5. Dùng trong quảng cáo (PRD mục 7.1)

Mọi cảnh phải là gameplay có thật. Mỗi concept dưới đây dựng được từ một level có sẵn.

| Họ hook | Concept | Level nguồn |
|---|---|---|
| Giúp nhân vật | "Nora can't write. Dex won't stop drumming. Help her move." | L2, L38 |
| Giúp nhân vật | "Theo works nights. Find him a quiet floor." | L22 |
| Suýt sai | Đặt Nora ngay trên Gus, khói bay lên, Nora ho → hoàn tác → đặt đúng | L16 |
| Suýt sai | Đặt Mabel xa June, mèo buồn → kéo lại cạnh nhau, mèo vui | L1–10 |
| Thử thách | "Only 1 in 10 finish this building." (con số phải đúng với dữ liệu thật trước khi chạy) | L59 |
| Thư giãn | Tua nhanh cả tòa sáng đèn từng căn, nhạc nhẹ, mèo ngủ | Bất kỳ tòa đặc biệt |

- **Nhân vật "mặt tiền":** Mabel (ấm áp, có mèo) và cặp Nora–Dex (xung đột hài hước). Ba người này lên icon app và ảnh App Store đầu tiên.
- Câu "chỉ X% giải được" chỉ dùng khi số liệu thật cho phép, để không quảng cáo sai sự thật.

## 6. Dữ liệu trong gói level

Cư dân là nội dung phía client, nằm trong gói level (`t_puzzle_pack_manifest`) và file chuỗi bản địa hóa. Đề xuất cho PuzzleCore:

```json
// npcs.json: danh mục cư dân chính, dùng chung cho mọi gói
{ "nora": { "attrs": ["writer", "reading"], "sfx": "page_turn", "color": "#4A6FA5" },
  "dex":  { "attrs": ["musician"], "sfx": "drum_hit", "color": "#E0703A" } }

// Level dùng đúng định dạng ở 01-level-roadmap.md mục 9 (luật ở cấp level, có subject/object)
{ "id": "L2", "grid": [1, 3], "givens": [{"resident": "mabel", "at": [1, 1]}],
  "residents": [{"id": "nora"}, {"id": "dex"}, {"id": "mabel"}],
  "rules": [{"type": "NOT_ADJ", "subject": "nora", "object": "dex"}] }
```

- `id` của cư dân chính là chuỗi cố định (`mabel`, `june`, …), không đổi khi đổi tên hiển thị hay dịch.
- Màu ở đây là giả định để minh họa, họa sĩ sẽ chốt.

## 7. Đo lường

| Câu hỏi | Cách đo |
|---|---|
| Cư dân nào được yêu thích? | Khảo sát nhỏ trong app sau L30 ("Who's your favorite neighbor?"), tối đa 1 lần/người |
| Thoại "khó chịu" có giúp hiểu luật không? | A/B: có thoại và không thoại ở L2–9, so `auto_hint_shown` và thời gian giải |
| Nhân vật nào bán quảng cáo tốt? | CPI và tỷ lệ xem hết 3 giây theo nhân vật chính của mỗi creative |

## Câu hỏi cần bạn chốt
Đã tự chốt theo ủy quyền, ưu tiên người chơi:
- 12 cư dân, không có trẻ em, không ai là phản diện.
- Hài hước chỉ dựa vào thói quen, không dựa vào ngoại hình, tuổi, quốc tịch hay giới tính.
- Không lồng tiếng, chỉ có âm thanh ngắn.
- Thêm June, Rosa, Walt, Bea so với bản nháp 8 người, để mỗi luật mới đều có một cư dân giới thiệu.

Còn mở, cần họa sĩ: tạo hình cuối cùng và bảng màu.

## Backend cần làm
- Không cần đổi schema. Cư dân nằm trong gói level, server chỉ phát gói qua `t_puzzle_pack_manifest`.
- Nếu làm khảo sát "favorite neighbor": thêm sự kiện analytics `npc_favorite_vote` (`npc_id`). Chỉ là analytics, không cần bảng mới.
