# **PRD — Good Neighbors (tên tạm)**

*Game logic puzzle cho iOS, thị trường Mỹ/châu Âu · Phiên bản 1.0 · 28/11/2026 · Bản nháp để ra quyết định*

## **1\. Tóm tắt quyết định**

* **Sản phẩm:** game logic puzzle chơi một tay. Mỗi level là một tòa nhà nhỏ; người chơi xếp cư dân vào căn hộ theo luật hàng xóm (ví dụ "tôi không muốn ở cạnh người chơi trống").  
* **Nền tảng và thị trường:** iOS trước. Mỹ, Canada, Anh, Đức, Pháp. Tiếng Anh trước. Không nhắm Đông Nam Á.  
* **Mô hình thu tiền:** hybrid, gồm rewarded ads, quảng cáo xen kẽ có kiểm soát, IAP và gói thuê bao nhẹ.  
* **Luận điểm chiến lược:** cơ chế xếp theo luật dễ bị clone, nên lợi thế phải nằm ở bốn thứ khác: (1) bộ sinh level bảo đảm không bao giờ phải đoán, (2) gợi ý giải thích được vì sao, (3) nhân vật hài hước để làm quảng cáo, (4) puzzle hằng ngày có thể chia sẻ.  
* **Phạm vi:** đây là bản 1.0 đầy đủ, không phải MVP. Chi phí viết code thấp, nên nút thắt thật là nhu cầu thị trường và chi phí mua người chơi (CPI), không phải năng lực build. Vì vậy kế hoạch dồn công sức vào bộ sinh level, công cụ làm quảng cáo và cổng quyết định.

## **2\. Đánh giá thẳng thắn về điểm khác biệt**

* **Cơ chế lõi (xếp theo luật hàng xóm): mức bảo vệ thấp.** Nhánh logic đang nóng và đã có đối thủ gần (That's My Seat, Family Tree). Ai cũng clone được trong vài tuần. Không dựa vào cơ chế để thắng.  
* **Level vô hạn, bảo đảm không phải đoán: mức bảo vệ trung bình đến cao.** Đây là phần kỹ thuật khó làm tốt: sinh level có đúng một lời giải, giải được chỉ bằng suy luận, và chấm độ khó theo kỹ thuật người chơi cần dùng. Giả thuyết của tôi là nhiều đối thủ chưa làm kỹ phần này; cần bạn xác minh bằng cách chơi thử 5–10 game đối thủ.  
* **Gợi ý giải thích được: mức trung bình, chưa kiểm chứng.** Solver sinh ra chuỗi suy luận bằng lời. Gợi ý biến thành thứ dạy người chơi chứ không chỉ "hiện đáp án". Cần test xem người chơi có thấy giá trị và có xem rewarded ad để mở không.  
* **Nhân vật và hài hước: mức trung bình, tích lũy dần.** Cư dân có tính cách riêng, lặp lại qua nhiều level và quảng cáo. Đây là con đường duy nhất tạo tài sản thương hiệu lâu dài, nhưng phải mất nhiều tháng mới có giá trị.  
* **Tốc độ làm creative quảng cáo: mức trung bình.** Ai có AI cũng làm được. Lợi thế chỉ có khi bạn có quy trình test đều đặn và biết bỏ nhanh cái không chạy.  
* **Puzzle hằng ngày có chia sẻ: mức trung bình nếu giữ chân tốt.** Giúp có kênh organic và giảm áp lực lên CPI. Chưa có bằng chứng cho thể loại này; cần test.

**Kết luận:** thắng hay thua phụ thuộc vào kinh tế quảng cáo (CPI so với LTV) và tốc độ học từ creative, không phụ thuộc vào việc cơ chế "độc nhất". Hãy xem đây là một khoản cược có kiểm soát với điều kiện dừng rõ ràng (mục 8), không phải dự án chắc thắng.

**Điều chưa kiểm chứng và phải xác minh trước khi build lớn:**

* Có game nào trong top 20 puzzle App Store Mỹ gần như giống hệt ý tưởng này không (nếu có, đổi vỏ hoặc luật).  
* Người chơi Mỹ/châu Âu có thích bối cảnh "hàng xóm" hài hước không (test bằng quảng cáo).  
* Gợi ý giải thích có tăng retention hay doanh thu không.

## **3\. Người chơi và nhu cầu**

* **Chân dung (giả định từ dữ liệu ngành):** người lớn 30–55 tuổi, nghiêng nữ ở thể loại puzzle, chơi trên iPhone bằng một tay, thường vừa xem TV vừa chơi hoặc giết thời gian giữa việc.  
* **Việc họ muốn làm:** khi có 3–5 phút rảnh, tôi muốn thấy mình thông minh mà không mệt.  
* **Insight chính:** người ta bỏ game logic khi phải đoán mò hoặc bí mà không biết sai ở đâu. Cảm giác "mình giỏi" quan trọng hơn độ khó.

## **4\. Nguyên tắc sản phẩm**

1. **Không bao giờ phải đoán.** Mọi level giải được bằng suy luận thuần túy.  
2. **Bí thì được dạy, không bị phạt.** Không có mạng sống, không có năng lượng.  
3. **Chơi một tay, 3–5 phút,** thoát giữa chừng không mất tiến độ.  
4. **Quảng cáo chỉ hiển thị thứ có thật trong game.** Vừa để qua chính sách Apple/Meta/TikTok, vừa giữ lòng tin.  
5. **Thư giãn là định vị.** Âm thanh, màu sắc, hoạt ảnh nhẹ; không có đồng hồ đếm ngược gây áp lực.  
6. **Nội dung do máy sinh, người kiểm duyệt bằng số liệu.**

## **5\. Gameplay**

### **5.1 Vòng lặp lõi**

Mở game, thấy một tòa nhà cắt ngang với các căn hộ trống. Dưới màn hình có các cư dân, mỗi người có một câu luật vui. Người chơi kéo cư dân vào căn hộ. Luật nào được thỏa thì sáng xanh, luật bị vi phạm thì cư dân tỏ vẻ khó chịu. Khi tất cả hài lòng, level hoàn thành và tòa nhà sáng đèn.

### **5.2 Loại luật**

* Cạnh nhau (trái/phải) hoặc không được cạnh nhau.  
* Trên hoặc dưới ai đó.  
* Cùng tầng hoặc khác tầng.  
* Ở tầng cố định hoặc cột cố định.  
* Chia sẻ thuộc tính (nghề, thú cưng, sở thích) với người ở cạnh.

Mỗi level dùng một tập con luật; level sau mở thêm loại luật dần để người chơi học từng cái.

### **5.3 Độ khó và "kỹ thuật suy luận"**

Solver giải mỗi level bằng các kỹ thuật theo thứ tự:

* **T1:** đặt thẳng theo luật trực tiếp.  
* **T2:** loại trừ ô.  
* **T3:** đối chiếu hai luật với nhau.  
* **T4:** phản chứng một bước (giả sử sai rồi chứng minh mâu thuẫn).

Điểm độ khó của level \= kỹ thuật cao nhất cần dùng \+ số bước \+ kích thước lưới (từ 2×2 đến khoảng 4×5). Một level hợp lệ phải giải được không cần quay lui hay đoán. Đường độ khó theo kiểu răng cưa: dễ, khó, dễ, khó hơn.

* Level 1–60: tuyển chọn tay để dạy cơ chế và tạo ấn tượng ban đầu.  
* Từ level 61 trở đi: sinh vô hạn từ bộ sinh, đi qua bộ lọc tự động (có đúng một lời giải, nằm trong dải độ khó, không lặp cấu trúc quá gần level trước).

### **5.4 Hệ thống gợi ý (ba bậc)**

* **Bậc 1 (miễn phí, giới hạn mỗi ngày):** làm sáng luật hoặc cư dân liên quan.  
* **Bậc 2:** chỉ ra căn hộ có thể đặt tiếp.  
* **Bậc 3:** giải thích bằng lời vì sao (sinh từ chuỗi suy luận của solver). Mở bằng rewarded ad hoặc gói thuê bao.

### **5.5 Tiến trình và meta nhẹ**

* Mỗi tòa nhà hoàn thành được thêm vào "khu phố" của người chơi. Khu phố là bản đồ sáng dần.  
* Nhân vật xuất hiện lặp lại, tạo quen thuộc và tạo chất liệu cho quảng cáo.  
* Giao diện tòa nhà (theme) là vật phẩm làm đẹp, không ảnh hưởng gameplay.  
* Không có kinh tế meta phức tạp (không tiền tệ, không crafting).

### **5.6 Puzzle hằng ngày**

* Mỗi ngày một tòa nhà giống nhau cho mọi người chơi (sinh từ seed theo ngày).  
* Kết quả chia sẻ được dưới dạng lưới emoji (thời gian, số gợi ý đã dùng), không lộ đáp án.  
* Chuỗi ngày liên tiếp (streak), có một lượt "đóng băng" miễn phí mỗi tuần.  
* Kho puzzle cũ là một phần của gói thuê bao.

## **6\. Kiếm tiền (đều là giả thuyết cần test)**

* **Rewarded ads:** mở gợi ý bậc 2/3, kiểm tra lỗi, bỏ qua một level khó; mỗi lần xem chỉ mở một lần dùng ngay, không cộng vào ví. Hoàn tác luôn miễn phí, không giới hạn. Người chơi chủ động chọn, không bị ép. Chi tiết: `design/02-item-economy.md`.  
* **Quảng cáo xen kẽ:** chỉ từ level 10 trở đi, tối đa một lần mỗi hai level, cách nhau ít nhất 90 giây, không hiện trong puzzle hằng ngày.  
* **IAP:** gỡ quảng cáo xen kẽ (khoảng 3,99–6,99 USD), gói gợi ý, giao diện tòa nhà.  
* **Thuê bao "Good Neighbors+":** không quảng cáo xen kẽ, gợi ý bậc 3 không giới hạn, kho puzzle hằng ngày. Giá thử: khoảng 3,99 USD/tháng và 24,99 USD/năm.  
* **Nguyên tắc:** không bán lợi thế ép buộc. Gợi ý nên bán ở dạng "được dạy", không phải "qua màn".

## **7\. Tăng trưởng**

### **7.1 Máy sản xuất creative quảng cáo**

* Thư viện 8–12 nhân vật, mỗi người có một tính cách và một câu thoại đặc trưng.  
* Ba họ hook cần test: (a) **"giúp nhân vật"** (người hàng xóm đang tức giận, bạn xử lý giúp), (b) **suýt thua/sai** (một nước đi gần đúng nhưng hỏng), (c) **chữ thử thách** (kiểu "chỉ 1% giải được"). Bổ sung hook thư giãn.  
* Mỗi tuần làm khoảng 10 concept khác biệt thật sự (khác hook, khác nhịp, không chỉ đổi nền). Dùng AI để viết kịch bản, tạo biến thể và hỗ trợ dựng.  
* Mọi cảnh trong quảng cáo phải là gameplay có thật.  
* Quy tắc loại bỏ: sau một lượng ngân sách test cố định, concept nào CPI vượt ngưỡng thì dừng.

### **7.2 Kênh**

* TikTok và Meta cho test hook (ngân sách test mỗi ngày khoảng 20–50 lần CPI mục tiêu).  
* Apple Search Ads với từ khóa liên quan logic puzzle, brain games.  
* Mạng quảng cáo trong game (qua mediation) khi đã có dữ liệu.

### **7.3 Organic**

* Lưới chia sẻ của puzzle hằng ngày.  
* ASO: tối ưu từ khóa và Custom Product Pages theo từng họ hook để đồng bộ với quảng cáo.  
* Nội dung ngắn có nhân vật trên TikTok/Instagram.

### **7.4 Cổng ngân sách**

Chỉ tăng ngân sách khi doanh thu dự báo trong cửa sổ hoàn vốn mà bạn chịu được (khoảng 30 ngày) đạt từ 100% chi phí mua người trở lên.

## **8\. Chỉ số và cổng quyết định**

Các ngưỡng dưới đây là **giả định của tôi**, cần hiệu chỉnh sau tuần đầu soft launch.

* **Cổng A (tuần 1–2 soft launch):** D1 từ 38% trở lên; không crash (tỷ lệ phiên không crash từ 99,5%); hoàn thành level 1–10 từ 70%.  
* **Cổng B (tuần 3–4):** D7 từ 14%; từ 3 phiên mỗi ngày; từ 25% người chơi hoạt động xem ít nhất một rewarded ad mỗi ngày.  
* **Cổng C (scale):** doanh thu dự báo D30 từ 100% chi phí mua người trở lên ở ít nhất một nhóm creative và một thị trường.  
* **Điều kiện dừng hoặc đổi vỏ:** sau ba vòng creative (khoảng 30 concept) mà không concept nào có CPI dưới ngưỡng hòa vốn, hoặc phát hiện đối thủ gần giống hệt đang chiếm top 20\. Khi đó hoặc đổi vỏ/luật, hoặc dừng và dùng bộ sinh level cho dự án khác.

## **9\. Kỹ thuật**

* **Client:** Swift với SwiftUI và SpriteKit cho iOS. Lý do: chỉ nhắm iOS, nhẹ, viết bằng AI dễ hơn so với dự án Unity phụ thuộc editor. Đánh đổi: muốn ra Android sau này phải làm lại.  
* **PuzzleCore (Swift package):** bộ sinh level, solver, bộ chấm độ khó, bộ sinh lời giải thích. Chạy tất định theo seed, dùng chung giữa công cụ dòng lệnh và ứng dụng.  
* **Công cụ dòng lệnh:** sinh hàng loạt level, kiểm tra tính hợp lệ (đúng một lời giải, giải được không cần đoán), xuất gói level dạng JSON.  
* **Backend tối thiểu:** cấu hình từ xa, phát gói level qua CDN, nhận sự kiện phân tích, xác thực hóa đơn StoreKit 2\. Puzzle hằng ngày sinh từ seed theo ngày, kiểm tra thời gian server.  
* **SDK:** mediation quảng cáo (AppLovin MAX hoặc tương đương), đo lường và attribution (SKAdNetwork/AdAttributionKit), phân tích sự kiện, ATT, và CMP cho đồng ý quảng cáo ở EU (GDPR).  
* **Kiểm thử:** property test cho solver (đúng một lời giải, không cần đoán, đúng điểm độ khó), snapshot test cho giao diện.  
* **Ngôn ngữ:** tiếng Anh trước; luật được viết bằng mẫu câu an toàn ngữ pháp để dịch sang Đức, Pháp, Tây Ban Nha sau cổng B.

## **10\. Lộ trình (ước tính)**

* **Giai đoạn A, khoảng 1–2 tuần:** PuzzleCore. Cổng: sinh 1.000 level hợp lệ, độ khó tăng đúng kỳ vọng.  
* **Giai đoạn B, khoảng 3–4 tuần:** client, nghệ thuật, âm thanh, 60 level tuyển chọn, SDK, puzzle hằng ngày, thuê bao.  
* **Giai đoạn C, khoảng 3–4 tuần:** soft launch ở một thị trường tiếng Anh nhỏ (ví dụ Canada, Úc hoặc New Zealand; cần xác minh chi phí và hành vi người chơi), chạy 2–3 vòng creative, hiệu chỉnh ngưỡng. *Đã chốt 28/11/2026: đi đường 0 đồng trước (TestFlight công khai, phát hành tự nhiên), chỉ chi tiền mua người khi đạt cổng A. Chi tiết: `design/07-softlaunch-analytics.md` mục 4.*  
* **Giai đoạn D:** qua cổng thì mở rộng sang Mỹ và châu Âu; không qua thì dừng hoặc đổi vỏ theo mục 8\.

## **11\. Rủi ro và câu hỏi mở**

* **Kinh tế quảng cáo iOS Mỹ/châu Âu** đắt và có thể không hoàn vốn. Giảm rủi ro bằng cổng quyết định và ngân sách test giới hạn.  
* **Clone nhanh:** nếu thành công, đối thủ chép luật. Đối phó bằng tốc độ ra nội dung, nhân vật và chất lượng gợi ý.  
* **Chính sách:** Apple, Meta, TikTok có thể từ chối quảng cáo hiển thị gameplay không có thật.  
* **Mệt mỏi nội dung:** luật lặp lại; bộ sinh phải đa dạng cấu trúc.  
* **Hài hước khác văn hóa:** test từng thị trường.  
* **Câu hỏi mở:** nhân lực làm đồ họa và âm thanh; ngân sách test quảng cáo; kiểm tra thương hiệu và tên; thời gian bạn dành được mỗi tuần.

## **12\. Không làm trong phiên bản này**

* Không có mạng sống hay năng lượng.  
* Không có tính năng xã hội phức tạp ngoài chia sẻ kết quả.  
* Không làm 3D.  
* Không có kinh tế meta phức tạp.  
* Không nhắm trẻ em (tránh COPPA).