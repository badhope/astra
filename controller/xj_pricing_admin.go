package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// XJ 价格后台：模型倍率/补全倍率/按次价格/分组倍率的带预览编辑、备份与回滚。
// 仅根管理员可用；所有改动先写快照，再批量更新，失败自动还原。

type xjPricingSnapshot struct {
	ModelRatio      map[string]float64 `json:"modelRatio"`
	GroupRatio      map[string]float64 `json:"groupRatio"`
	CompletionRatio map[string]float64 `json:"completionRatio"`
	ModelPrice      map[string]float64 `json:"modelPrice"`
}

type xjPricingChange struct {
	Field string  `json:"field"`
	Key   string  `json:"key"`
	Old   float64 `json:"old"`
	New   float64 `json:"new"`
}

type xjPricingBackup struct {
	ID        string            `json:"id"`
	CreatedAt int64             `json:"createdAt"`
	Actor     string            `json:"actor"`
	Note      string            `json:"note"`
	Kind      string            `json:"kind"` // apply | rollback-before
	Changes   []xjPricingChange `json:"changes"`
	Snapshot  xjPricingSnapshot `json:"snapshot"`
}

type xjPricingBackupMeta struct {
	ID        string            `json:"id"`
	CreatedAt int64             `json:"createdAt"`
	Actor     string            `json:"actor"`
	Note      string            `json:"note"`
	Kind      string            `json:"kind"`
	Changes   []xjPricingChange `json:"changes"`
}

const xjPricingBackupDir = "/opt/xingji/state/pricing_backups"

var xjPricingMu sync.Mutex

func xjActor(c *gin.Context) string {
	name := strings.TrimSpace(c.GetString("username"))
	if name != "" {
		return name
	}
	if id := c.GetInt("id"); id > 0 {
		return fmt.Sprintf("user#%d", id)
	}
	return "admin"
}

func xjRequireRoot(c *gin.Context) bool {
	role := c.GetInt("role")
	if role < 100 { // common.RoleRootUser
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅超级管理员可修改价格"})
		return false
	}
	return true
}

func xjReadPricingSnapshot() (xjPricingSnapshot, error) {
	opts, err := model.AllOption()
	if err != nil {
		return xjPricingSnapshot{}, err
	}
	find := func(key string) string {
		for _, o := range opts {
			if o != nil && o.Key == key {
				return o.Value
			}
		}
		return ""
	}
	parse := func(key string) (map[string]float64, error) {
		raw := strings.TrimSpace(find(key))
		out := map[string]float64{}
		if raw == "" {
			return out, nil
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, fmt.Errorf("%s 解析失败: %w", key, err)
		}
		return out, nil
	}
	s := xjPricingSnapshot{}
	if s.ModelRatio, err = parse("ModelRatio"); err != nil {
		return s, err
	}
	if s.GroupRatio, err = parse("GroupRatio"); err != nil {
		return s, err
	}
	if s.CompletionRatio, err = parse("CompletionRatio"); err != nil {
		return s, err
	}
	if s.ModelPrice, err = parse("ModelPrice"); err != nil {
		return s, err
	}
	return s, nil
}

func xjClonePricing(s xjPricingSnapshot) xjPricingSnapshot {
	cloneMap := func(m map[string]float64) map[string]float64 {
		out := make(map[string]float64, len(m))
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	return xjPricingSnapshot{
		ModelRatio:      cloneMap(s.ModelRatio),
		GroupRatio:      cloneMap(s.GroupRatio),
		CompletionRatio: cloneMap(s.CompletionRatio),
		ModelPrice:      cloneMap(s.ModelPrice),
	}
}

func xjPricingFloatsEqual(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func xjWritePricingSnapshot(s xjPricingSnapshot) error {
	modelJSON, err := json.Marshal(s.ModelRatio)
	if err != nil {
		return err
	}
	completionJSON, err := json.Marshal(s.CompletionRatio)
	if err != nil {
		return err
	}
	priceJSON, err := json.Marshal(s.ModelPrice)
	if err != nil {
		return err
	}
	if len(s.ModelRatio) > 0 || len(s.CompletionRatio) > 0 || len(s.ModelPrice) > 0 {
		if err := model.UpdateModelPricingOptions(map[string]string{
			"ModelRatio":      string(modelJSON),
			"CompletionRatio": string(completionJSON),
			"ModelPrice":      string(priceJSON),
		}); err != nil {
			return err
		}
	}
	groupJSON, err := json.Marshal(s.GroupRatio)
	if err != nil {
		return err
	}
	if err := model.UpdateOption("GroupRatio", string(groupJSON)); err != nil {
		return fmt.Errorf("保存分组倍率失败: %w", err)
	}
	return nil
}

func xjSavePricingBackup(snapshot xjPricingSnapshot, actor, note, kind string, changes []xjPricingChange) (string, error) {
	if err := os.MkdirAll(xjPricingBackupDir, 0755); err != nil {
		return "", err
	}
	now := time.Now()
	id := strconv.FormatInt(now.UnixNano(), 10)
	b := xjPricingBackup{
		ID:        id,
		CreatedAt: now.Unix(),
		Actor:     actor,
		Note:      note,
		Kind:      kind,
		Changes:   changes,
		Snapshot:  snapshot,
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(xjPricingBackupDir, id+".json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		return "", err
	}
	xjPrunePricingBackups(50)
	return id, nil
}

func xjPrunePricingBackups(keep int) {
	entries, err := os.ReadDir(xjPricingBackupDir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool { return names[i] > names[j] }) // nano timestamp 文件名倒序
	for i := keep; i < len(names); i++ {
		_ = os.Remove(filepath.Join(xjPricingBackupDir, names[i]))
	}
}

func xjListPricingBackups() []xjPricingBackupMeta {
	entries, err := os.ReadDir(xjPricingBackupDir)
	if err != nil {
		return []xjPricingBackupMeta{}
	}
	list := make([]xjPricingBackupMeta, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(xjPricingBackupDir, e.Name()))
		if err != nil {
			continue
		}
		var b xjPricingBackup
		if err := json.Unmarshal(raw, &b); err != nil || b.ID == "" {
			continue
		}
		list = append(list, xjPricingBackupMeta{
			ID: b.ID, CreatedAt: b.CreatedAt, Actor: b.Actor, Note: b.Note, Kind: b.Kind, Changes: b.Changes,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt > list[j].CreatedAt
		}
		return list[i].ID > list[j].ID
	})
	if len(list) > 30 {
		list = list[:30]
	}
	return list
}

func xjPricingPayload(snapshot xjPricingSnapshot) gin.H {
	return gin.H{
		"modelRatio":      snapshot.ModelRatio,
		"groupRatio":      snapshot.GroupRatio,
		"completionRatio": snapshot.CompletionRatio,
		"modelPrice":      snapshot.ModelPrice,
		"stats": gin.H{
			"modelCount":      len(snapshot.ModelRatio),
			"groupCount":      len(snapshot.GroupRatio),
			"completionCount": len(snapshot.CompletionRatio),
			"priceCount":      len(snapshot.ModelPrice),
		},
		"backups": xjListPricingBackups(),
	}
}

func xjPricingDiff(a, b xjPricingSnapshot) []xjPricingChange {
	changes := []xjPricingChange{}
	diffMap := func(field string, oldMap, newMap map[string]float64) {
		keys := make([]string, 0, len(newMap))
		for k := range newMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			oldV, ok := oldMap[k]
			if !ok {
				continue
			}
			newV := newMap[k]
			if !xjPricingFloatsEqual(oldV, newV) {
				changes = append(changes, xjPricingChange{Field: field, Key: k, Old: oldV, New: newV})
			}
		}
	}
	diffMap("modelRatio", a.ModelRatio, b.ModelRatio)
	diffMap("groupRatio", a.GroupRatio, b.GroupRatio)
	diffMap("completionRatio", a.CompletionRatio, b.CompletionRatio)
	diffMap("modelPrice", a.ModelPrice, b.ModelPrice)
	return changes
}

// XjAdminGetPricing GET /api/xj/admin/pricing
func XjAdminGetPricing(c *gin.Context) {
	if !xjRequireRoot(c) {
		return
	}
	snapshot, err := xjReadPricingSnapshot()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjPricingPayload(snapshot)})
}

type xjPricingApplyRequest struct {
	Note            string             `json:"note"`
	ModelRatio      map[string]float64 `json:"modelRatio"`
	GroupRatio      map[string]float64 `json:"groupRatio"`
	CompletionRatio map[string]float64 `json:"completionRatio"`
	ModelPrice      map[string]float64 `json:"modelPrice"`
}

func xjValidatePricingPatch(name string, current map[string]float64, patch map[string]float64, maxVal float64) error {
	for k, v := range patch {
		if _, ok := current[k]; !ok {
			return fmt.Errorf("%s 中不存在「%s」", name, k)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return fmt.Errorf("%s「%s」的值必须是不小于 0 的数字", name, k)
		}
		if v > maxVal {
			return fmt.Errorf("%s「%s」的值过大（上限 %g），请检查是否填错", name, k, maxVal)
		}
	}
	return nil
}

func xjApplyPricingPatch(snapshot xjPricingSnapshot, req xjPricingApplyRequest) (xjPricingSnapshot, error) {
	next := xjClonePricing(snapshot)
	if err := xjValidatePricingPatch("模型倍率", snapshot.ModelRatio, req.ModelRatio, 100000); err != nil {
		return snapshot, err
	}
	if err := xjValidatePricingPatch("分组倍率", snapshot.GroupRatio, req.GroupRatio, 1000); err != nil {
		return snapshot, err
	}
	if err := xjValidatePricingPatch("补全倍率", snapshot.CompletionRatio, req.CompletionRatio, 100000); err != nil {
		return snapshot, err
	}
	if err := xjValidatePricingPatch("按次价格", snapshot.ModelPrice, req.ModelPrice, 100000); err != nil {
		return snapshot, err
	}
	for k, v := range req.ModelRatio {
		next.ModelRatio[k] = v
	}
	for k, v := range req.GroupRatio {
		next.GroupRatio[k] = v
	}
	for k, v := range req.CompletionRatio {
		next.CompletionRatio[k] = v
	}
	for k, v := range req.ModelPrice {
		next.ModelPrice[k] = v
	}
	if len(xjPricingDiff(snapshot, next)) == 0 {
		return snapshot, errors.New("没有实际修改")
	}
	return next, nil
}

// XjAdminApplyPricing POST /api/xj/admin/pricing/apply
func XjAdminApplyPricing(c *gin.Context) {
	if !xjRequireRoot(c) {
		return
	}
	var req xjPricingApplyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参数格式不正确"})
		return
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		note = "后台价格修改"
	}
	if len(note) > 120 {
		note = note[:120]
	}
	total := len(req.ModelRatio) + len(req.GroupRatio) + len(req.CompletionRatio) + len(req.ModelPrice)
	if total == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "没有提交任何修改"})
		return
	}
	if total > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "单次最多修改 500 项"})
		return
	}

	xjPricingMu.Lock()
	defer xjPricingMu.Unlock()

	current, err := xjReadPricingSnapshot()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	next, err := xjApplyPricingPatch(current, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	changes := xjPricingDiff(current, next)
	backupID, err := xjSavePricingBackup(current, xjActor(c), note, "apply", changes)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存备份失败，未做修改：" + err.Error()})
		return
	}
	if err := xjWritePricingSnapshot(next); err != nil {
		if restoreErr := xjWritePricingSnapshot(current); restoreErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存失败且自动还原失败，请立即回滚备份 " + backupID + "：" + err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存失败，已还原原价格：" + err.Error()})
		return
	}
	saved, err := xjReadPricingSnapshot()
	if err != nil {
		saved = next
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"backupId": backupID,
			"changes":  changes,
			"snapshot": xjPricingPayload(saved),
		},
	})
}

type xjPricingRollbackRequest struct {
	ID string `json:"id"`
}

func xjValidBackupID(id string) bool {
	if len(id) < 10 || len(id) > 24 {
		return false
	}
	for _, ch := range id {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// XjAdminRollbackPricing POST /api/xj/admin/pricing/rollback
func XjAdminRollbackPricing(c *gin.Context) {
	if !xjRequireRoot(c) {
		return
	}
	var req xjPricingRollbackRequest
	if err := c.ShouldBindJSON(&req); err != nil || !xjValidBackupID(req.ID) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "备份编号不正确"})
		return
	}
	xjPricingMu.Lock()
	defer xjPricingMu.Unlock()

	raw, err := os.ReadFile(filepath.Join(xjPricingBackupDir, req.ID+".json"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "找不到该价格备份"})
		return
	}
	var backup xjPricingBackup
	if err := json.Unmarshal(raw, &backup); err != nil || backup.ID != req.ID {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "备份文件损坏"})
		return
	}
	current, err := xjReadPricingSnapshot()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	// 回滚前也留一份当前价格，防止误回滚。
	if _, err := xjSavePricingBackup(current, xjActor(c), "回滚前自动备份（目标 "+req.ID+"）", "rollback-before", xjPricingDiff(current, backup.Snapshot)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存回滚前备份失败，未做修改：" + err.Error()})
		return
	}
	if err := xjWritePricingSnapshot(backup.Snapshot); err != nil {
		_ = xjWritePricingSnapshot(current)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "回滚失败，已还原当前价格：" + err.Error()})
		return
	}
	saved, err := xjReadPricingSnapshot()
	if err != nil {
		saved = backup.Snapshot
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"rolledBackTo": req.ID,
			"snapshot":     xjPricingPayload(saved),
		},
	})
}

// XjAdminListPricingBackups GET /api/xj/admin/pricing/backups
func XjAdminListPricingBackups(c *gin.Context) {
	if !xjRequireRoot(c) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjListPricingBackups()})
}
