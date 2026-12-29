package controller

import (
	"net/http"
	"strconv"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

type astraInsightUser struct {
	UserId   int    `json:"user_id"`
	Username string `json:"username"`
	Role     int    `json:"role"`
	Requests int64  `json:"requests"`
	Quota    int64  `json:"quota"`
	LastAt   int64  `json:"last_at"`
}

type astraInsightModel struct {
	Model    string `json:"model"`
	Requests int64  `json:"requests"`
	Quota    int64  `json:"quota"`
	Users    int64  `json:"users"`
}

type astraInsightCell struct {
	UserId   int    `json:"user_id"`
	Username string `json:"username"`
	Model    string `json:"model"`
	Requests int64  `json:"requests"`
	Quota    int64  `json:"quota"`
}

type astraInsightDaily struct {
	Date       string `json:"date"`
	Users      int64  `json:"users"`
	Requests   int64  `json:"requests"`
	Quota      int64  `json:"quota"`
	TopupUsers int64  `json:"topup_users"`
	TopupQuota int64  `json:"topup_quota"`
	TopupCount int64  `json:"topup_count"`
}

type astraInsightResp struct {
	Days          int                 `json:"days"`
	ExcludeAdmin  bool                `json:"exclude_admin"`
	ActiveUsers   int64               `json:"active_users"`
	Requests      int64               `json:"requests"`
	Quota         int64               `json:"quota"`
	TopupUsers    int64               `json:"topup_users"`
	TopupCount    int64               `json:"topup_count"`
	TopupQuota    int64               `json:"topup_quota"`
	RetainedUsers int64               `json:"retained_users"`
	TodayUsers    int64               `json:"today_users"`
	TodayRequests int64               `json:"today_requests"`
	TodayQuota    int64               `json:"today_quota"`
	Users         []astraInsightUser  `json:"users"`
	Models        []astraInsightModel `json:"models"`
	Matrix        []astraInsightCell  `json:"matrix"`
	Daily         []astraInsightDaily `json:"daily"`
}

// GetAstraInsights 经营分析：用户×模型、每日活跃、充值转化。
// 支持 ?days=7|30|90 与 ?exclude_admin=1，把管理员/内部号的自测剔除，
// 只留真实业务数据。
func GetAstraInsights(c *gin.Context) {
	days := 30
	if v, err := strconv.Atoi(c.DefaultQuery("days", "30")); err == nil && v > 0 && v <= 365 {
		days = v
	}
	excludeAdmin := c.DefaultQuery("exclude_admin", "1") == "1"
	cutoff := time.Now().AddDate(0, 0, -days).Unix()

	modelFilter := " and l.user_id in (select id from users where deleted_at is null)"
	modelFilter += " and l.user_id not in (select id from users where username = 'astra_guest')"
	if excludeAdmin {
		modelFilter += " and l.user_id not in (select id from users where role >= 10)"
	}

	adminFilter := " and u.deleted_at is null "
	adminFilter += " and l.user_id not in (select id from users where username = 'astra_guest') "
	if excludeAdmin {
		adminFilter += " and l.user_id not in (select id from users where role >= 10) "
	}

	resp := astraInsightResp{Days: days, ExcludeAdmin: excludeAdmin}

	model.LOG_DB.Raw(`
		select l.user_id as user_id, u.username as username,
		       u.role as role,
		       count(*) as requests, sum(l.quota) as quota, max(l.created_at) as last_at
		from logs l inner join users u on u.id = l.user_id
		where l.type = 2 and l.created_at >= ? `+adminFilter+`
		group by l.user_id, u.username, u.role
		order by requests desc limit 200`, cutoff).Scan(&resp.Users)

	model.LOG_DB.Raw(`
		select l.model_name as model, count(*) as requests,
		       sum(l.quota) as quota, count(distinct l.user_id) as users
		from logs l
		where l.type = 2 and l.created_at >= ? and l.model_name <> '' `+modelFilter+`
		group by l.model_name order by requests desc limit 30`, cutoff).Scan(&resp.Models)

	model.LOG_DB.Raw(`
		select l.user_id as user_id, coalesce(u.username, '') as username,
		       l.model_name as model, count(*) as requests, sum(l.quota) as quota
		from logs l inner join users u on u.id = l.user_id
		where l.type = 2 and l.created_at >= ? and l.model_name <> '' `+adminFilter+`
		group by l.user_id, u.username, l.model_name
		order by requests desc limit 300`, cutoff).Scan(&resp.Matrix)

	var daily []astraInsightDaily
	model.LOG_DB.Raw(`
		select date(l.created_at, 'unixepoch', '+8 hours') as date,
		       count(distinct l.user_id) as users, count(*) as requests, sum(l.quota) as quota
		from logs l inner join users u on u.id = l.user_id
		where l.type = 2 and l.created_at >= ? `+adminFilter+`
		group by date order by date`, cutoff).Scan(&daily)

	topupFilter := " and r.used_user_id > 0 and u.deleted_at is null and r.key not like 'ASTRA-TEST%' "
	if excludeAdmin {
		topupFilter += " and u.role < 10 "
	}
	var topupDaily []astraInsightDaily
	model.LOG_DB.Raw(`
		select date(r.redeemed_time, 'unixepoch', '+8 hours') as date,
		       count(distinct r.used_user_id) as topup_users, count(*) as topup_count, sum(r.quota) as topup_quota
		from redemptions r inner join users u on u.id = r.used_user_id
		where r.redeemed_time >= ? `+topupFilter+`
		group by date order by date`, cutoff).Scan(&topupDaily)

	// 合并每日活跃与每日充值
	byDate := map[string]*astraInsightDaily{}
	order := []string{}
	for i := range daily {
		d := daily[i]
		byDate[d.Date] = &d
		order = append(order, d.Date)
	}
	for i := range topupDaily {
		d := topupDaily[i]
		if exist, ok := byDate[d.Date]; ok {
			exist.TopupUsers = d.TopupUsers
			exist.TopupCount = d.TopupCount
			exist.TopupQuota = d.TopupQuota
			continue
		}
		byDate[d.Date] = &d
		order = append(order, d.Date)
	}
	for _, k := range order {
		resp.Daily = append(resp.Daily, *byDate[k])
	}

	// 汇总
	for _, u := range resp.Users {
		resp.ActiveUsers++
		resp.Requests += u.Requests
		resp.Quota += u.Quota
	}

	var topupAgg struct {
		Users int64
		Count int64
		Quota int64
	}
	model.LOG_DB.Raw(`
		select count(distinct r.used_user_id) as users, count(*) as count, sum(r.quota) as quota
		from redemptions r inner join users u on u.id = r.used_user_id
		where r.redeemed_time >= ? `+topupFilter, cutoff).Scan(&topupAgg)
	resp.TopupUsers = topupAgg.Users
	resp.TopupCount = topupAgg.Count
	resp.TopupQuota = topupAgg.Quota

	// 充值后是否真的来用过（不限本期，充值后有任何调用即算转化）
	var paying []struct {
		UserId  int
		FirstAt int64
	}
	model.LOG_DB.Raw(`
		select r.used_user_id as user_id, min(r.redeemed_time) as first_at
		from redemptions r inner join users u on u.id = r.used_user_id
		where r.used_user_id > 0 and u.deleted_at is null ` + topupFilter + `
		group by r.used_user_id`).Scan(&paying)
	for _, p := range paying {
		var used int64
		model.LOG_DB.Raw(`select count(*) from logs where type = 2 and user_id = ? and created_at >= ?`, p.UserId, p.FirstAt).Scan(&used)
		if used > 0 {
			resp.RetainedUsers++
		}
	}

	todayStart := time.Date(time.Now().Year(), time.Now().Month(), time.Now().Day(), 0, 0, 0, 0, time.Local).Unix()
	var today struct {
		Users    int64
		Requests int64
		Quota    int64
	}
	model.LOG_DB.Raw(`select count(distinct l.user_id) as users, count(*) as requests, coalesce(sum(l.quota),0) as quota from logs l inner join users u on u.id = l.user_id where l.type = 2 and l.created_at >= ? `+adminFilter, todayStart).Scan(&today)
	resp.TodayUsers = today.Users
	resp.TodayRequests = today.Requests
	resp.TodayQuota = today.Quota

	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}
