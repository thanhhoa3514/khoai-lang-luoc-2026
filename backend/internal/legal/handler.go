// Package legal phát 3 trang HTML tĩnh (/privacy, /terms, /support) nhúng sẵn trong binary bằng embed.
package legal

import (
	_ "embed"
	"net/http"
)

var (
	//go:embed privacy.html
	privacyHTML []byte
	//go:embed terms.html
	termsHTML []byte
	//go:embed support.html
	supportHTML []byte
)

// Privacy phục vụ GET /privacy.
func Privacy(w http.ResponseWriter, _ *http.Request) { writeHTML(w, privacyHTML) }

// Terms phục vụ GET /terms.
func Terms(w http.ResponseWriter, _ *http.Request) { writeHTML(w, termsHTML) }

// Support phục vụ GET /support.
func Support(w http.ResponseWriter, _ *http.Request) { writeHTML(w, supportHTML) }

func writeHTML(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
