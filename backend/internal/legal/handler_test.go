package legal_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/goleak"

	"github.com/goodneighbors/backend/internal/legal"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func TestLegalPages(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		handler      http.HandlerFunc
		placeholders []string
	}{
		{
			name:         "privacy",
			handler:      legal.Privacy,
			placeholders: []string{"{EFFECTIVE_DATE}", "{DEVELOPER_NAME}", "{BACKUP_RETENTION_DAYS}", "{SERVER_REGION}", "{CONTACT_EMAIL}"},
		},
		{
			name:         "terms",
			handler:      legal.Terms,
			placeholders: []string{"{EFFECTIVE_DATE}", "{GOVERNING_LAW}", "{CONTACT_EMAIL}"},
		},
		{
			name:         "support",
			handler:      legal.Support,
			placeholders: []string{"{CONTACT_EMAIL}", "{REPLY_DAYS}"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			tc.handler(rec, httptest.NewRequest(http.MethodGet, "/"+tc.name, http.NoBody))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, muốn 200", rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
				t.Fatalf("Content-Type = %q", ct)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=3600" {
				t.Fatalf("Cache-Control = %q", cc)
			}
			body := rec.Body.String()
			if strings.Contains(strings.ToLower(body), "<script") {
				t.Fatal("trang pháp lý không được chứa JavaScript")
			}
			if !strings.Contains(body, "prefers-color-scheme: dark") {
				t.Fatal("thiếu hỗ trợ giao diện tối prefers-color-scheme")
			}
			for _, ph := range tc.placeholders {
				if !strings.Contains(body, ph) {
					t.Fatalf("thiếu placeholder %s trong trang %s", ph, tc.name)
				}
			}
		})
	}
}
