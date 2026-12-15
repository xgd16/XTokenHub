package model

import "strings"

// OpenCode Go 订阅档位。目录（/inference/go/v1/models）按档位给出每个模型的
// 月额度美元值，额度百分比必须结合档位才能换算成金额。
const (
	QuotaPlanGo      = "go"       // Go（$10/月）
	QuotaPlanGoPlus  = "go-plus"  // Go Plus（$40/月）
	QuotaPlanGoTeams = "go-teams" // Go Teams（$20/人/月，2 人起）
)

// AllQuotaPlans 档位全集（前端下拉与校验共用）。
var AllQuotaPlans = []string{QuotaPlanGo, QuotaPlanGoPlus, QuotaPlanGoTeams}

// ValidQuotaPlan 判断档位是否受支持（空串视为合法：按 go 处理）。
func ValidQuotaPlan(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return true
	}
	for _, v := range AllQuotaPlans {
		if v == s {
			return true
		}
	}
	return false
}

// NormalizeQuotaPlan 归一化档位写法；无法识别时回落 Go（也是历史渠道的默认档）。
func NormalizeQuotaPlan(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "go-plus", "goplus", "plus":
		return QuotaPlanGoPlus
	case "go-teams", "goteams", "teams":
		return QuotaPlanGoTeams
	default:
		return QuotaPlanGo
	}
}

// QuotaPlanLabel 档位展示名。
func QuotaPlanLabel(s string) string {
	switch NormalizeQuotaPlan(s) {
	case QuotaPlanGoPlus:
		return "Go Plus"
	case QuotaPlanGoTeams:
		return "Go Teams"
	default:
		return "Go"
	}
}
