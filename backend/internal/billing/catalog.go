package billing

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/goodneighbors/backend/internal/remoteconfig"
)

// ItemGrant là một vật phẩm được cấp khi mua sản phẩm (lưu snapshot vào t_billing_transaction.grants).
type ItemGrant struct {
	Item string `json:"item"`
	Qty  int32  `json:"qty"`
}

// ProductSpec mô tả quyền lợi cấp cho một product_id App Store (design/02-item-economy.md mục 5-6, 8).
type ProductSpec struct {
	ProductType    string      `json:"productType"`              // consumable | non_consumable | auto_renewable
	Items          []ItemGrant `json:"items,omitempty"`          // cấp khi mua
	MonthlyItems   []ItemGrant `json:"monthlyItems,omitempty"`   // cấp mỗi kỳ thuê bao (subscription_grant)
	EntitlementKey string      `json:"entitlementKey,omitempty"` // remove_ads | plus
	CosmeticType   string      `json:"cosmeticType,omitempty"`   // building_theme | avatar_frame | complete_fx
	CosmeticID     string      `json:"cosmeticId,omitempty"`
	OncePerAccount bool        `json:"oncePerAccount,omitempty"` // true với {bundle}.starter: mua lần 2 => cấp như hints.10
}

// FallbackHints10Spec trả quyền lợi tương đương gói hints.10 (dùng khi starter bị mua lần thứ hai).
func FallbackHints10Spec() ProductSpec {
	return ProductSpec{
		ProductType: "consumable",
		Items:       []ItemGrant{{Item: "hint", Qty: 10}},
	}
}

// DefaultPlusMonthlyItems trả quà tháng mặc định của gói Plus.
func DefaultPlusMonthlyItems() []ItemGrant {
	return []ItemGrant{
		{Item: "smart_pencil", Qty: 5},
		{Item: "check_mistakes", Qty: 5},
	}
}

// ResolveProduct tra product_id trong remote config ("billing.catalog"), nếu thiếu hoặc sai JSON thì cảnh báo và dùng danh mục mặc định.
func ResolveProduct(ctx context.Context, cfg *remoteconfig.Store, productID string, log *slog.Logger) (ProductSpec, bool) {
	if cfg != nil {
		raw, ok, err := cfg.RawPayload(ctx, "billing.catalog")
		if err != nil {
			if log != nil {
				log.WarnContext(ctx, "đọc remote config billing.catalog lỗi, dùng danh mục mặc định", "err", err)
			}
		} else if ok {
			var cat map[string]ProductSpec
			if err := json.Unmarshal(raw, &cat); err != nil {
				if log != nil {
					log.WarnContext(ctx, "billing.catalog JSON không hợp lệ, dùng danh mục mặc định", "err", err)
				}
			} else if spec, found := cat[productID]; found {
				// Bảo đảm starter luôn giữ cờ oncePerAccount kể cả khi config quên khai báo.
				if strings.HasSuffix(productID, ".starter") {
					spec.OncePerAccount = true
				}
				return spec, true
			}
		}
	}
	return defaultProductSpec(productID)
}

func defaultProductSpec(productID string) (ProductSpec, bool) {
	switch {
	case strings.HasSuffix(productID, ".hints.10"):
		return FallbackHints10Spec(), true
	case strings.HasSuffix(productID, ".hints.35"):
		return ProductSpec{
			ProductType: "consumable",
			Items:       []ItemGrant{{Item: "hint", Qty: 35}},
		}, true
	case strings.HasSuffix(productID, ".toolkit"):
		return ProductSpec{
			ProductType: "consumable",
			Items: []ItemGrant{
				{Item: "hint", Qty: 25},
				{Item: "smart_pencil", Qty: 10},
				{Item: "check_mistakes", Qty: 10},
				{Item: "skip_level", Qty: 5},
			},
		}, true
	case strings.HasSuffix(productID, ".starter"):
		return ProductSpec{
			ProductType:    "consumable",
			OncePerAccount: true,
			Items: []ItemGrant{
				{Item: "hint", Qty: 15},
				{Item: "smart_pencil", Qty: 3},
				{Item: "check_mistakes", Qty: 3},
				{Item: "skip_level", Qty: 1},
			},
		}, true
	case strings.HasSuffix(productID, ".remove_ads"):
		return ProductSpec{
			ProductType:    "non_consumable",
			EntitlementKey: "remove_ads",
			Items:          []ItemGrant{{Item: "hint", Qty: 5}},
		}, true
	case strings.HasSuffix(productID, ".plus.monthly"), strings.HasSuffix(productID, ".plus.yearly"):
		return ProductSpec{
			ProductType:    "auto_renewable",
			EntitlementKey: "plus",
			MonthlyItems:   DefaultPlusMonthlyItems(),
		}, true
	case strings.Contains(productID, ".theme."):
		_, themeID, ok := strings.Cut(productID, ".theme.")
		if ok && themeID != "" {
			return ProductSpec{
				ProductType:  "non_consumable",
				CosmeticType: "building_theme",
				CosmeticID:   "theme_" + themeID,
			}, true
		}
	}
	return ProductSpec{}, false
}

func mapAppleProductType(appleType string, spec ProductSpec) string {
	if spec.ProductType != "" {
		return spec.ProductType
	}
	switch appleType {
	case "Consumable":
		return "consumable"
	case "Non-Consumable":
		return "non_consumable"
	case "Auto-Renewable Subscription":
		return "auto_renewable"
	default:
		return "consumable"
	}
}
