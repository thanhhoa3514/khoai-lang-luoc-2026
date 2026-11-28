// Package billing: xác thực giao dịch StoreKit 2 (JWS x5c), nhận và xử lý webhook App Store V2.
package billing

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Sentinel errors cho billing.
var (
	ErrInvalidJWS      = errors.New("billing: JWS không hợp lệ")
	ErrAccountMismatch = errors.New("billing: appAccountToken không khớp user")
	ErrUnknownProduct  = errors.New("billing: product_id không hợp lệ")
)

// TransactionPayload khớp JWSTransactionDecodedPayload của Apple StoreKit 2.
type TransactionPayload struct {
	TransactionID         string `json:"transactionId"`
	OriginalTransactionID string `json:"originalTransactionId"`
	BundleID              string `json:"bundleId"`
	ProductID             string `json:"productId"`
	Type                  string `json:"type"` // Consumable | Non-Consumable | Auto-Renewable Subscription
	Quantity              int32  `json:"quantity"`
	Price                 *int64 `json:"price,omitempty"` // milliunits
	Currency              string `json:"currency,omitempty"`
	Storefront            string `json:"storefront,omitempty"`
	PurchaseDate          int64  `json:"purchaseDate"` // unix ms
	ExpiresDate           *int64 `json:"expiresDate,omitempty"`
	RevocationDate        *int64 `json:"revocationDate,omitempty"`
	RevocationReason      *int16 `json:"revocationReason,omitempty"`
	AppAccountToken       string `json:"appAccountToken,omitempty"`
	Environment           string `json:"environment"` // Production | Sandbox
	SignedDate            int64  `json:"signedDate"`  // unix ms
	RawJSON               []byte `json:"-"`
}

// RenewalInfoPayload khớp JWSRenewalInfoDecodedPayload của Apple.
type RenewalInfoPayload struct {
	OriginalTransactionID  string `json:"originalTransactionId"`
	ProductID              string `json:"productId"`
	AutoRenewStatus        int32  `json:"autoRenewStatus"` // 1 = on, 0 = off
	ExpirationIntent       *int32 `json:"expirationIntent,omitempty"`
	GracePeriodExpiresDate *int64 `json:"gracePeriodExpiresDate,omitempty"`
	IsInBillingRetryPeriod *bool  `json:"isInBillingRetryPeriod,omitempty"`
	SignedDate             int64  `json:"signedDate"`
}

// NotificationData là trường data bên trong ResponseBodyV2DecodedPayload.
type NotificationData struct {
	BundleID              string `json:"bundleId"`
	Environment           string `json:"environment"`
	SignedTransactionInfo string `json:"signedTransactionInfo,omitempty"`
	SignedRenewalInfo     string `json:"signedRenewalInfo,omitempty"`
}

// NotificationPayload khớp ResponseBodyV2DecodedPayload của Apple App Store Server Notifications V2.
type NotificationPayload struct {
	NotificationUUID string           `json:"notificationUUID"`
	NotificationType string           `json:"notificationType"`
	Subtype          string           `json:"subtype,omitempty"`
	SignedDate       int64            `json:"signedDate"` // unix ms
	Data             NotificationData `json:"data"`
	RawJSON          []byte           `json:"-"`
}

// Verifier xác thực chữ ký JWS (x5c + Apple Root CA) cho transaction, notification và renewal info.
type Verifier interface {
	VerifyTransaction(signedJWS string) (TransactionPayload, error)
	VerifyNotification(signedJWS string) (NotificationPayload, error)
	VerifyRenewalInfo(signedJWS string) (RenewalInfoPayload, error)
}

// JWSVerifier kiểm tra chuỗi chứng chỉ x5c ES256 theo đặc tả Apple StoreKit 2.
type JWSVerifier struct {
	bundleID        string
	roots           *x509.CertPool
	allowUnverified bool
	now             func() time.Time
}

// NewJWSVerifier tạo verifier với Apple Root CA PEM (hoặc test CA).
// allowUnverified chỉ được bật trong môi trường dev/test khi không cung cấp Root CA.
func NewJWSVerifier(bundleID, rootCAPEM string, allowUnverified bool) (*JWSVerifier, error) {
	v := &JWSVerifier{
		bundleID:        bundleID,
		allowUnverified: allowUnverified,
		now:             time.Now,
	}
	if rootCAPEM != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(rootCAPEM)) {
			return nil, errors.New("billing: không đọc được APPLE_ROOT_CA_PEM")
		}
		v.roots = pool
	}
	return v, nil
}

// NewJWSVerifierWithPool tạo verifier trực tiếp từ x509.CertPool (tiện cho unit/integration test).
func NewJWSVerifierWithPool(bundleID string, roots *x509.CertPool) *JWSVerifier {
	return &JWSVerifier{
		bundleID: bundleID,
		roots:    roots,
		now:      time.Now,
	}
}

// VerifyTransaction xác thực JWSTransaction.
func (v *JWSVerifier) VerifyTransaction(signedJWS string) (TransactionPayload, error) {
	raw, err := v.verifyAndDecode(signedJWS)
	if err != nil {
		return TransactionPayload{}, err
	}
	var tx TransactionPayload
	if err := json.Unmarshal(raw, &tx); err != nil {
		return TransactionPayload{}, fmt.Errorf("%w: %w", ErrInvalidJWS, err)
	}
	if tx.TransactionID == "" || tx.OriginalTransactionID == "" || tx.ProductID == "" {
		return TransactionPayload{}, ErrInvalidJWS
	}
	if v.bundleID != "" && tx.BundleID != v.bundleID {
		return TransactionPayload{}, fmt.Errorf("%w: sai bundleId", ErrInvalidJWS)
	}
	if tx.Environment != "Production" && tx.Environment != "Sandbox" {
		return TransactionPayload{}, fmt.Errorf("%w: environment không hợp lệ", ErrInvalidJWS)
	}
	if tx.Quantity <= 0 {
		tx.Quantity = 1
	}
	tx.RawJSON = raw
	return tx, nil
}

// VerifyNotification xác thực ResponseBodyV2 (webhook Apple).
func (v *JWSVerifier) VerifyNotification(signedJWS string) (NotificationPayload, error) {
	raw, err := v.verifyAndDecode(signedJWS)
	if err != nil {
		return NotificationPayload{}, err
	}
	var n NotificationPayload
	if err := json.Unmarshal(raw, &n); err != nil {
		return NotificationPayload{}, fmt.Errorf("%w: %w", ErrInvalidJWS, err)
	}
	if n.NotificationUUID == "" || n.NotificationType == "" {
		return NotificationPayload{}, ErrInvalidJWS
	}
	if v.bundleID != "" && n.Data.BundleID != "" && n.Data.BundleID != v.bundleID {
		return NotificationPayload{}, fmt.Errorf("%w: sai bundleId", ErrInvalidJWS)
	}
	if n.Data.Environment != "Production" && n.Data.Environment != "Sandbox" {
		return NotificationPayload{}, fmt.Errorf("%w: environment không hợp lệ", ErrInvalidJWS)
	}
	n.RawJSON = raw
	return n, nil
}

// VerifyRenewalInfo xác thực JWSRenewalInfo.
func (v *JWSVerifier) VerifyRenewalInfo(signedJWS string) (RenewalInfoPayload, error) {
	raw, err := v.verifyAndDecode(signedJWS)
	if err != nil {
		return RenewalInfoPayload{}, err
	}
	var r RenewalInfoPayload
	if err := json.Unmarshal(raw, &r); err != nil {
		return RenewalInfoPayload{}, fmt.Errorf("%w: %w", ErrInvalidJWS, err)
	}
	return r, nil
}

func (v *JWSVerifier) verifyAndDecode(signedJWS string) ([]byte, error) {
	parts := strings.Split(signedJWS, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidJWS
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidJWS
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidJWS
	}
	var hdr struct {
		Alg string   `json:"alg"`
		X5C []string `json:"x5c"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, ErrInvalidJWS
	}

	if v.roots == nil {
		if v.allowUnverified {
			return payloadBytes, nil
		}
		return nil, fmt.Errorf("%w: chưa cấu hình Apple Root CA", ErrInvalidJWS)
	}
	if hdr.Alg != "ES256" || len(hdr.X5C) < 2 {
		return nil, ErrInvalidJWS
	}
	certs := make([]*x509.Certificate, 0, len(hdr.X5C))
	for _, b64 := range hdr.X5C {
		der, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, ErrInvalidJWS
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, ErrInvalidJWS
		}
		certs = append(certs, c)
	}

	intermediates := x509.NewCertPool()
	for _, ic := range certs[1:] {
		intermediates.AddCert(ic)
	}
	if _, err := certs[0].Verify(x509.VerifyOptions{
		Roots:         v.roots,
		Intermediates: intermediates,
		CurrentTime:   v.now(),
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, fmt.Errorf("%w: chuỗi x5c không tin cậy: %w", ErrInvalidJWS, err)
	}

	pub, ok := certs[0].PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return nil, ErrInvalidJWS
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return nil, ErrInvalidJWS
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	rInt := new(big.Int).SetBytes(sig[:32])
	sInt := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, digest[:], rInt, sInt) {
		return nil, ErrInvalidJWS
	}
	return payloadBytes, nil
}

// ParsePEMCerts là helper cho test/config đọc chuỗi PEM thành []*x509.Certificate.
func ParsePEMCerts(pemData []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	rest := pemData
	for {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		c, err := x509.ParseCertificate(blk.Bytes)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func msToTime(ms int64) time.Time {
	if ms <= 0 {
		return time.Now().UTC()
	}
	return time.UnixMilli(ms).UTC()
}
