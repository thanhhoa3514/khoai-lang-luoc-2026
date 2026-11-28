package remoteconfig

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func i32(v int32) *int32 { return &v }

func TestEvaluateRulesAndExperiments(t *testing.T) {
	t.Parallel()

	entries := []Entry{
		{
			Key:     "ads.interstitial",
			Kind:    "remote_config",
			Payload: json.RawMessage(`{"minIntervalSec":90,"everyLevels":2}`),
			Rules: []Rule{
				{
					If:    RuleCondition{Country: []string{"CA"}, MinBuild: i32(120)},
					Value: json.RawMessage(`{"minIntervalSec":120,"everyLevels":3}`),
				},
				{
					If:    RuleCondition{Platform: []string{"ipados"}, MaxBuild: i32(100)},
					Value: json.RawMessage(`{"minIntervalSec":180,"everyLevels":4}`),
				},
			},
		},
		{
			Key:     "exp.paywall_copy",
			Kind:    "experiment",
			Payload: json.RawMessage(`{"title":"default"}`),
			Salt:    "salt-v1",
			Variants: []Variant{
				{Name: "A", Weight: 50, Value: json.RawMessage(`{"title":"A"}`)},
				{Name: "B", Weight: 50, Value: json.RawMessage(`{"title":"B"}`)},
			},
		},
	}

	uid := uuid.MustParse("01937000-0000-7000-8000-000000000001")

	resCA := Evaluate(entries, UserContext{UserID: uid, CountryCode: "ca", AppBuild: 150, Platform: "ios"})
	if string(resCA.Values["ads.interstitial"]) != `{"minIntervalSec":120,"everyLevels":3}` {
		t.Fatalf("CA rule không khớp: %s", resCA.Values["ads.interstitial"])
	}
	if resCA.Experiments["exp.paywall_copy"] != "A" && resCA.Experiments["exp.paywall_copy"] != "B" {
		t.Fatalf("thiếu variant A/B: %+v", resCA.Experiments)
	}

	// Gọi lại cùng context => ETag và variant phải hoàn toàn tất định.
	resCA2 := Evaluate(entries, UserContext{UserID: uid, CountryCode: "CA", AppBuild: 150, Platform: "ios"})
	if resCA.ETag != resCA2.ETag || resCA.Experiments["exp.paywall_copy"] != resCA2.Experiments["exp.paywall_copy"] {
		t.Fatalf("ETag/variant không ổn định: %s vs %s", resCA.ETag, resCA2.ETag)
	}

	// Country khác => fallback payload mặc định, ETag đổi.
	resUS := Evaluate(entries, UserContext{UserID: uid, CountryCode: "US", AppBuild: 150, Platform: "ios"})
	if string(resUS.Values["ads.interstitial"]) != `{"minIntervalSec":90,"everyLevels":2}` {
		t.Fatalf("US phải dùng payload mặc định: %s", resUS.Values["ads.interstitial"])
	}
	if resUS.ETag == resCA.ETag {
		t.Fatal("ETag phải khác nhau khi giá trị config khác nhau")
	}
}

func TestBucketDistribution(t *testing.T) {
	t.Parallel()
	var a, b int
	for i := range 1000 {
		u := uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(i >> 8), byte(i)})
		if Bucket(u, "exp.x", "s1") < 50 {
			a++
		} else {
			b++
		}
	}
	if a < 420 || b < 420 {
		t.Fatalf("phân phối A/B lệch mạnh: A=%d B=%d", a, b)
	}
}

func TestETagChangesWhenExperimentVariantChanges(t *testing.T) {
	t.Parallel()
	uid := uuid.MustParse("01937000-0000-7000-8000-000000000042")
	samePayload := json.RawMessage(`{"delaySec":8}`)

	entryA := []Entry{{
		Key: "exp.auto_hint_delay", Kind: "experiment", Payload: samePayload, Salt: "s1",
		Variants: []Variant{{Name: "A", Weight: 100, Value: samePayload}},
	}}
	entryB := []Entry{{
		Key: "exp.auto_hint_delay", Kind: "experiment", Payload: samePayload, Salt: "s1",
		Variants: []Variant{{Name: "B", Weight: 100, Value: samePayload}},
	}}

	resA := Evaluate(entryA, UserContext{UserID: uid})
	resB := Evaluate(entryB, UserContext{UserID: uid})
	if resA.Experiments["exp.auto_hint_delay"] != "A" || resB.Experiments["exp.auto_hint_delay"] != "B" {
		t.Fatalf("variant không đổi: %+v vs %+v", resA.Experiments, resB.Experiments)
	}
	if resA.ETag == resB.ETag {
		t.Fatalf("ETag phải đổi khi nhóm A/B đổi kể cả khi value giống nhau: %s", resA.ETag)
	}
}
