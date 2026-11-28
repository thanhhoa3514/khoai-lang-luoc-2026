# Trang pháp lý: Privacy, Terms, Support — Good Neighbors (v0.1)

*28/11/2026 · Thiết kế game · Không làm website: backend phát 3 trang HTML tĩnh (`07-softlaunch-analytics.md` mục 4.1)*

> Đây là bản nháp do thiết kế soạn, **không phải tư vấn pháp lý**. Nên nhờ người có chuyên môn đọc lại trước khi mở EU.

## 0. Dùng ở đâu

| Trang | Đường dẫn | Ai cần |
|---|---|---|
| Chính sách quyền riêng tư | `GET /privacy` | App Store Connect (Privacy Policy URL), CMP của AppLovin MAX, màn Cài đặt |
| Điều khoản | `GET /terms` | Màn Cài đặt, paywall Plus (Apple yêu cầu link điều khoản và chính sách cạnh nút đăng ký gói) |
| Hỗ trợ | `GET /support` | App Store Connect (Support URL), màn Cài đặt |

**Yêu cầu kỹ thuật cho trang:**
- HTML tĩnh, một file mỗi trang, CSS nhúng sẵn. Không JavaScript, không font hay ảnh từ bên ngoài, không tracker.
- Đọc tốt trên điện thoại (`viewport`), có giao diện tối theo `prefers-color-scheme`.
- Chỉ tiếng Anh ở bản đầu.
- Các chỗ `{...}` là giá trị bạn điền trước khi phát hành (mục "Câu hỏi cần bạn chốt").

**Trong app (client):** Cài đặt có các mục Privacy Policy, Terms, Support (mở bằng `SFSafariViewController`), **Privacy settings** (mở lại CMP), **Export my data** (`GET /v1/account/export`) và **Delete account** (`DELETE /v1/account`). Apple bắt buộc có nút xóa tài khoản trong app.

## 1. Nội dung `/privacy`

**Privacy Policy — Good Neighbors**
*Effective {EFFECTIVE_DATE}*

Good Neighbors is made by {DEVELOPER_NAME} ("we"). This policy explains what we collect, why, and the choices you have.

**What we collect**
- **Game account.** A random account ID created when you first open the game. No name or email is needed to play.
- **Sign in with Apple (optional).** If you choose it, we store an identifier Apple gives us so you can restore progress on another device. We do not receive your email unless you choose to share it with Apple's "Share My Email".
- **Device information.** A one-way hashed device identifier, device platform, OS and app version, country, language and time zone. Time zone is used to send reminders at the right local hour.
- **Game data.** Your progress, Daily results and streaks, items and cosmetics.
- **Purchases.** Apple processes all payments. We receive transaction records (product, date, status) to deliver what you bought. We never see your card details.
- **Notifications.** If you allow notifications, we store a push token to send reminders. You can turn them off in iOS Settings or in the game.

**Third-party services**
- **Google Firebase Analytics and Crashlytics:** anonymous usage events (for example, levels started and completed) and crash reports, used to fix bugs and improve the game.
- **AppLovin MAX and its advertising partners:** to show ads. If you allow tracking in Apple's prompt, they may use your device's advertising identifier to personalize ads. If you do not, ads are not personalized using that identifier. In the EU, EEA, UK and Switzerland we ask for your consent first, and you can change it anytime in Settings → Privacy settings.
- **Apple:** in-app purchases, Sign in with Apple and push notifications.

We do not sell your personal data.

**Your choices and rights**
- **Export:** Settings → Export my data gives you a copy of the data we hold about you.
- **Delete:** Settings → Delete account removes your account and game data. Purchases already made cannot be restored after deletion. If you used Sign in with Apple, we also revoke the app's access with Apple.
- Depending on where you live (for example, under GDPR or UK GDPR), you may also have the right to correct, restrict or object to processing, and to complain to your local data protection authority.

**Data retention.** We keep data while your account is active. After you delete your account, it is removed from our systems, and from backups within {BACKUP_RETENTION_DAYS} days. Purchase records may be kept longer where the law requires.

**Where data is stored.** Our servers are located in {SERVER_REGION}. Third-party services may process data in other countries under their own safeguards.

**Children.** Good Neighbors is not directed at children under 13, and we do not knowingly collect their personal data.

**Changes.** If we change this policy, we will update the date above and, for important changes, tell you in the game.

**Contact:** {CONTACT_EMAIL}

## 2. Nội dung `/terms`

**Terms of Use — Good Neighbors**
*Effective {EFFECTIVE_DATE}*

By playing Good Neighbors you agree to these terms and to Apple's Licensed Application End User License Agreement (EULA).

- **The game.** You get a personal, non-transferable license to play. Please do not cheat, reverse engineer, or interfere with our servers.
- **Items and cosmetics.** In-game items (such as hints) and cosmetics have no cash value, cannot be traded or exchanged for money, and are a license to use inside the game, not property.
- **Purchases.** All purchases are processed by Apple. Refunds are handled by Apple under its policies (reportaproblem.apple.com). Consumable items used before a refund may be removed from your balance.
- **Plus subscription.** Plus renews automatically until you cancel. Your Apple account is charged within 24 hours before each renewal period. Manage or cancel it in iOS Settings → Apple ID → Subscriptions. Cancelling stops future renewals; you keep Plus until the current period ends. If a free trial is offered, any unused part of it ends when you subscribe.
- **Ads.** The free version shows ads. Ads are never required to finish any level.
- **Accounts.** We may suspend accounts that cheat or abuse the service.
- **Changes and availability.** We may update, change or stop features. If we ever shut the game down, we will give at least 30 days' notice in the game.
- **Liability.** The game is provided "as is". To the extent the law allows, we are not liable for indirect losses. Nothing here limits rights you have under consumer law in your country.
- **Law.** These terms are governed by the laws of {GOVERNING_LAW}, without removing protections your local consumer law gives you.

**Contact:** {CONTACT_EMAIL}

## 3. Nội dung `/support`

**Support — Good Neighbors**

Need help? Email **{CONTACT_EMAIL}** with your app version (Settings, bottom of the screen). We usually reply within {REPLY_DAYS} business days.

**Common questions**
- **I bought something but didn't get it.** Open the shop and tap **Restore Purchases**.
- **How do I move my progress to a new device?** On the old device, tap **Save progress** (Sign in with Apple). Then sign in with the same Apple ID on the new device.
- **I missed a day. Is my streak gone?** One missed day per week is covered automatically. Your best streak is always kept.
- **How do I cancel Plus?** iOS Settings → Apple ID → Subscriptions → Good Neighbors.
- **How do I request a refund?** Through Apple: reportaproblem.apple.com.
- **How do I delete my account or get my data?** Settings → Delete account, or Settings → Export my data.

Privacy Policy: /privacy · Terms: /terms

## Câu hỏi cần bạn chốt
Các giá trị cần điền vào trang trước khi phát hành:
1. **{DEVELOPER_NAME}:** tên hiện trên App Store (cá nhân hay công ty, giống 2 app kia).
2. **{CONTACT_EMAIL}:** email hỗ trợ. Nên dùng email riêng cho hỗ trợ, không dùng email cá nhân, vì nó hiện công khai.
3. **{GOVERNING_LAW}:** thường là nước bạn đăng ký tài khoản developer.
4. **{SERVER_REGION}:** nước đặt VPS.
5. **{BACKUP_RETENTION_DAYS}:** số ngày giữ bản backup DB (hỏi Gemini, xem cấu hình backup ở `deploy/`).

Đã tự chốt: chỉ tiếng Anh; không JavaScript hay tracker trên trang; cam kết báo trước 30 ngày nếu đóng game (giả thuyết, giúp người chơi yên tâm mua Plus); `{REPLY_DAYS}` = 3.

## Backend cần làm
- Nhúng 3 file HTML bằng `embed` và phát ở `GET /privacy`, `GET /terms`, `GET /support`: route công khai, không cần auth, có rate limit nhẹ như các route `pub` khác. Header `Content-Type: text/html; charset=utf-8`, `Cache-Control: public, max-age=3600`.
- Ba đường dẫn này phải truy cập được từ internet qua HTTPS trên cùng tên miền với API, vì App Store Connect và CMP mở chúng bằng trình duyệt.
- Nội dung lấy từ mục 1–3, chuyển sang HTML đơn giản theo yêu cầu ở mục 0. Thay `{...}` khi người dùng gửi giá trị.
- `DELETE /v1/account` và `GET /v1/account/export` đã có trong `internal/app/routes.go`; chỉ cần xác nhận xóa tài khoản có revoke token Sign in with Apple (`ExecuteDelete` đã làm) và cho biết thời gian giữ backup.
- Không cần đổi schema.
