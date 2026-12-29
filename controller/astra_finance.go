package controller

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// Astra 运营财务：利润看板、上游余额账本、渠道成本、自动调价护栏、登录注册风控。
// 财务口径：售价 = ModelRatio × GroupRatio × $2/1M；成本 = 官方基准价 × 成本系数。
// 官方基准价取 /opt/astra/static/limits-data.json 的 oin（CNY/1M，按 7.3 折 USD）；
// 缺官方价时退回用 ModelRatio 当基准。成本系数均可人工校准。

const (
	astraFxCNY                  = 7.3
	astraQuotaPerUSD            = 500000.0
	astraGuardrailOpt           = "AstraGuardrail"
	astraMinGuardrailGroupRatio = 0.08 // 省钱/超低价促销分组不计入自动护栏
)

type astraGuardrailConfig struct {
	Enabled          bool    `json:"enabled"`
	AutoApply        bool    `json:"autoApply"`
	FloorMarginPct   float64 `json:"floorMarginPct"`
	TargetMarginPct  float64 `json:"targetMarginPct"`
	OfficialCapPct   float64 `json:"officialCapPct"`
	CheckIntervalMin int     `json:"checkIntervalMin"`
}

func astraDefaultGuardrailConfig() astraGuardrailConfig {
	return astraGuardrailConfig{
		Enabled: true, AutoApply: false, FloorMarginPct: 20,
		TargetMarginPct: 35, OfficialCapPct: 100, CheckIntervalMin: 30,
	}
}

func astraReadGuardrailConfig() astraGuardrailConfig {
	cfg := astraDefaultGuardrailConfig()
	opts, err := model.AllOption()
	if err != nil {
		return cfg
	}
	for _, o := range opts {
		if o != nil && o.Key == astraGuardrailOpt && strings.TrimSpace(o.Value) != "" {
			if json.Unmarshal([]byte(o.Value), &cfg) == nil {
				if cfg.CheckIntervalMin < 5 {
					cfg.CheckIntervalMin = 5
				}
				return cfg
			}
		}
	}
	return cfg
}

func astraValidateGuardrailConfig(cfg astraGuardrailConfig) (astraGuardrailConfig, error) {
	if cfg.FloorMarginPct < 0 {
		cfg.FloorMarginPct = 0
	}
	if cfg.FloorMarginPct > 85 {
		return cfg, fmt.Errorf("毛利下限不能高于 85%%")
	}
	if cfg.TargetMarginPct < cfg.FloorMarginPct {
		return cfg, fmt.Errorf("目标毛利不能低于毛利下限")
	}
	if cfg.TargetMarginPct > 90 {
		return cfg, fmt.Errorf("目标毛利不能高于 90%%")
	}
	if cfg.OfficialCapPct < 30 || cfg.OfficialCapPct > 300 {
		return cfg, fmt.Errorf("官价上限需在 30%%–300%% 之间")
	}
	if cfg.CheckIntervalMin < 5 || cfg.CheckIntervalMin > 1440 {
		return cfg, fmt.Errorf("巡检间隔需在 5–1440 分钟之间")
	}
	return cfg, nil
}

// 官方基准倍率缓存：model -> (oin/7.3)/2。
var (
	astraOfficialOnce   sync.Once
	astraOfficialRatios map[string]float64
)

type astraLimitRow struct {
	Name string  `json:"name"`
	Oin  float64 `json:"oin"`
}

func astraLoadOfficialRatios() {
	astraOfficialOnce.Do(func() {
		astraOfficialRatios = map[string]float64{}
		raw, err := os.ReadFile("/opt/astra/static/limits-data.json")
		if err != nil {
			return
		}
		var data struct {
			Rows []astraLimitRow `json:"rows"`
		}
		if json.Unmarshal(raw, &data) != nil {
			return
		}
		for _, r := range data.Rows {
			if r.Oin > 0 && r.Name != "" {
				astraOfficialRatios[r.Name] = (r.Oin / astraFxCNY) / 2
			}
		}
	})
}

func astraOfficialRatio(modelName string, modelRatio float64) float64 {
	astraLoadOfficialRatios()
	if v, ok := astraOfficialRatios[modelName]; ok && v > 0 {
		return v
	}
	if modelRatio > 0 {
		return modelRatio
	}
	return 0
}

func astraUsdToCny(v float64) float64 { return v * astraFxCNY }
func astraRound2(v float64) float64   { return math.Round(v*100) / 100 }
func astraRound4(v float64) float64   { return math.Round(v*10000) / 10000 }

type astraAbilityLite struct {
	ChannelID   int    `gorm:"column:channel_id"`
	Model       string `gorm:"column:model"`
	Grp         string `gorm:"column:grp"`
	ChannelName string `gorm:"column:channel_name"`
}

type astraLogLite struct {
	CreatedAt int64  `gorm:"column:created_at"`
	ModelName string `gorm:"column:model_name"`
	Grp       string `gorm:"column:grp"`
	Quota     int64  `gorm:"column:quota"`
	ChannelID int    `gorm:"column:channel_id"`
	UserID    int    `gorm:"column:user_id"`
}

type astraMarginRow struct {
	Model           string  `json:"model"`
	Group           string  `json:"group"`
	ChannelID       int     `json:"channelId"`
	ChannelName     string  `json:"channelName"`
	ModelRatio      float64 `json:"modelRatio"`
	OfficialRatio   float64 `json:"officialRatio"`
	GroupRatio      float64 `json:"groupRatio"`
	SaleDiscountPct float64 `json:"saleDiscountPct"`
	CostFactor      float64 `json:"costFactor"`
	CostDiscountPct float64 `json:"costDiscountPct"`
	MarginPct       float64 `json:"marginPct"`
	Status          string  `json:"status"` // loss | thin | ok
}

type astraGuardrailSuggestion struct {
	Model              string  `json:"model"`
	Group              string  `json:"group"`
	ChannelID          int     `json:"channelId"`
	ChannelName        string  `json:"channelName"`
	CurrentMR          float64 `json:"currentMr"`
	SuggestedMR        float64 `json:"suggestedMr"`
	MarginPct          float64 `json:"marginPct"`
	ProjectedMarginPct float64 `json:"projectedMarginPct"`
	SaleDiscountPct    float64 `json:"saleDiscountPct"`
	NewSaleDiscountPct float64 `json:"newSaleDiscountPct"`
	CostFactor         float64 `json:"costFactor"`
	Capped             bool    `json:"capped"`
	Reason             string  `json:"reason"`
}

type astraMarginReport struct {
	Rows           []astraMarginRow           `json:"rows"`
	Suggestions    []astraGuardrailSuggestion `json:"suggestions"`
	Counts         map[string]int             `json:"counts"`
	TotalModels    int                        `json:"totalModels"`
	UnknownCost    int                        `json:"unknownCost"`
	FloorPct       float64                    `json:"floorPct"`
	TargetPct      float64                    `json:"targetPct"`
	OfficialCapPct float64                    `json:"officialCapPct"`
}

type astraModelMarginAgg struct {
	Model          string
	WorstMargin    float64
	WorstGroup     string
	WorstChannelID int
	WorstChannel   string
	WorstFactor    float64
	WorstSalePct   float64
	WorstMR        float64
	OfficialRatio  float64
	MinGR          float64
	MaxGR          float64
}

func astraComputeMarginReport(snap astraPricingSnapshot, cfg astraGuardrailConfig, rowLimit int) astraMarginReport {
	rep := astraMarginReport{
		Rows: []astraMarginRow{}, Suggestions: []astraGuardrailSuggestion{},
		Counts:   map[string]int{"loss": 0, "thin": 0, "ok": 0},
		FloorPct: cfg.FloorMarginPct, TargetPct: cfg.TargetMarginPct, OfficialCapPct: cfg.OfficialCapPct,
	}
	var costRows []model.AstraChannelCost
	_ = model.DB.Find(&costRows).Error
	costByCh := map[int]model.AstraChannelCost{}
	for _, r := range costRows {
		costByCh[r.ChannelID] = r
	}
	var abs []astraAbilityLite
	_ = model.DB.Table("abilities AS a").
		Select("a.channel_id AS channel_id, a.model AS model, a.\"group\" AS grp, c.name AS channel_name").
		Joins("JOIN channels AS c ON c.id = a.channel_id").
		Where("a.enabled = 1 AND c.status = 1").Scan(&abs).Error
	seenAll := map[string]bool{}
	agg := map[string]*astraModelMarginAgg{}
	for _, ab := range abs {
		mr, ok := snap.ModelRatio[ab.Model]
		if !ok || mr <= 0 {
			continue
		}
		gr := snap.GroupRatio[ab.Grp]
		if gr < astraMinGuardrailGroupRatio {
			continue
		}
		seenAll[ab.Model] = true
		cc, ok := costByCh[ab.ChannelID]
		if !ok {
			continue
		}
		factor, known := model.AstraChannelCostFactor(cc, ab.Model)
		if !known || factor < 0 {
			continue
		}
		off := astraOfficialRatio(ab.Model, mr)
		if off <= 0 {
			continue
		}
		sale := mr * gr / off
		if sale <= 0 {
			continue
		}
		margin := (1 - factor/sale) * 100
		a := agg[ab.Model]
		if a == nil {
			a = &astraModelMarginAgg{Model: ab.Model, WorstMargin: 9999, MinGR: 99, MaxGR: 0, OfficialRatio: off, WorstMR: mr}
			agg[ab.Model] = a
		}
		if gr < a.MinGR {
			a.MinGR = gr
		}
		if gr > a.MaxGR {
			a.MaxGR = gr
		}
		if margin < a.WorstMargin {
			a.WorstMargin = margin
			a.WorstGroup = ab.Grp
			a.WorstChannelID = ab.ChannelID
			a.WorstChannel = ab.ChannelName
			a.WorstFactor = factor
			a.WorstSalePct = sale * 100
		}
	}
	rep.TotalModels = len(seenAll)
	rep.UnknownCost = len(seenAll) - len(agg)
	for _, a := range agg {
		st := "ok"
		if a.WorstMargin < 0 {
			st = "loss"
		} else if a.WorstMargin < cfg.FloorMarginPct {
			st = "thin"
		}
		rep.Counts[st]++
		rep.Rows = append(rep.Rows, astraMarginRow{
			Model: a.Model, Group: a.WorstGroup, ChannelID: a.WorstChannelID, ChannelName: a.WorstChannel,
			ModelRatio: a.WorstMR, OfficialRatio: a.OfficialRatio, GroupRatio: a.MinGR,
			SaleDiscountPct: a.WorstSalePct, CostFactor: a.WorstFactor, CostDiscountPct: a.WorstFactor * 100,
			MarginPct: a.WorstMargin, Status: st,
		})
		if a.WorstMargin >= cfg.FloorMarginPct {
			continue
		}
		target := cfg.TargetMarginPct
		if target > 89 {
			target = 89
		}
		targetSale := a.WorstFactor / (1 - target/100)
		if targetSale <= 0 || a.MinGR <= 0 || a.OfficialRatio <= 0 {
			continue
		}
		reqMR := a.OfficialRatio * targetSale / a.MinGR
		reqMR = math.Ceil(reqMR*100) / 100
		capped := false
		if cfg.OfficialCapPct > 0 && a.MaxGR > 0 {
			capMR := a.OfficialRatio * (cfg.OfficialCapPct / 100) / a.MaxGR
			capMR = math.Floor(capMR*100) / 100
			if reqMR > capMR {
				reqMR = capMR
				capped = true
			}
		}
		if reqMR <= a.WorstMR+0.004 {
			continue
		}
		projected := (1 - a.WorstFactor/(reqMR*a.MinGR/a.OfficialRatio)) * 100
		reason := fmt.Sprintf("最差分组 %s 毛利 %.1f%%，低于护栏 %.0f%%，建议上调倍率至 %.2f", a.WorstGroup, a.WorstMargin, cfg.FloorMarginPct, reqMR)
		if capped {
			reason += "（受官价上限约束，未能完全达到目标毛利，请人工复核渠道或分组）"
		}
		rep.Suggestions = append(rep.Suggestions, astraGuardrailSuggestion{
			Model: a.Model, Group: a.WorstGroup, ChannelID: a.WorstChannelID, ChannelName: a.WorstChannel,
			CurrentMR: a.WorstMR, SuggestedMR: reqMR, MarginPct: a.WorstMargin, ProjectedMarginPct: projected,
			SaleDiscountPct: a.WorstSalePct, NewSaleDiscountPct: reqMR * a.MinGR / a.OfficialRatio * 100,
			CostFactor: a.WorstFactor, Capped: capped, Reason: reason,
		})
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		if rep.Rows[i].MarginPct != rep.Rows[j].MarginPct {
			return rep.Rows[i].MarginPct < rep.Rows[j].MarginPct
		}
		return rep.Rows[i].Model < rep.Rows[j].Model
	})
	if rowLimit > 0 && len(rep.Rows) > rowLimit {
		rep.Rows = rep.Rows[:rowLimit]
	}
	sort.Slice(rep.Suggestions, func(i, j int) bool {
		if rep.Suggestions[i].MarginPct != rep.Suggestions[j].MarginPct {
			return rep.Suggestions[i].MarginPct < rep.Suggestions[j].MarginPct
		}
		return rep.Suggestions[i].Model < rep.Suggestions[j].Model
	})
	if len(rep.Suggestions) > 100 {
		rep.Suggestions = rep.Suggestions[:100]
	}
	return rep
}

// astraCostForLog 按日志的实收额度与当前分组/模型价格比例，反推该次调用上游估算成本（USD）。
func astraCostForLog(l astraLogLite, snap astraPricingSnapshot, costByCh map[int]model.AstraChannelCost) (float64, bool) {
	revUSD := float64(l.Quota) / astraQuotaPerUSD
	if revUSD <= 0 {
		return 0, true
	}
	cc, ok := costByCh[l.ChannelID]
	if !ok {
		return 0, false
	}
	factor, known := model.AstraChannelCostFactor(cc, l.ModelName)
	if !known || factor < 0 {
		return 0, false
	}
	if factor == 0 {
		return 0, true
	}
	mr, ok := snap.ModelRatio[l.ModelName]
	if !ok || mr <= 0 {
		return 0, false
	}
	gr := snap.GroupRatio[l.Grp]
	if gr <= 0 {
		// 日志分组缺失时按 default 族估算。
		gr = snap.GroupRatio["universal-default"]
	}
	if gr <= 0 {
		return 0, false
	}
	off := astraOfficialRatio(l.ModelName, mr)
	if off <= 0 {
		return 0, false
	}
	sale := mr * gr / off
	if sale <= 0 {
		return 0, false
	}
	cost := revUSD * factor / sale
	if cost < 0 {
		cost = 0
	}
	return cost, true
}

func astraAdminFinanceJSONError(c *gin.Context, code int, msg string) {
	c.JSON(code, gin.H{"success": false, "message": msg})
}

// AstraAdminFinanceOverview GET /api/astra/admin/finance/overview
func AstraAdminFinanceOverview(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	if err := model.AstraEnsureFinanceSeed(); err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "初始化财务账本失败："+err.Error())
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	if days < 1 || days > 90 {
		days = 7
	}
	snap, err := astraReadPricingSnapshot()
	if err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, err.Error())
		return
	}
	cfg := astraReadGuardrailConfig()
	now := time.Now().Unix()
	cst := time.FixedZone("CST", 8*3600)

	var upstreams []model.AstraUpstream
	_ = model.DB.Order("id asc").Find(&upstreams).Error
	var costRows []model.AstraChannelCost
	_ = model.DB.Order("channel_id asc").Find(&costRows).Error
	costByCh := map[int]model.AstraChannelCost{}
	upByID := map[int]model.AstraUpstream{}
	for _, u := range upstreams {
		upByID[u.ID] = u
	}
	for _, cc := range costRows {
		costByCh[cc.ChannelID] = cc
	}

	type chLite struct {
		ID     int    `gorm:"column:id"`
		Name   string `gorm:"column:name"`
		Status int    `gorm:"column:status"`
	}
	var channels []chLite
	_ = model.DB.Table("channels").Select("id,name,status").Find(&channels).Error
	chStatus := map[int]int{}
	chName := map[int]string{}
	for _, ch := range channels {
		chStatus[ch.ID] = ch.Status
		chName[ch.ID] = ch.Name
	}
	upChannelCount := map[int]int{}
	for _, cc := range costRows {
		if chStatus[cc.ChannelID] == 1 && cc.UpstreamID > 0 {
			upChannelCount[cc.UpstreamID]++
		}
	}

	// 扫描最近日志：一次覆盖余额估算与阶段营收/成本。
	minBalanceAt := now - int64(days)*86400
	for _, u := range upstreams {
		if u.BalanceAt > 0 && u.BalanceAt < minBalanceAt {
			minBalanceAt = u.BalanceAt
		}
	}
	var logs []astraLogLite
	_ = model.DB.Table("logs").
		Select("created_at, model_name, \"group\" AS grp, quota, channel_id, user_id").
		Where("type = ? AND created_at >= ?", 2, minBalanceAt).Scan(&logs).Error
	sort.Slice(logs, func(i, j int) bool { return logs[i].CreatedAt < logs[j].CreatedAt })
	// 营收/成本只统计外部商业调用：管理员自测与 internal 内部组不计入经营利润（余额消耗仍统计）。
	type userRoleLite struct {
		ID   int `gorm:"column:id"`
		Role int `gorm:"column:role"`
	}
	var roleRows []userRoleLite
	_ = model.DB.Table("users").Select("id, role").Where("role >= ?", 10).Scan(&roleRows).Error
	adminUsers := map[int]bool{}
	for _, r := range roleRows {
		adminUsers[r.ID] = true
	}

	upSpendUSD := map[int]float64{}
	dayStart := now - int64(days)*86400
	dayBuckets := map[string]*struct {
		Date       string  `json:"date"`
		RevenueCny float64 `json:"revenueCny"`
		CostCny    float64 `json:"costCny"`
		ProfitCny  float64 `json:"profitCny"`
		Requests   int     `json:"requests"`
	}{}
	for i := days - 1; i >= 0; i-- {
		d := time.Unix(now, 0).In(cst).AddDate(0, 0, -i).Format("2006-01-02")
		dayBuckets[d] = &struct {
			Date       string  `json:"date"`
			RevenueCny float64 `json:"revenueCny"`
			CostCny    float64 `json:"costCny"`
			ProfitCny  float64 `json:"profitCny"`
			Requests   int     `json:"requests"`
		}{Date: d}
	}
	var periodRevenueUSD, periodCostUSD, periodUnknownRevenueUSD float64
	periodRequests := 0
	for _, l := range logs {
		costUSD, known := astraCostForLog(l, snap, costByCh)
		revUSD := float64(l.Quota) / astraQuotaPerUSD
		if cc, ok := costByCh[l.ChannelID]; ok && cc.UpstreamID > 0 {
			if u, ok := upByID[cc.UpstreamID]; ok && l.CreatedAt > u.BalanceAt {
				if known {
					upSpendUSD[cc.UpstreamID] += costUSD
				}
			}
		}
		if l.CreatedAt >= dayStart && !adminUsers[l.UserID] && l.Grp != "internal" {
			periodRequests++
			periodRevenueUSD += revUSD
			if known {
				periodCostUSD += costUSD
			} else {
				periodUnknownRevenueUSD += revUSD
			}
			d := time.Unix(l.CreatedAt, 0).In(cst).Format("2006-01-02")
			if b, ok := dayBuckets[d]; ok {
				b.RevenueCny += astraUsdToCny(revUSD)
				b.CostCny += astraUsdToCny(costUSD)
				b.Requests++
			}
		}
	}
	daily := make([]gin.H, 0, len(dayBuckets))
	keys := make([]string, 0, len(dayBuckets))
	for k := range dayBuckets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b := dayBuckets[k]
		b.ProfitCny = b.RevenueCny - b.CostCny
		daily = append(daily, gin.H{
			"date": b.Date, "revenueCny": astraRound2(b.RevenueCny), "costCny": astraRound2(b.CostCny),
			"profitCny": astraRound2(b.ProfitCny), "requests": b.Requests,
		})
	}
	profitUSD := periodRevenueUSD - periodCostUSD
	marginPct := 0.0
	if periodRevenueUSD > 0 {
		marginPct = profitUSD / periodRevenueUSD * 100
	}
	summary := gin.H{
		"days": days, "revenueCny": astraRound2(astraUsdToCny(periodRevenueUSD)),
		"costCny": astraRound2(astraUsdToCny(periodCostUSD)), "profitCny": astraRound2(astraUsdToCny(profitUSD)),
		"marginPct": astraRound2(marginPct), "requests": periodRequests,
		"unknownCostRevenueCny": astraRound2(astraUsdToCny(periodUnknownRevenueUSD)),
	}

	upViews := make([]gin.H, 0, len(upstreams))
	totalBalanceCNY := 0.0
	lowCount := 0
	lowDetails := make([]string, 0)
	alerts := make([]gin.H, 0)
	for _, u := range upstreams {
		spendUSD := upSpendUSD[u.ID]
		est := u.Balance
		if u.Currency == "USD" {
			est = u.Balance - spendUSD
		} else {
			est = u.Balance - spendUSD*astraFxCNY
		}
		if est < 0 {
			est = 0
		}
		estCNY := est
		if u.Currency == "USD" {
			estCNY = est * astraFxCNY
		}
		balanceCNY := u.Balance
		if u.Currency == "USD" {
			balanceCNY = u.Balance * astraFxCNY
		}
		totalBalanceCNY += estCNY
		low := u.LowThreshold > 0 && est <= u.LowThreshold
		if low {
			lowCount++
			lowDetails = append(lowDetails, fmt.Sprintf("%s %s %.2f", u.Name, map[string]string{"USD": "$", "CNY": "¥"}[u.Currency], est))
		}
		upViews = append(upViews, gin.H{
			"id": u.ID, "name": u.Name, "host": u.Host, "currency": u.Currency,
			"balance": astraRound2(u.Balance), "balanceAt": u.BalanceAt, "note": u.Note,
			"lowThreshold": u.LowThreshold, "estimatedBalance": astraRound2(est),
			"estimatedSpend": astraRound2(spendUSD), "balanceCny": astraRound2(balanceCNY),
			"estimatedCny": astraRound2(estCNY), "low": low, "channelCount": upChannelCount[u.ID],
		})
	}
	if lowCount > 0 {
		alerts = append(alerts, gin.H{
			"level":  "danger",
			"title":  fmt.Sprintf("%d 个上游余额偏低", lowCount),
			"detail": "估算剩余：" + strings.Join(lowDetails, "、") + "；低于提醒阈值，建议按需充值并在账本里记一笔。",
		})
	}

	// 渠道成本清单（只列在用渠道，排除免费渠道；未知成本也列出以便补录）。
	costViews := make([]gin.H, 0, len(costRows))
	for _, cc := range costRows {
		st := chStatus[cc.ChannelID]
		if st != 1 {
			continue
		}
		if cc.CostFactor == 0 {
			continue
		}
		upName := ""
		if u, ok := upByID[cc.UpstreamID]; ok {
			upName = u.Name
		}
		name := chName[cc.ChannelID]
		if name == "" {
			name = cc.ChannelName
		}
		costViews = append(costViews, gin.H{
			"channelId": cc.ChannelID, "channelName": name, "upstreamId": cc.UpstreamID,
			"upstreamName": upName, "costFactor": cc.CostFactor, "rules": cc.Rules,
			"note": cc.Note, "updatedAt": cc.UpdatedAt, "known": cc.CostFactor >= 0,
		})
	}
	sort.Slice(costViews, func(i, j int) bool {
		ai, _ := costViews[i]["known"].(bool)
		aj, _ := costViews[j]["known"].(bool)
		if ai != aj {
			return !ai
		}
		return costViews[i]["channelId"].(int) < costViews[j]["channelId"].(int)
	})

	report := astraComputeMarginReport(snap, cfg, 120)
	if report.Counts["loss"] > 0 {
		alerts = append(alerts, gin.H{
			"level": "danger", "title": fmt.Sprintf("%d 个模型亏损", report.Counts["loss"]),
			"detail": fmt.Sprintf("按最差付费分组测算毛利为负；护栏预览可查看调价建议（当前护栏下限 %.0f%%）。", cfg.FloorMarginPct),
		})
	}
	if report.Counts["thin"] > 0 {
		alerts = append(alerts, gin.H{
			"level": "warn", "title": fmt.Sprintf("%d 个模型毛利偏薄", report.Counts["thin"]),
			"detail": fmt.Sprintf("毛利低于护栏下限 %.0f%%，可在下方护栏里预览并选择性调整。", cfg.FloorMarginPct),
		})
	}
	if report.UnknownCost > 0 {
		alerts = append(alerts, gin.H{
			"level": "info", "title": fmt.Sprintf("%d 个模型成本未登记", report.UnknownCost),
			"detail": "请到渠道成本里补齐成本系数或规则，否则这部分利润只能算收入不能算成本。",
		})
	}

	// 最近流水
	var txns []model.AstraUpstreamTxn
	_ = model.DB.Order("created_at desc, id desc").Limit(40).Find(&txns).Error
	ledger := make([]gin.H, 0, len(txns))
	for _, t := range txns {
		name := ""
		cur := t.Currency
		if u, ok := upByID[t.UpstreamID]; ok {
			name = u.Name
			if cur == "" {
				cur = u.Currency
			}
		}
		ledger = append(ledger, gin.H{
			"id": t.ID, "upstreamId": t.UpstreamID, "upstreamName": name, "kind": t.Kind,
			"amount": astraRound2(t.Amount), "balanceAfter": astraRound2(t.BalanceAfter),
			"currency": cur, "note": t.Note, "actor": t.Actor, "createdAt": t.CreatedAt,
		})
	}
	var glogs []model.AstraGuardrailLog
	_ = model.DB.Order("created_at desc, id desc").Limit(20).Find(&glogs).Error

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"summary": summary, "upstreams": upViews, "channelCosts": costViews,
			"alerts": alerts, "daily": daily, "ledger": ledger,
			"margin":          report,
			"guardrail":       gin.H{"config": cfg, "logs": glogs},
			"totalBalanceCny": astraRound2(totalBalanceCNY),
			"fxCny":           astraFxCNY, "asOf": now,
		},
	})
}

// AstraAdminUpdateUpstream PATCH /api/astra/admin/finance/upstreams/:id
func AstraAdminUpdateUpstream(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	id, _ := strconv.Atoi(c.Param("id"))
	var u model.AstraUpstream
	if err := model.DB.First(&u, id).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusNotFound, "上游不存在")
		return
	}
	var req struct {
		Balance      *float64 `json:"balance"`
		LowThreshold *float64 `json:"lowThreshold"`
		Note         *string  `json:"note"`
		Host         *string  `json:"host"`
		Currency     *string  `json:"currency"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "参数格式不正确")
		return
	}
	now := time.Now().Unix()
	if req.Currency != nil {
		cur := strings.ToUpper(strings.TrimSpace(*req.Currency))
		if cur != "USD" && cur != "CNY" {
			astraAdminFinanceJSONError(c, http.StatusBadRequest, "币种只支持 USD 或 CNY")
			return
		}
		u.Currency = cur
	}
	if req.Host != nil {
		u.Host = strings.TrimSpace(*req.Host)
	}
	if req.Note != nil {
		u.Note = strings.TrimSpace(*req.Note)
	}
	if req.LowThreshold != nil {
		if *req.LowThreshold < 0 {
			astraAdminFinanceJSONError(c, http.StatusBadRequest, "低余额阈值不能为负")
			return
		}
		u.LowThreshold = *req.LowThreshold
	}
	oldBalance := u.Balance
	if req.Balance != nil {
		if *req.Balance < -1e9 {
			astraAdminFinanceJSONError(c, http.StatusBadRequest, "余额不正确")
			return
		}
		u.Balance = *req.Balance
		u.BalanceAt = now
	}
	u.UpdatedAt = now
	if err := model.DB.Save(&u).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	if req.Balance != nil && math.Abs(u.Balance-oldBalance) > 1e-9 {
		_ = model.DB.Create(&model.AstraUpstreamTxn{
			UpstreamID: u.ID, Kind: "adjust", Amount: astraRound2(u.Balance - oldBalance),
			BalanceAfter: u.Balance, Currency: u.Currency, Note: "手动校准余额快照",
			Actor: astraActor(c), CreatedAt: now,
		}).Error
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": u})
}

// AstraAdminAddUpstreamTxn POST /api/astra/admin/finance/upstreams/:id/txns
func AstraAdminAddUpstreamTxn(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	id, _ := strconv.Atoi(c.Param("id"))
	var u model.AstraUpstream
	if err := model.DB.First(&u, id).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusNotFound, "上游不存在")
		return
	}
	var req struct {
		Kind   string  `json:"kind"`
		Amount float64 `json:"amount"`
		Note   string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "参数格式不正确")
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if kind != "topup" && kind != "adjust" && kind != "spend" {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "流水类型不正确")
		return
	}
	amt := req.Amount
	if kind == "topup" && amt < 0 {
		amt = -amt
	}
	if kind == "spend" && amt > 0 {
		amt = -amt
	}
	if math.Abs(amt) < 1e-9 {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "金额不能为 0")
		return
	}
	now := time.Now().Unix()
	u.Balance = astraRound2(u.Balance + amt)
	if u.Balance < 0 {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "余额不足，不能扣成负数")
		return
	}
	u.BalanceAt = now
	u.UpdatedAt = now
	if err := model.DB.Save(&u).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		if kind == "topup" {
			note = "充值"
		} else if kind == "spend" {
			note = "登记消耗"
		} else {
			note = "余额调整"
		}
	}
	txn := model.AstraUpstreamTxn{
		UpstreamID: u.ID, Kind: kind, Amount: amt, BalanceAfter: u.Balance,
		Currency: u.Currency, Note: note, Actor: astraActor(c), CreatedAt: now,
	}
	if err := model.DB.Create(&txn).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "写入流水失败："+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"upstream": u, "txn": txn}})
}

// AstraAdminUpdateChannelCost PATCH /api/astra/admin/finance/channel-costs/:channelId
func AstraAdminUpdateChannelCost(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	chID, _ := strconv.Atoi(c.Param("channelId"))
	var req struct {
		CostFactor *float64 `json:"costFactor"`
		Rules      *string  `json:"rules"`
		UpstreamID *int     `json:"upstreamId"`
		Note       *string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "参数格式不正确")
		return
	}
	var cc model.AstraChannelCost
	if err := model.DB.Where("channel_id = ?", chID).First(&cc).Error; err != nil {
		var ch struct {
			ID   int    `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		if err := model.DB.Table("channels").Select("id,name").Where("id = ?", chID).First(&ch).Error; err != nil {
			astraAdminFinanceJSONError(c, http.StatusNotFound, "渠道不存在")
			return
		}
		cc = model.AstraChannelCost{ChannelID: chID, ChannelName: ch.Name, CostFactor: -1}
	}
	if req.CostFactor != nil {
		if *req.CostFactor < -1 || *req.CostFactor > 5 {
			astraAdminFinanceJSONError(c, http.StatusBadRequest, "成本系数需在 -1（未设置）到 5 之间")
			return
		}
		cc.CostFactor = *req.CostFactor
	}
	if req.Rules != nil {
		raw := strings.TrimSpace(*req.Rules)
		if raw != "" {
			var rules map[string]float64
			if err := json.Unmarshal([]byte(raw), &rules); err != nil {
				astraAdminFinanceJSONError(c, http.StatusBadRequest, "规则需要是 JSON，如 {\"claude\":0.176,\"default\":0.144}")
				return
			}
			for k, v := range rules {
				if v < 0 || v > 5 || k == "" {
					astraAdminFinanceJSONError(c, http.StatusBadRequest, "规则里的成本系数需在 0–5 之间")
					return
				}
			}
			if b, err := json.Marshal(rules); err == nil {
				raw = string(b)
			}
		}
		cc.Rules = raw
	}
	if req.UpstreamID != nil {
		if *req.UpstreamID < 0 {
			astraAdminFinanceJSONError(c, http.StatusBadRequest, "上游编号不正确")
			return
		}
		if *req.UpstreamID > 0 {
			var n int64
			model.DB.Model(&model.AstraUpstream{}).Where("id = ?", *req.UpstreamID).Count(&n)
			if n == 0 {
				astraAdminFinanceJSONError(c, http.StatusBadRequest, "上游不存在")
				return
			}
		}
		cc.UpstreamID = *req.UpstreamID
	}
	if req.Note != nil {
		cc.Note = strings.TrimSpace(*req.Note)
	}
	cc.UpdatedAt = time.Now().Unix()
	if err := model.DB.Save(&cc).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": cc})
}

// AstraAdminRefreshChannelCosts POST /api/astra/admin/finance/channel-costs/refresh
func AstraAdminRefreshChannelCosts(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	if err := model.AstraEnsureFinanceSeed(); err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, err.Error())
		return
	}
	var n int64
	_ = model.DB.Model(&model.AstraChannelCost{}).Count(&n).Error
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"count": n}})
}

// AstraAdminGuardrailPreview POST /api/astra/admin/finance/guardrail/preview
func AstraAdminGuardrailPreview(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	snap, err := astraReadPricingSnapshot()
	if err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, err.Error())
		return
	}
	cfg := astraReadGuardrailConfig()
	rep := astraComputeMarginReport(snap, cfg, 200)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"config": cfg, "margin": rep}})
}

// AstraAdminGuardrailConfig PUT /api/astra/admin/finance/guardrail/config
func AstraAdminGuardrailConfig(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	cfg := astraReadGuardrailConfig()
	if err := c.ShouldBindJSON(&cfg); err != nil {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "参数格式不正确")
		return
	}
	cfg, err := astraValidateGuardrailConfig(cfg)
	if err != nil {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, err.Error())
		return
	}
	raw, _ := json.Marshal(cfg)
	if err := model.UpdateOption(astraGuardrailOpt, string(raw)); err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	_ = model.DB.Create(&model.AstraGuardrailLog{
		CreatedAt: time.Now().Unix(), Actor: astraActor(c), Trigger: "config", Action: "update",
		Summary: fmt.Sprintf("更新护栏配置：下限 %.0f%%，目标 %.0f%%，官价上限 %.0f%%，%s",
			cfg.FloorMarginPct, cfg.TargetMarginPct, cfg.OfficialCapPct, map[bool]string{true: "自动应用开", false: "仅建议"}[cfg.AutoApply]),
	}).Error
	c.JSON(http.StatusOK, gin.H{"success": true, "data": cfg})
}

type astraGuardrailApplyReq struct {
	Models []string `json:"models"`
}

type astraGuardrailApplyResult struct {
	BackupID      string               `json:"backupId"`
	Changes       []astraPricingChange `json:"changes"`
	Margin        astraMarginReport    `json:"margin"`
	AppliedModels []string             `json:"appliedModels"`
}

func astraApplyGuardrailInternal(actor, trigger string, onlyModels []string, lock bool) (*astraGuardrailApplyResult, error) {
	if lock {
		astraPricingMu.Lock()
		defer astraPricingMu.Unlock()
	}
	snap, err := astraReadPricingSnapshot()
	if err != nil {
		return nil, err
	}
	cfg := astraReadGuardrailConfig()
	rep := astraComputeMarginReport(snap, cfg, 1)
	filter := map[string]bool{}
	for _, m := range onlyModels {
		if strings.TrimSpace(m) != "" {
			filter[strings.TrimSpace(m)] = true
		}
	}
	next := astraClonePricing(snap)
	changes := make([]astraPricingChange, 0)
	applied := make([]string, 0)
	for _, s := range rep.Suggestions {
		if len(filter) > 0 && !filter[s.Model] {
			continue
		}
		cur := next.ModelRatio[s.Model]
		if s.SuggestedMR <= cur+0.004 {
			continue
		}
		next.ModelRatio[s.Model] = s.SuggestedMR
		changes = append(changes, astraPricingChange{Field: "modelRatio", Key: s.Model, Old: cur, New: s.SuggestedMR})
		applied = append(applied, s.Model)
	}
	if len(changes) == 0 {
		return nil, fmt.Errorf("当前没有可应用的调价建议")
	}
	backupID, err := astraSavePricingBackup(snap, actor, "自动调价护栏（"+trigger+"）", "apply", changes)
	if err != nil {
		return nil, fmt.Errorf("保存备份失败，未做修改：%w", err)
	}
	if err := astraWritePricingSnapshot(next); err != nil {
		_ = astraWritePricingSnapshot(snap)
		return nil, fmt.Errorf("写入价格失败，已还原：%w", err)
	}
	changesJSON, _ := json.Marshal(changes)
	summary := fmt.Sprintf("护栏上调 %d 个模型倍率（%s）", len(changes), trigger)
	_ = model.DB.Create(&model.AstraGuardrailLog{
		CreatedAt: time.Now().Unix(), Actor: actor, Trigger: trigger, Action: "apply",
		Summary: summary, BackupID: backupID, ChangesJSON: string(changesJSON),
	}).Error
	newRep := astraComputeMarginReport(next, cfg, 200)
	return &astraGuardrailApplyResult{BackupID: backupID, Changes: changes, Margin: newRep, AppliedModels: applied}, nil
}

// AstraAdminGuardrailApply POST /api/astra/admin/finance/guardrail/apply
func AstraAdminGuardrailApply(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	var req astraGuardrailApplyReq
	_ = c.ShouldBindJSON(&req)
	if len(req.Models) == 0 {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "请先选择要应用的调价模型（支持按模型勾选）")
		return
	}
	res, err := astraApplyGuardrailInternal(astraActor(c), "manual", req.Models, true)
	if err != nil {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// StartAstraFinanceWorker 启动护栏巡检：默认只建议不自动改价；开启自动应用后由 worker 执行并留备份。
func StartAstraFinanceWorker() {
	go func() {
		time.Sleep(25 * time.Second)
		lastLowAlert := int64(0)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			func() {
				cfg := astraReadGuardrailConfig()
				if !cfg.Enabled {
					return
				}
				// 自动调价需同时开启 enabled + autoApply；每轮都重新读取价格快照。
				var lastRun int64
				var lg model.AstraGuardrailLog
				if err := model.DB.Where("trigger = ? AND action = ?", "auto_tick", "apply").Order("id desc").First(&lg).Error; err == nil {
					lastRun = lg.CreatedAt
				}
				intervalSec := int64(cfg.CheckIntervalMin) * 60
				if intervalSec < 300 {
					intervalSec = 300
				}
				if cfg.AutoApply && time.Now().Unix()-lastRun >= intervalSec {
					if res, err := astraApplyGuardrailInternal("system", "auto_tick", nil, true); err == nil && res != nil {
						_ = res
					}
				}
				// 低余额/亏损巡检日志：每 12 小时最多记一次，看板实时展示告警。
				if time.Now().Unix()-lastLowAlert >= 12*3600 {
					lastLowAlert = time.Now().Unix()
					var lowNames []string
					var ups []model.AstraUpstream
					_ = model.DB.Find(&ups).Error
					now := time.Now().Unix()
					for _, u := range ups {
						if u.LowThreshold > 0 && u.BalanceAt > 0 && (u.Balance <= u.LowThreshold || now-u.BalanceAt > 3*86400) {
							lowNames = append(lowNames, u.Name)
						}
					}
					if len(lowNames) > 0 {
						_ = model.DB.Create(&model.AstraGuardrailLog{
							CreatedAt: now, Actor: "system", Trigger: "balance", Action: "alert",
							Summary: "巡检提醒：以下上游余额偏低或快照超过 3 天未更新：" + strings.Join(lowNames, "、"),
						}).Error
					}
				}
			}()
			<-ticker.C
		}
	}()
}

// ===================== 登录 / 注册风控管理 =====================

// AstraAdminRiskOverview GET /api/astra/admin/finance/risk/overview
func AstraAdminRiskOverview(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if limit < 10 || limit > 300 {
		limit = 100
	}
	now := time.Now().Unix()
	type countRow struct {
		Event string `gorm:"column:event"`
		N     int64  `gorm:"column:n"`
	}
	summary := map[string]int64{
		"loginSuccess24h": 0, "loginFailed24h": 0, "loginBlocked24h": 0,
		"registerSuccess24h": 0, "registerFailed24h": 0, "registerBlocked24h": 0,
	}
	var counts []countRow
	_ = model.DB.Model(&model.AstraAuthEvent{}).
		Select("event, count(*) AS n").Where("created_at >= ?", now-86400).Group("event").Scan(&counts).Error
	for _, r := range counts {
		switch r.Event {
		case "login_success":
			summary["loginSuccess24h"] = r.N
		case "login_failed":
			summary["loginFailed24h"] = r.N
		case "login_blocked":
			summary["loginBlocked24h"] = r.N
		case "register_success":
			summary["registerSuccess24h"] = r.N
		case "register_failed":
			summary["registerFailed24h"] = r.N
		case "register_blocked":
			summary["registerBlocked24h"] = r.N
		}
	}
	var events []model.AstraAuthEvent
	_ = model.DB.Order("created_at desc, id desc").Limit(limit).Find(&events).Error
	var blocks []model.AstraAuthBlock
	_ = model.DB.Where("until > ?", now).Order("until desc").Find(&blocks).Error
	// 自动锁定的用户名 / IP（15 分钟窗口内失败次数达阈值且之后没有成功）。
	type lockRow struct {
		Key  string `gorm:"column:key"`
		N    int64  `gorm:"column:n"`
		Last int64  `gorm:"column:last"`
	}
	autoUsers := make([]gin.H, 0)
	var urows []lockRow
	_ = model.DB.Model(&model.AstraAuthEvent{}).
		Select("username AS key, count(*) AS n, max(created_at) AS last").
		Where("event = ? AND created_at >= ? AND username != ''", "login_failed", now-model.AstraLoginWindowSec).
		Group("username").Having("count(*) >= ?", model.AstraLoginUserMax).Scan(&urows).Error
	for _, r := range urows {
		var succ int64
		_ = model.DB.Model(&model.AstraAuthEvent{}).Where(
			"event = ? AND username = ? AND created_at > ?", "login_success", r.Key, r.Last,
		).Count(&succ).Error
		if succ == 0 {
			autoUsers = append(autoUsers, gin.H{"scope": "username", "key": r.Key, "failures": r.N, "lastAt": r.Last, "until": r.Last + model.AstraLoginWindowSec})
		}
	}
	autoIPs := make([]gin.H, 0)
	var irows []lockRow
	_ = model.DB.Model(&model.AstraAuthEvent{}).
		Select("ip AS key, count(*) AS n, max(created_at) AS last").
		Where("event = ? AND created_at >= ? AND ip != ''", "login_failed", now-model.AstraLoginWindowSec).
		Group("ip").Having("count(*) >= ?", model.AstraLoginIPMax).Scan(&irows).Error
	for _, r := range irows {
		var succ int64
		_ = model.DB.Model(&model.AstraAuthEvent{}).Where(
			"event = ? AND ip = ? AND created_at > ?", "login_success", r.Key, r.Last,
		).Count(&succ).Error
		if succ == 0 {
			autoIPs = append(autoIPs, gin.H{"scope": "ip", "key": r.Key, "failures": r.N, "lastAt": r.Last, "until": r.Last + model.AstraLoginWindowSec})
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"summary": summary, "events": events, "blocks": blocks,
		"autoLockedUsers": autoUsers, "autoLockedIps": autoIPs,
		"rules": gin.H{
			"loginWindowMin": 15, "loginUserMax": model.AstraLoginUserMax, "loginIpMax": model.AstraLoginIPMax,
			"registerWindowMin": 60, "registerIpMax": model.AstraRegisterIPMax,
		}, "asOf": now,
	}})
}

// AstraAdminCreateRiskBlock POST /api/astra/admin/finance/risk/blocks
func AstraAdminCreateRiskBlock(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	var req struct {
		Scope   string `json:"scope"`
		Key     string `json:"key"`
		Minutes int    `json:"minutes"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "参数格式不正确")
		return
	}
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope != "ip" && scope != "username" {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "封禁范围只支持 ip 或 username")
		return
	}
	key := strings.TrimSpace(req.Key)
	if scope == "username" {
		key = strings.ToLower(key)
	}
	if key == "" {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "请填写要限制的账号或 IP")
		return
	}
	if req.Minutes <= 0 {
		req.Minutes = 60
	}
	if req.Minutes > 43200 {
		astraAdminFinanceJSONError(c, http.StatusBadRequest, "最长限制 30 天")
		return
	}
	now := time.Now().Unix()
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "管理员手动限制"
	}
	b := model.AstraAuthBlock{
		Scope: scope, Key: key, Reason: reason, Until: now + int64(req.Minutes)*60,
		CreatedBy: astraActor(c), CreatedAt: now,
	}
	if err := model.DB.Create(&b).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	model.AstraRecordAuthEvent("block_manual", func() string {
		if scope == "username" {
			return key
		}
		return ""
	}(), 0, func() string {
		if scope == "ip" {
			return key
		}
		return ""
	}(), "", fmt.Sprintf("%s 至 %s：%s", scope, time.Unix(b.Until, 0).Format("2006-01-02 15:04"), reason))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": b})
}

// AstraAdminDeleteRiskBlock DELETE /api/astra/admin/finance/risk/blocks/:id
func AstraAdminDeleteRiskBlock(c *gin.Context) {
	if !astraRequireRoot(c) {
		return
	}
	id, _ := strconv.Atoi(c.Param("id"))
	var b model.AstraAuthBlock
	if err := model.DB.First(&b, id).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusNotFound, "限制不存在")
		return
	}
	if err := model.DB.Delete(&b).Error; err != nil {
		astraAdminFinanceJSONError(c, http.StatusInternalServerError, "解除失败："+err.Error())
		return
	}
	model.AstraRecordAuthEvent("block_lifted", func() string {
		if b.Scope == "username" {
			return b.Key
		}
		return ""
	}(), 0, func() string {
		if b.Scope == "ip" {
			return b.Key
		}
		return ""
	}(), "", "管理员解除限制："+b.Reason)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": id}})
}
