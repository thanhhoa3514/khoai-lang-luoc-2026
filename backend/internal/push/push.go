// Package push: gửi APNs nhắc giữ streak vào 19h giờ địa phương theo timezone của thiết bị.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/semaphore"

	"github.com/goodneighbors/backend/internal/daily"
	"github.com/goodneighbors/backend/internal/remoteconfig"
	"github.com/goodneighbors/backend/internal/store/dbgen"
)

// ErrUnregistered khi APNs trả 410 (token hết hạn/gỡ app) => tắt push trên thiết bị đó.
var ErrUnregistered = errors.New("push: apns token không còn hợp lệ")

// Sender gửi thông báo push tới một thiết bị iOS (không log push token).
type Sender interface {
	Send(ctx context.Context, deviceToken, title, body string, custom map[string]any) error
}

// APNsClient gửi thông báo qua HTTP/2 APNs token-based auth (ES256 .p8).
type APNsClient struct {
	host       string
	topic      string
	keyID      string
	teamID     string
	privKey    *ecdsa.PrivateKey
	httpClient *http.Client
	log        *slog.Logger
	now        func() time.Time

	mu        sync.Mutex
	cachedJWT string
	cachedExp time.Time
}

// NewAPNsClient tạo client APNs. Nếu thiếu private key (dev local), trả client ở chế độ no-op có cảnh báo.
func NewAPNsClient(host, bundleID, keyID, teamID, privKeyPEM string, log *slog.Logger) (*APNsClient, error) {
	c := &APNsClient{
		host:       strings.TrimRight(host, "/"),
		topic:      bundleID,
		keyID:      keyID,
		teamID:     teamID,
		httpClient: &http.Client{Timeout: 5 * time.Second},
		log:        log,
		now:        time.Now,
	}
	if privKeyPEM != "" {
		k, err := parseP8Key(privKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse apns key: %w", err)
		}
		c.privKey = k
	}
	return c, nil
}

// Send gửi một notification alert tới APNs.
func (c *APNsClient) Send(ctx context.Context, deviceToken, title, body string, custom map[string]any) error {
	if c.privKey == nil || c.keyID == "" || c.teamID == "" || c.topic == "" {
		if c.log != nil {
			c.log.DebugContext(ctx, "apns chưa cấu hình khóa, bỏ qua gửi push")
		}
		return nil
	}
	jwtTok, err := c.providerToken()
	if err != nil {
		return err
	}
	payload := map[string]any{
		"aps": map[string]any{
			"alert": map[string]string{
				"title": title,
				"body":  body,
			},
			"sound": "default",
		},
	}
	for k, v := range custom {
		payload[k] = v
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.host+"/3/device/"+deviceToken, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "bearer "+jwtTok)
	req.Header.Set("apns-topic", c.topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "5")
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("apns request: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusGone:
		return ErrUnregistered
	case http.StatusBadRequest:
		if strings.Contains(string(respBody), "BadDeviceToken") || strings.Contains(string(respBody), "Unregistered") {
			return ErrUnregistered
		}
		return fmt.Errorf("apns 400: %s", string(respBody))
	default:
		return fmt.Errorf("apns status %d", resp.StatusCode)
	}
}

func (c *APNsClient) providerToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now().UTC()
	if c.cachedJWT != "" && now.Before(c.cachedExp) {
		return c.cachedJWT, nil
	}
	hdr, err := json.Marshal(map[string]string{"alg": "ES256", "kid": c.keyID})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{"iss": c.teamID, "iat": now.Unix()})
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, c.privKey, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	tok := input + "." + base64.RawURLEncoding.EncodeToString(sig)
	c.cachedJWT = tok
	c.cachedExp = now.Add(45 * time.Minute)
	return tok, nil
}

func parseP8Key(pemStr string) (*ecdsa.PrivateKey, error) {
	blk, _ := pem.Decode([]byte(pemStr))
	if blk == nil {
		return nil, errors.New("PEM không hợp lệ")
	}
	if k, err := x509.ParsePKCS8PrivateKey(blk.Bytes); err == nil {
		ec, ok := k.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("khóa APNs không phải ECDSA")
		}
		return ec, nil
	}
	return x509.ParseECPrivateKey(blk.Bytes)
}

// IgnoreBackoffConfig là cấu trúc payload của remote config key "push.ignore_backoff"
// (design/06-daily-share-streak.md mục 6 & 7).
type IgnoreBackoffConfig struct {
	IgnoredDays          int `json:"ignored_days"`
	FallbackIntervalDays int `json:"fallback_interval_days"`
}

// DefaultIgnoreBackoff khớp design/06: 3 ngày liền không mở app sau push => giảm còn 1 lần / 7 ngày.
func DefaultIgnoreBackoff() IgnoreBackoffConfig {
	return IgnoreBackoffConfig{
		IgnoredDays:          3,
		FallbackIntervalDays: 7,
	}
}

// ShouldRemindStreak quyết định có nên bắn push tại nowUTC hay không (hàm thuần).
// Điều kiện: đang là 19h giờ địa phương, hôm nay chưa nhắc, hôm nay chưa chơi Daily.
// Nếu bị lờ (lastActiveAt trước lastPushed và đã >= ignored_days không hoạt động),
// tự giảm tần suất còn mỗi fallback_interval_days; mở lại app thì quay về hằng ngày.
// Trả (localToday, liveStreak, shouldSend).
func ShouldRemindStreak(
	nowUTC time.Time,
	timezone string,
	lastPushed *daily.Date,
	lastActiveAt time.Time,
	lastDaily daily.Date,
	currentStreak int32,
	freezeWeekKey int32,
	backoff IgnoreBackoffConfig,
) (daily.Date, int32, bool) {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return daily.Date{}, 0, false
	}
	localNow := nowUTC.In(loc)
	if localNow.Hour() != 19 {
		return daily.Date{}, 0, false
	}
	today := daily.DateOf(localNow)
	if lastPushed != nil && lastPushed.String() == today.String() {
		return today, 0, false
	}
	if lastDaily.String() == today.String() {
		return today, 0, false
	}
	live := daily.Live(currentStreak, lastDaily, freezeWeekKey, today)

	if backoff.IgnoredDays <= 0 {
		backoff.IgnoredDays = DefaultIgnoreBackoff().IgnoredDays
	}
	if backoff.FallbackIntervalDays <= 0 {
		backoff.FallbackIntervalDays = DefaultIgnoreBackoff().FallbackIntervalDays
	}

	// Theo dõi "bị lờ" bằng last_active_at so với last_streak_push_date (không đổi schema).
	if lastPushed != nil && !lastActiveAt.IsZero() {
		lastActiveDate := daily.DateOf(lastActiveAt.In(loc))
		ignoredPush := lastActiveDate.Days() < lastPushed.Days()
		inactiveDays := today.Days() - lastActiveDate.Days()
		if ignoredPush && inactiveDays >= int64(backoff.IgnoredDays) {
			if today.Days()-lastPushed.Days() < int64(backoff.FallbackIntervalDays) {
				return today, live, false
			}
		}
	}
	return today, live, true
}

// CopyConfig là cấu trúc payload của remote config key "push.copy" (design/03 & 06).
type CopyConfig struct {
	StreakReminder map[string][]string `json:"streak_reminder"`
	StreakAtRisk   map[string][]string `json:"streak_at_risk"`
}

// SelectStreakCopy chọn câu nhắc theo nhân vật dựa trên ngôn ngữ thiết bị và xoay vòng theo ngày.
// Khi streak >= 3 ưu tiên nhóm câu streak_at_risk (thay thế {streak}); thiếu thì fallback sang streak_reminder rồi câu mặc định.
func SelectStreakCopy(cfg CopyConfig, locale string, today daily.Date, streak int32) string {
	var lines []string
	if streak >= 3 {
		lines = pickLocalizedLines(cfg.StreakAtRisk, locale)
	}
	if len(lines) == 0 {
		lines = pickLocalizedLines(cfg.StreakReminder, locale)
	}
	if len(lines) == 0 {
		if streak > 0 {
			return fmt.Sprintf("Your %d-day Daily Puzzle streak is waiting for you tonight.", streak)
		}
		return "Today's Daily Puzzle is ready for you."
	}
	dayIdx := today.Time().Unix() / 86400
	if dayIdx < 0 {
		dayIdx = -dayIdx
	}
	line := lines[int(dayIdx)%len(lines)]
	return strings.ReplaceAll(line, "{streak}", strconv.Itoa(int(streak)))
}

func pickLocalizedLines(byLang map[string][]string, locale string) []string {
	if len(byLang) == 0 {
		return nil
	}
	norm := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(locale, "_", "-")))
	// 1. Khớp chính xác mã locale (ví dụ "en-us" hoặc "fr").
	if norm != "" {
		if lines := lookupLangInsensitive(byLang, norm); len(lines) > 0 {
			return lines
		}
		// 2. Khớp mã ngôn ngữ gốc trước dấu '-' (ví dụ "en-US" -> "en").
		if base, _, ok := strings.Cut(norm, "-"); ok && base != "" {
			if lines := lookupLangInsensitive(byLang, base); len(lines) > 0 {
				return lines
			}
		}
	}
	// 3. Fallback tiếng Anh.
	return lookupLangInsensitive(byLang, "en")
}

func lookupLangInsensitive(m map[string][]string, key string) []string {
	if v, ok := m[key]; ok {
		return v
	}
	for k, v := range m {
		if strings.EqualFold(strings.ReplaceAll(k, "_", "-"), key) {
			return v
		}
	}
	return nil
}

// StreakReminderService chạy định kỳ mỗi 15 phút để gửi push giữ streak.
type StreakReminderService struct {
	pool   *pgxpool.Pool
	sender Sender
	cfg    *remoteconfig.Store
	log    *slog.Logger
	now    func() time.Time
}

// NewStreakReminderService tạo service nhắc giữ streak.
func NewStreakReminderService(pool *pgxpool.Pool, sender Sender, cfg *remoteconfig.Store, log *slog.Logger) *StreakReminderService {
	return &StreakReminderService{pool: pool, sender: sender, cfg: cfg, log: log, now: time.Now}
}

func (s *StreakReminderService) loadCopyConfig(ctx context.Context) CopyConfig {
	if s.cfg == nil {
		return CopyConfig{}
	}
	raw, ok, err := s.cfg.RawPayload(ctx, "push.copy")
	if err != nil {
		if s.log != nil {
			s.log.WarnContext(ctx, "đọc remote config push.copy lỗi, dùng câu mặc định", "err", err)
		}
		return CopyConfig{}
	}
	if !ok {
		return CopyConfig{}
	}
	var c CopyConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		if s.log != nil {
			s.log.WarnContext(ctx, "push.copy JSON không hợp lệ, dùng câu mặc định", "err", err)
		}
		return CopyConfig{}
	}
	return c
}

func (s *StreakReminderService) loadBackoffConfig(ctx context.Context) IgnoreBackoffConfig {
	def := DefaultIgnoreBackoff()
	if s.cfg == nil {
		return def
	}
	raw, ok, err := s.cfg.RawPayload(ctx, "push.ignore_backoff")
	if err != nil || !ok {
		return def
	}
	var c IgnoreBackoffConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		if s.log != nil {
			s.log.WarnContext(ctx, "push.ignore_backoff JSON không hợp lệ, dùng mặc định", "err", err)
		}
		return def
	}
	if c.IgnoredDays <= 0 {
		c.IgnoredDays = def.IgnoredDays
	}
	if c.FallbackIntervalDays <= 0 {
		c.FallbackIntervalDays = def.FallbackIntervalDays
	}
	return c
}

// Run quét các thiết bị đủ điều kiện và gửi push với độ đồng thời giới hạn (10 worker).
func (s *StreakReminderService) Run(ctx context.Context) (sent int, disabled int, err error) {
	q := dbgen.New(s.pool)
	rows, err := q.ListStreakPushCandidates(ctx, 1000)
	if err != nil {
		return 0, 0, fmt.Errorf("list push candidates: %w", err)
	}
	copyCfg := s.loadCopyConfig(ctx)
	backoffCfg := s.loadBackoffConfig(ctx)
	nowUTC := s.now().UTC()
	sem := semaphore.NewWeighted(10)
	var (
		mu sync.Mutex
		g  errgroup.Group
	)
	for _, r := range rows {
		if !r.PushToken.Valid || !r.Timezone.Valid || !r.LastDailyDate.Valid {
			continue
		}
		var lastPushed *daily.Date
		if r.LastStreakPushDate.Valid {
			d := daily.DateOf(r.LastStreakPushDate.Time.UTC())
			lastPushed = &d
		}
		lastActive := r.LastActiveAt.Time
		if r.LastSeenAt.Valid && r.LastSeenAt.Time.After(lastActive) {
			lastActive = r.LastSeenAt.Time
		}
		lastDaily := daily.DateOf(r.LastDailyDate.Time.UTC())
		today, liveStreak, ok := ShouldRemindStreak(
			nowUTC, r.Timezone.String, lastPushed, lastActive,
			lastDaily, r.CurrentStreak, r.FreezeWeekKey.Int32, backoffCfg,
		)
		if !ok {
			continue
		}

		if err := sem.Acquire(ctx, 1); err != nil {
			return sent, disabled, err
		}
		cand := r
		body := SelectStreakCopy(copyCfg, cand.Locale.String, today, liveStreak)
		pushType := "streak_reminder"
		if liveStreak >= 3 {
			pushType = "streak_at_risk"
		}
		g.Go(func() error {
			defer sem.Release(1)
			sendErr := s.sender.Send(
				ctx,
				cand.PushToken.String,
				"Keep your streak alive!",
				body,
				map[string]any{"type": pushType, "date": today.String()},
			)
			if errors.Is(sendErr, ErrUnregistered) {
				if dErr := q.DisableDevicePush(ctx, cand.DeviceID); dErr != nil && s.log != nil {
					s.log.WarnContext(ctx, "tắt push thiết bị lỗi", "device_id", cand.DeviceID, "err", dErr)
				}
				mu.Lock()
				disabled++
				mu.Unlock()
				return nil
			}
			if sendErr != nil {
				if s.log != nil {
					s.log.WarnContext(ctx, "gửi push streak lỗi", "device_id", cand.DeviceID, "err", sendErr)
				}
				return nil
			}
			if mErr := q.MarkDeviceStreakPushed(ctx, dbgen.MarkDeviceStreakPushedParams{
				ID:                 cand.DeviceID,
				LastStreakPushDate: pgtype.Date{Time: today.Time(), Valid: true},
			}); mErr != nil && s.log != nil {
				s.log.WarnContext(ctx, "đánh dấu đã push lỗi", "device_id", cand.DeviceID, "err", mErr)
			}
			mu.Lock()
			sent++
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()
	return sent, disabled, nil
}
