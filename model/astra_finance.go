package model

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

// Astra 运营财务账本 / 自动调价护栏数据模型。
// 说明：余额与成本系数都是可编辑的运营口径，利润看板按「真实售价 × 上游成本系数」估算。

type AstraUpstream struct {
	ID           int     `gorm:"primaryKey" json:"id"`
	Name         string  `gorm:"size:80;uniqueIndex" json:"name"`
	Host         string  `gorm:"size:160" json:"host"`
	Currency     string  `gorm:"size:8" json:"currency"`
	Balance      float64 `json:"balance"`
	BalanceAt    int64   `json:"balanceAt"`
	LowThreshold float64 `json:"lowThreshold"`
	Note         string  `gorm:"size:255" json:"note"`
	CreatedAt    int64   `json:"createdAt"`
	UpdatedAt    int64   `json:"updatedAt"`
}

type AstraUpstreamTxn struct {
	ID           int     `gorm:"primaryKey" json:"id"`
	UpstreamID   int     `gorm:"index" json:"upstreamId"`
	Kind         string  `gorm:"size:20;index" json:"kind"` // topup | adjust | seed_topup
	Amount       float64 `json:"amount"`
	BalanceAfter float64 `json:"balanceAfter"`
	Currency     string  `gorm:"size:8" json:"currency"`
	Note         string  `gorm:"size:255" json:"note"`
	Actor        string  `gorm:"size:64" json:"actor"`
	CreatedAt    int64   `gorm:"index" json:"createdAt"`
}

type AstraChannelCost struct {
	ChannelID   int     `gorm:"primaryKey" json:"channelId"`
	ChannelName string  `gorm:"size:120" json:"channelName"`
	UpstreamID  int     `gorm:"index" json:"upstreamId"`
	CostFactor  float64 `json:"costFactor"`             // 相对官方价；负数表示未设置
	Rules       string  `gorm:"type:text" json:"rules"` // JSON: 模型子串 -> 成本系数
	Note        string  `gorm:"size:255" json:"note"`
	UpdatedAt   int64   `json:"updatedAt"`
}

type AstraGuardrailLog struct {
	ID          int    `gorm:"primaryKey" json:"id"`
	CreatedAt   int64  `gorm:"index" json:"createdAt"`
	Actor       string `gorm:"size:64" json:"actor"`
	Trigger     string `gorm:"size:40" json:"trigger"`
	Action      string `gorm:"size:40" json:"action"`
	Summary     string `gorm:"size:255" json:"summary"`
	BackupID    string `gorm:"size:64" json:"backupId"`
	ChangesJSON string `gorm:"type:text" json:"changesJson"`
}

type astraChannelLite struct {
	ID      int    `gorm:"column:id"`
	Name    string `gorm:"column:name"`
	Status  int    `gorm:"column:status"`
	BaseURL string `gorm:"column:base_url"`
	Remark  string `gorm:"column:remark"`
}

type astraBalanceSeed struct {
	Host     string  `json:"host"`
	Balance  float64 `json:"balance"`
	Currency string  `json:"currency"`
	AsOf     string  `json:"as_of"`
	Source   string  `json:"source"`
}

type astraTopupSeed struct {
	Ts            int64   `json:"ts"`
	Date          string  `json:"date"`
	Provider      string  `json:"provider"`
	Host          string  `json:"host"`
	Amount        float64 `json:"amount"`
	Currency      string  `json:"currency"`
	BalanceBefore float64 `json:"balance_before"`
	BalanceAfter  float64 `json:"balance_after"`
	Note          string  `json:"note"`
}

const (
	AstraBalanceSeedPath = "/opt/astra/state/upstream_balances.json"
	AstraTopupSeedPath   = "/opt/astra/state/upstream_topups.json"
	AstraCstOffset       = 8 * 3600
)

var (
	astraFinanceSeedMu sync.Mutex
	astraFactorRe      = regexp.MustCompile(`0\.[0-9]+`)
)

func astraNow() int64 { return time.Now().Unix() }

func AstraBizNowDateStart(sec int64) int64 {
	t := time.Unix(sec, 0).In(time.FixedZone("CST", AstraCstOffset))
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location()).Unix()
}

func AstraParseAsOfEnd(asOf string) int64 {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(asOf), time.FixedZone("CST", AstraCstOffset))
	if err != nil {
		return astraNow()
	}
	return t.Add(23*time.Hour + 59*time.Minute + 59*time.Second).Unix()
}

func AstraProviderForChannel(name, baseURL, remark string) string {
	s := strings.ToLower(name + " " + baseURL + " " + remark)
	switch {
	case strings.Contains(s, "openlux"):
		return "OpenLux"
	case strings.Contains(s, "relaycore"):
		return "RelayCore"
	case strings.Contains(s, "cca.maya.today") || strings.Contains(s, "bmcca"):
		return "BMCCA"
	case strings.Contains(s, "dragon3"):
		return "Dragon3"
	case strings.Contains(s, "t8api") || strings.Contains(s, "token88"):
		return "Token88"
	case strings.Contains(s, "hapiopen") || strings.Contains(s, "h api"):
		return "H API"
	case strings.Contains(s, "codekey"):
		return "CodeKey"
	case strings.Contains(s, "woofapi") || strings.Contains(s, "woof"):
		return "Woof"
	default:
		return ""
	}
}

func AstraIsFreeChannel(name, baseURL, remark string) bool {
	s := strings.ToLower(name + " " + baseURL + " " + remark)
	for _, k := range []string{
		"讯飞", "agnes", "书生", "intern-ai", "云知声", "unisound", "智谱", "bigmodel",
		"白鹿", "bailu", "chatanywhere", "xinjianya", "cloudflare", "free-bailu",
	} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func AstraGuessChannelCost(id int, name, baseURL, remark string) (float64, string, string) {
	provider := AstraProviderForChannel(name, baseURL, remark)
	if provider == "OpenLux" {
		return 0.144, `{"claude":0.176,"gpt":0.037,"grok":0.073,"gemini":0.144,"default":0.144}`, "OpenLux 四档实测系数（可校准）"
	}
	if provider == "BMCCA" || strings.Contains(name, "元/刀") {
		f := math.Round((0.13/7.3)*10000) / 10000
		return f, "", "0.13 元/刀 折算美元"
	}
	if m := astraFactorRe.FindString(name); m != "" {
		if v, err := strconv.ParseFloat(m, 64); err == nil && v > 0 && v <= 1 {
			if strings.Contains(name, "元/刀") {
				v = math.Round((v/7.3)*10000) / 10000
			}
			return v, "", "从渠道名解析"
		}
	}
	if AstraIsFreeChannel(name, baseURL, remark) {
		return 0, "", "免费 / 签到额度渠道"
	}
	def := map[string]float64{
		"RelayCore": 0.15, "Dragon3": 0.10, "Token88": 0.065,
		"CodeKey": 0.12, "H API": 0.10, "Woof": 0.20,
	}
	if f, ok := def[provider]; ok {
		return f, "", "默认估值，可在渠道成本里校准"
	}
	low := strings.ToLower(name + " " + baseURL)
	switch {
	case strings.Contains(low, "qs.al"):
		return 0.15, "", "默认估值，可在渠道成本里校准"
	case strings.Contains(low, "xdcn"):
		return 0.20, "", "默认估值，可在渠道成本里校准"
	case strings.Contains(low, "hubcodex"):
		return 0.30, "", "默认估值，可在渠道成本里校准"
	}
	// 指定渠道兜底（极速线路等）
	if id == 112 {
		return 0.07, "", "Astra 极速线按 0.07x"
	}
	return -1, "", "待登记成本系数"
}

// AstraEnsureFinanceSeed 初始化上游余额、充值流水与渠道成本（幂等）。
func AstraEnsureFinanceSeed() error {
	astraFinanceSeedMu.Lock()
	defer astraFinanceSeedMu.Unlock()
	if DB == nil {
		return errors.New("database not ready")
	}
	var upCount int64
	if err := DB.Model(&AstraUpstream{}).Count(&upCount).Error; err != nil {
		return err
	}
	if upCount == 0 {
		raw, err := os.ReadFile(AstraBalanceSeedPath)
		if err == nil {
			var seeds map[string]astraBalanceSeed
			if json.Unmarshal(raw, &seeds) == nil {
				now := astraNow()
				for name, s := range seeds {
					cur := strings.ToUpper(strings.TrimSpace(s.Currency))
					if cur == "" {
						cur = "USD"
					}
					threshold := 20.0
					if cur == "CNY" {
						threshold = 140.0
					}
					up := AstraUpstream{
						Name: name, Host: s.Host, Currency: cur, Balance: s.Balance,
						BalanceAt: AstraParseAsOfEnd(s.AsOf), LowThreshold: threshold,
						Note: s.Source, CreatedAt: now, UpdatedAt: now,
					}
					_ = DB.Where("name = ?", name).FirstOrCreate(&up).Error
				}
			}
		}
	}
	if err := AstraSyncChannelCosts(); err != nil {
		return err
	}
	var txnCount int64
	if err := DB.Model(&AstraUpstreamTxn{}).Count(&txnCount).Error; err != nil {
		return err
	}
	if txnCount == 0 {
		raw, err := os.ReadFile(AstraTopupSeedPath)
		if err == nil {
			var tops []astraTopupSeed
			if json.Unmarshal(raw, &tops) == nil {
				for _, t := range tops {
					var up AstraUpstream
					if err := DB.Where("name = ?", t.Provider).First(&up).Error; err != nil {
						if t.Host != "" {
							_ = DB.Where("host = ?", t.Host).First(&up).Error
						}
					}
					if up.ID == 0 {
						continue
					}
					amt := t.Amount
					if strings.ToUpper(t.Currency) == "CNY" && up.Currency == "USD" {
						amt = math.Round((amt/7.3)*100) / 100
					} else if strings.ToUpper(t.Currency) == "USD" && up.Currency == "CNY" {
						amt = math.Round((amt*7.3)*100) / 100
					}
					ts := t.Ts
					if ts == 0 {
						ts = astraNow()
					}
					note := t.Note
					if note == "" {
						note = "初始化充值记录"
					}
					_ = DB.Create(&AstraUpstreamTxn{
						UpstreamID: up.ID, Kind: "seed_topup", Amount: amt,
						BalanceAfter: t.BalanceAfter, Currency: t.Currency, Note: note,
						Actor: "seed", CreatedAt: ts,
					}).Error
				}
			}
		}
	}
	return nil
}

// AstraSyncChannelCosts 给尚未登记成本的新渠道补一行，不覆盖已有手工配置。
func AstraSyncChannelCosts() error {
	var channels []astraChannelLite
	if err := DB.Table("channels").Select("id,name,status,base_url,remark").Find(&channels).Error; err != nil {
		return err
	}
	var ups []AstraUpstream
	_ = DB.Find(&ups).Error
	upByName := map[string]int{}
	for _, u := range ups {
		upByName[u.Name] = u.ID
	}
	var existing []AstraChannelCost
	_ = DB.Find(&existing).Error
	seen := map[int]bool{}
	for _, c := range existing {
		seen[c.ChannelID] = true
	}
	for _, ch := range channels {
		if seen[ch.ID] {
			continue
		}
		factor, rules, note := AstraGuessChannelCost(ch.ID, ch.Name, ch.BaseURL, ch.Remark)
		provider := AstraProviderForChannel(ch.Name, ch.BaseURL, ch.Remark)
		row := AstraChannelCost{
			ChannelID: ch.ID, ChannelName: ch.Name, UpstreamID: upByName[provider],
			CostFactor: factor, Rules: rules, Note: note, UpdatedAt: astraNow(),
		}
		if err := DB.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// AstraChannelCostFactor 计算渠道对某模型的成本系数（相对官方价）。
func AstraChannelCostFactor(ch AstraChannelCost, model string) (float64, bool) {
	base := ch.CostFactor
	known := base >= 0
	if strings.TrimSpace(ch.Rules) != "" {
		var rules map[string]float64
		if json.Unmarshal([]byte(ch.Rules), &rules) == nil && len(rules) > 0 {
			lm := strings.ToLower(model)
			// 按模型家族匹配；`default` 最后兜底。
			for _, fam := range []string{"claude", "gpt", "codex", "grok", "gemini", "deepseek", "glm", "qwen", "kimi", "minimax"} {
				if strings.Contains(lm, fam) {
					if v, ok := rules[fam]; ok {
						return v, true
					}
				}
			}
			if v, ok := rules["default"]; ok {
				return v, true
			}
		}
	}
	if !known {
		return 0, false
	}
	return base, true
}

// AstraGetUpstreamByID 小工具。
func AstraGetUpstreamByID(id int) (*AstraUpstream, error) {
	var u AstraUpstream
	if err := DB.First(&u, id).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

var _ = gorm.ErrRecordNotFound
