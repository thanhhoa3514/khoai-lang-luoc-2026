// Package remoteconfig: đánh giá remote config, feature flag và chia nhóm A/B từ cache RAM.
package remoteconfig

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// UserContext chứa các thuộc tính để khớp rules và chia nhóm A/B.
type UserContext struct {
	UserID      uuid.UUID
	CountryCode string
	AppBuild    int32
	Platform    string
}

// Entry là bản ghi t_config_dynamic đã nạp vào RAM.
type Entry struct {
	Key      string
	Kind     string // remote_config | feature_flag | experiment
	Payload  json.RawMessage
	Rules    []Rule
	Variants []Variant
	Salt     string
	Version  int32
}

// Rule định nghĩa một điều kiện nhắm mục tiêu.
type Rule struct {
	If    RuleCondition   `json:"if"`
	Value json.RawMessage `json:"value"`
}

// RuleCondition khớp khi mọi trường khác rỗng đều thỏa.
type RuleCondition struct {
	Country  []string `json:"country,omitempty"`
	Platform []string `json:"platform,omitempty"`
	MinBuild *int32   `json:"min_build,omitempty"`
	MaxBuild *int32   `json:"max_build,omitempty"`
}

// Variant định nghĩa một nhánh A/B (tổng weight <= 100).
type Variant struct {
	Name   string          `json:"name"`
	Weight int             `json:"weight"`
	Value  json.RawMessage `json:"value"`
}

// EvalResult là kết quả đánh giá toàn bộ config cho một user.
type EvalResult struct {
	Values      map[string]json.RawMessage `json:"values"`
	Experiments map[string]string          `json:"experiments"`
	ETag        string                     `json:"etag"`
}

// Evaluate đánh giá tất cả entry đang bật (hàm thuần, dễ unit test).
func Evaluate(entries []Entry, uc UserContext) EvalResult {
	vals := make(map[string]json.RawMessage, len(entries))
	exps := make(map[string]string)

	for _, e := range entries {
		v, variant := evalEntry(e, uc)
		vals[e.Key] = v
		if variant != "" {
			exps[e.Key] = variant
		}
	}
	return EvalResult{
		Values:      vals,
		Experiments: exps,
		ETag:        computeETag(vals, exps),
	}
}

func evalEntry(e Entry, uc UserContext) (json.RawMessage, string) {
	// 1. Rules ưu tiên cao nhất (nhắm country/build/platform).
	for _, r := range e.Rules {
		if matchCondition(r.If, uc) && len(r.Value) > 0 {
			return r.Value, ""
		}
	}
	// 2. Experiment chia nhóm tất định bằng hash(user_id + salt) % 100.
	if e.Kind == "experiment" && len(e.Variants) > 0 && uc.UserID != uuid.Nil {
		bucket := Bucket(uc.UserID, e.Key, e.Salt)
		cum := 0
		for _, vr := range e.Variants {
			if vr.Weight <= 0 {
				continue
			}
			cum += vr.Weight
			if bucket < cum {
				if len(vr.Value) > 0 {
					return vr.Value, vr.Name
				}
				return e.Payload, vr.Name
			}
		}
	}
	// 3. Mặc định dùng payload.
	return e.Payload, ""
}

// Bucket trả giá trị ổn định trong [0, 100) cho một cặp (userID, key, salt).
func Bucket(userID uuid.UUID, key, salt string) int {
	h := sha256.New()
	_, _ = h.Write([]byte(userID.String()))
	_, _ = h.Write([]byte(":"))
	if salt != "" {
		_, _ = h.Write([]byte(salt))
	} else {
		_, _ = h.Write([]byte(key))
	}
	sum := h.Sum(nil)
	return int(binary.BigEndian.Uint64(sum[:8]) % 100) //nolint:gosec // modulo 100 luôn nằm trong [0,99]
}

func matchCondition(cond RuleCondition, uc UserContext) bool {
	if len(cond.Country) > 0 {
		cc := strings.ToUpper(strings.TrimSpace(uc.CountryCode))
		matched := false
		for _, c := range cond.Country {
			if strings.EqualFold(strings.TrimSpace(c), cc) && cc != "" {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(cond.Platform) > 0 {
		if !slices.ContainsFunc(cond.Platform, func(p string) bool {
			return strings.EqualFold(p, uc.Platform)
		}) {
			return false
		}
	}
	if cond.MinBuild != nil && uc.AppBuild < *cond.MinBuild {
		return false
	}
	if cond.MaxBuild != nil && uc.AppBuild > *cond.MaxBuild {
		return false
	}
	return true
}

func computeETag(vals map[string]json.RawMessage, exps map[string]string) string {
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	h := sha256.New()
	for _, k := range keys {
		_, _ = h.Write([]byte(k))
		_, _ = h.Write([]byte("="))
		_, _ = h.Write(vals[k])
		if v, ok := exps[k]; ok {
			_, _ = h.Write([]byte("|"))
			_, _ = h.Write([]byte(v))
		}
		_, _ = h.Write([]byte("\n"))
	}
	return `W/"` + hex.EncodeToString(h.Sum(nil)[:16]) + `"`
}
