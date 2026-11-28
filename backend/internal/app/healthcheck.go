package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"
)

// Healthcheck cho Docker HEALTHCHECK (image distroless không có curl).
// Mặc định gọi /healthz cổng 8080; worker dùng HEALTHCHECK_URL=http://127.0.0.1:9090/healthz.
func Healthcheck(ctx context.Context) error {
	url := os.Getenv("HEALTHCHECK_URL")
	if url == "" {
		url = "http://127.0.0.1:8080/healthz"
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: status %d", resp.StatusCode)
	}
	return nil
}
