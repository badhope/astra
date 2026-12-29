package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

// Astra 管理员渠道链路视图：把「渠道 → 上游余额 → 分组 → 模型 → 上游映射 → 定价」
// 串成一条可搜索、可展开的链路，并标出模型列表 / 路由表 / 映射 / 定价不一致的问题。
// 仅返回安全字段，不返回渠道密钥。

var astraChannelCodeRe = regexp.MustCompile(`\[([A-Za-z0-9_-]+)\]`)

var astraChannelTypeNames = map[int]string{
	1:  "OpenAI 兼容",
	2:  "Midjourney",
	3:  "Azure",
	8:  "自定义 OpenAI",
	14: "Anthropic",
	16: "智谱",
	17: "阿里云",
	20: "OpenRouter",
	24: "Gemini",
	26: "智谱 V4",
	33: "AWS",
	35: "MiniMax",
	41: "Vertex AI",
	43: "DeepSeek",
	45: "火山引擎",
	48: "xAI",
	56: "Replicate",
	57: "Codex",
	58: "高级自定义",
	59: "Sub2API",
	60: "NewAPI",
	61: "任务插件",
}

type astraChannelModelChain struct {
	Model           string   `json:"model"`
	Upstream        string   `json:"upstream"`
	Mapped          bool     `json:"mapped"`
	Groups          []string `json:"groups"`
	EnabledGroups   []string `json:"enabled_groups"`
	MissingAbility  bool     `json:"missing_ability"`
	HasPricing      bool     `json:"has_pricing"`
	HasRatio        bool     `json:"has_ratio"`
	ModelRatio      float64  `json:"model_ratio,omitempty"`
	HasPrice        bool     `json:"has_price"`
	Price           float64  `json:"price,omitempty"`
	CompletionRatio float64  `json:"completion_ratio,omitempty"`
	HasCacheRatio   bool     `json:"has_cache_ratio"`
	CacheRatio      float64  `json:"cache_ratio,omitempty"`
}

type astraChannelChainRow struct {
	ID                  int                      `json:"id"`
	Name                string                   `json:"name"`
	Status              int                      `json:"status"`
	Type                int                      `json:"type"`
	TypeName            string                   `json:"type_name"`
	BaseURL             string                   `json:"base_url"`
	Tag                 string                   `json:"tag"`
	Groups              []string                 `json:"groups"`
	Priority            int64                    `json:"priority"`
	Weight              int                      `json:"weight"`
	UsedQuota           int64                    `json:"used_quota"`
	Balance             float64                  `json:"balance"`
	BalanceAmount       *float64                 `json:"balance_amount"`
	BalanceCurrency     string                   `json:"balance_currency"`
	BalanceUnlimited    bool                     `json:"balance_unlimited"`
	BalanceReported     bool                     `json:"balance_reported"`
	BalanceUpdatedTime  int64                    `json:"balance_updated_time"`
	BalanceError        string                   `json:"balance_error,omitempty"`
	BalanceDetail       any                      `json:"balance_detail,omitempty"`
	Models              []astraChannelModelChain `json:"models"`
	ModelCount          int                      `json:"model_count"`
	AbilityCount        int                      `json:"ability_count"`
	EnabledAbilityCount int                      `json:"enabled_ability_count"`
	IssueCount          int                      `json:"issue_count"`
	Issues              []string                 `json:"issues"`
	MissingModels       []string                 `json:"missing_models,omitempty"`
	ExtraModels         []string                 `json:"extra_models,omitempty"`
	MappingExtras       []string                 `json:"mapping_extras,omitempty"`
	MissingPricing      []string                 `json:"missing_pricing,omitempty"`
	PendingPricing      []string                 `json:"pending_pricing_models,omitempty"`
	SuffixWarnings      []string                 `json:"suffix_warnings,omitempty"`
}

type astraChannelChainSummary struct {
	TotalChannels       int   `json:"total_channels"`
	EnabledChannels     int   `json:"enabled_channels"`
	DisabledChannels    int   `json:"disabled_channels"`
	BalanceReported     int   `json:"balance_reported"`
	BalanceMissing      int   `json:"balance_missing"`
	IssueChannels       int   `json:"issue_channels"`
	IssueCount          int   `json:"issue_count"`
	ChannelModelCount   int   `json:"channel_model_count"`
	DistinctModels      int   `json:"distinct_models"`
	AbilityCount        int   `json:"ability_count"`
	EnabledAbilityCount int   `json:"enabled_ability_count"`
	GeneratedAt         int64 `json:"generated_at"`
}

func astraChannelChainStrings(raw string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		v := strings.TrimSpace(part)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func astraChannelChainMapping(ch *model.Channel) map[string]string {
	out := map[string]string{}
	if ch.ModelMapping == nil {
		return out
	}
	raw := strings.TrimSpace(*ch.ModelMapping)
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]string{}
	}
	return out
}

func astraChannelChainFamily(code string) string {
	trimmed := strings.TrimRightFunc(code, func(r rune) bool { return unicode.IsDigit(r) })
	if trimmed != "" {
		return trimmed
	}
	return code
}

// AstraAdminChannelChain returns the complete admin-only channel/model chain.
func AstraAdminChannelChain(c *gin.Context) {
	channels, err := model.GetAllChannels(0, 0, true, false)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取渠道失败：" + err.Error()})
		return
	}

	var abilities []model.Ability
	if err := model.DB.Find(&abilities).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取路由表失败：" + err.Error()})
		return
	}
	abilitiesByChannel := make(map[int][]model.Ability)
	for _, a := range abilities {
		abilitiesByChannel[a.ChannelId] = append(abilitiesByChannel[a.ChannelId], a)
	}

	rows := make([]astraChannelChainRow, 0, len(channels))
	distinctModels := make(map[string]bool)
	summary := astraChannelChainSummary{GeneratedAt: time.Now().Unix()}

	for _, ch := range channels {
		if ch == nil {
			continue
		}
		models := astraChannelChainStrings(ch.Models)
		groups := ch.GetGroups()
		mapping := astraChannelChainMapping(ch)
		modelSet := make(map[string]bool, len(models))
		for _, m := range models {
			modelSet[m] = true
			distinctModels[m] = true
		}

		chAbilities := abilitiesByChannel[ch.Id]
		abilityByModel := make(map[string][]model.Ability)
		abilityModels := make(map[string]bool)
		enabledAbilityCount := 0
		for _, a := range chAbilities {
			abilityByModel[a.Model] = append(abilityByModel[a.Model], a)
			abilityModels[a.Model] = true
			if a.Enabled {
				enabledAbilityCount++
			}
		}

		row := astraChannelChainRow{
			ID:                  ch.Id,
			Name:                ch.Name,
			Status:              ch.Status,
			Type:                ch.Type,
			TypeName:            astraChannelTypeNames[ch.Type],
			BaseURL:             ch.GetBaseURL(),
			Tag:                 ch.GetTag(),
			Groups:              groups,
			Priority:            ch.GetPriority(),
			Weight:              ch.GetWeight(),
			UsedQuota:           ch.UsedQuota,
			Balance:             ch.Balance,
			BalanceCurrency:     "USD",
			BalanceUpdatedTime:  ch.BalanceUpdatedTime,
			Models:              make([]astraChannelModelChain, 0, len(models)),
			ModelCount:          len(models),
			AbilityCount:        len(chAbilities),
			EnabledAbilityCount: enabledAbilityCount,
			Issues:              make([]string, 0),
		}
		if row.TypeName == "" {
			row.TypeName = fmt.Sprintf("类型 %d", ch.Type)
		}

		if detail := ch.GetBalanceDetail(); detail != nil {
			row.BalanceDetail = detail
			row.BalanceCurrency = detail.Currency
			if detail.Currency == "" {
				row.BalanceCurrency = "USD"
			}
			row.BalanceUnlimited = detail.Unlimited
			row.BalanceError = detail.Error
			if detail.Amount != nil {
				amount := *detail.Amount
				row.BalanceAmount = &amount
				row.BalanceReported = true
			}
		}
		if row.BalanceAmount == nil && ch.Balance != 0 {
			amount := ch.Balance
			row.BalanceAmount = &amount
			row.BalanceReported = true
		}
		if row.BalanceUnlimited {
			row.BalanceReported = true
		}

		var missingPricing []string
		missingModels := make([]string, 0)
		pendingPricing := make([]string, 0)
		suffixWarnings := make([]string, 0)
		code := ""
		if match := astraChannelCodeRe.FindStringSubmatch(ch.Name); len(match) == 2 {
			code = strings.ToUpper(match[1])
		}
		family := astraChannelChainFamily(code)

		for _, m := range models {
			modelAbilities := abilityByModel[m]
			abilityGroups := make([]string, 0, len(modelAbilities))
			enabledGroups := make([]string, 0, len(modelAbilities))
			groupSeen := map[string]bool{}
			enabledSeen := map[string]bool{}
			for _, a := range modelAbilities {
				if !groupSeen[a.Group] {
					groupSeen[a.Group] = true
					abilityGroups = append(abilityGroups, a.Group)
				}
				if a.Enabled && !enabledSeen[a.Group] {
					enabledSeen[a.Group] = true
					enabledGroups = append(enabledGroups, a.Group)
				}
			}
			sort.Strings(abilityGroups)
			sort.Strings(enabledGroups)

			upstream := m
			mapped := false
			if value, ok := mapping[m]; ok {
				mapped = true
				if strings.TrimSpace(value) != "" {
					upstream = strings.TrimSpace(value)
				}
			}

			ratio, hasRatio, _ := ratio_setting.GetModelRatio(m)
			price, hasPrice := ratio_setting.GetModelPrice(m, false)
			hasPricing := hasRatio || hasPrice
			modelItem := astraChannelModelChain{
				Model:           m,
				Upstream:        upstream,
				Mapped:          mapped,
				Groups:          abilityGroups,
				EnabledGroups:   enabledGroups,
				MissingAbility:  len(modelAbilities) == 0,
				HasPricing:      hasPricing,
				HasRatio:        hasRatio,
				ModelRatio:      ratio,
				HasPrice:        hasPrice,
				Price:           price,
				CompletionRatio: ratio_setting.GetCompletionRatio(m),
			}
			if cacheRatio, ok := ratio_setting.GetCacheRatio(m); ok {
				modelItem.HasCacheRatio = true
				modelItem.CacheRatio = cacheRatio
			}
			row.Models = append(row.Models, modelItem)
			if len(modelAbilities) == 0 {
				if !hasPricing {
					pendingPricing = append(pendingPricing, m)
				} else {
					missingModels = append(missingModels, m)
				}
			} else if !hasPricing {
				missingPricing = append(missingPricing, m)
			}

			if code != "" && !strings.Contains(strings.ToUpper(m), code) &&
				(family == "" || !strings.Contains(strings.ToUpper(m), family)) {
				suffixWarnings = append(suffixWarnings, m)
			}
		}

		extraModels := make([]string, 0)
		for m := range abilityModels {
			if !modelSet[m] {
				extraModels = append(extraModels, m)
			}
		}
		sort.Strings(missingModels)
		sort.Strings(extraModels)

		mappingExtras := make([]string, 0)
		for m := range mapping {
			if !modelSet[m] {
				mappingExtras = append(mappingExtras, m)
			}
		}
		sort.Strings(mappingExtras)
		sort.Strings(missingPricing)

		row.MissingModels = missingModels
		row.ExtraModels = extraModels
		row.MappingExtras = mappingExtras
		row.MissingPricing = missingPricing
		row.PendingPricing = pendingPricing
		row.SuffixWarnings = suffixWarnings

		if ch.Status == 1 {
			if len(missingModels) > 0 {
				row.Issues = append(row.Issues, fmt.Sprintf("模型列表有 %d 个已定价模型未进入路由表，用户请求不会命中该渠道", len(missingModels)))
			}
			if len(extraModels) > 0 {
				row.Issues = append(row.Issues, fmt.Sprintf("路由表多出 %d 个模型不在渠道模型列表里，可能造成错路由", len(extraModels)))
			}
			if len(mappingExtras) > 0 {
				row.Issues = append(row.Issues, fmt.Sprintf("模型映射里有 %d 个无效模型键（不在本渠道模型列表）", len(mappingExtras)))
			}
			if len(missingPricing) > 0 {
				row.Issues = append(row.Issues, fmt.Sprintf("有 %d 个已上架模型缺少定价，将按默认倍率计费", len(missingPricing)))
			}
			if len(suffixWarnings) > 0 {
				row.Issues = append(row.Issues, fmt.Sprintf("有 %d 个模型后缀与渠道编号不一致，请核对是否串线", len(suffixWarnings)))
			}
			if len(models) == 0 {
				row.Issues = append(row.Issues, "渠道处于启用状态，但没有配置任何模型")
			}
			if row.BalanceError != "" {
				row.Issues = append(row.Issues, "上次上游余额查询失败："+row.BalanceError)
			}
		}
		row.IssueCount = len(row.Issues)

		if ch.Status == 1 {
			summary.EnabledChannels++
		} else {
			summary.DisabledChannels++
		}
		if row.BalanceReported {
			summary.BalanceReported++
		} else {
			summary.BalanceMissing++
		}
		if row.IssueCount > 0 {
			summary.IssueChannels++
			summary.IssueCount += row.IssueCount
		}
		summary.ChannelModelCount += len(models)
		summary.AbilityCount += len(chAbilities)
		summary.EnabledAbilityCount += enabledAbilityCount
		rows = append(rows, row)
	}

	summary.TotalChannels = len(rows)
	summary.DistinctModels = len(distinctModels)
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"summary":  summary,
			"channels": rows,
		},
	})
}
