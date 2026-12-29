package controller

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func astraCommunityTestDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentSkill{}, &model.AstraAgentSkillFile{}, &model.AstraAgentCommunitySkill{}, &model.AstraAgentCommunitySkillInstall{}); err != nil {
		t.Fatal(err)
	}
}

func astraWithUserRole(userId, role int, fn func(*gin.Context)) func(*gin.Context) {
	return func(c *gin.Context) {
		c.Set("id", userId)
		if role > 0 {
			c.Set("role", role)
		}
		fn(c)
	}
}

func TestAstraAgentCommunitySkillPublishInstallAndUnpublish(t *testing.T) {
	astraCommunityTestDB(t)

	sk, err := model.SaveAstraAgentSkill(101, "合同审查", "逐条审查合同风险并输出修改建议", "第一步检查主体与付款条款；第二步标注风险等级。")
	if err != nil {
		t.Fatal(err)
	}
	if err := model.ReplaceAstraAgentSkillFiles(101, sk.Id, []*model.AstraAgentSkillFile{
		{Path: "references/checklist.md", Content: "# 审查清单\n- 付款条款\n- 违约条款"},
	}); err != nil {
		t.Fatal(err)
	}

	// 不能分享别人的技能
	code, _ := astraPerformJSON(t, http.MethodPost, "/marketplace/skills/publish", map[string]any{"skill_id": sk.Id, "category": "quality"}, astraPromptWithUser(102, AstraAgentPublishCommunitySkill), nil)
	if code != http.StatusNotFound {
		t.Fatalf("publish other's skill code=%d, want 404", code)
	}

	// 与内置技能冲突的名称禁止分享
	builtinName, _ := model.SaveAstraAgentSkill(101, "code-review", "x", "body")
	code, _ = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/publish", map[string]any{"skill_id": builtinName.Id, "category": "quality"}, astraPromptWithUser(101, AstraAgentPublishCommunitySkill), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("publish reserved name code=%d, want 400", code)
	}
	// 非法分类拒绝
	code, _ = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/publish", map[string]any{"skill_id": sk.Id, "category": "not-a-category"}, astraPromptWithUser(101, AstraAgentPublishCommunitySkill), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("publish invalid category code=%d, want 400", code)
	}

	code, out := astraPerformJSON(t, http.MethodPost, "/marketplace/skills/publish", map[string]any{"skill_id": sk.Id, "category": "quality"}, astraWithUserRole(101, 1, AstraAgentPublishCommunitySkill), nil)
	if code != http.StatusOK || out["success"] != true {
		t.Fatalf("publish code=%d out=%v", code, out)
	}
	data := out["data"].(map[string]any)
	shareID := int(data["share_id"].(float64))
	communityID := fmt.Sprintf("community-%d", shareID)
	if data["name"] != "合同审查" || data["author_name"] == "" || data["owned"] != true {
		t.Fatalf("publish data = %v", data)
	}

	// 市场目录能看到分享与行业模板
	cat := astraAgentMarketplaceCatalog(102)
	community := cat["community_skills"].([]gin.H)
	if len(community) != 1 || community[0]["id"] != communityID || community[0]["installed"] != false || community[0]["owned"] != false {
		t.Fatalf("catalog community = %v", community)
	}
	templates := cat["templates"].([]gin.H)
	if len(templates) < 8 {
		t.Fatalf("want >= 8 templates, got %d", len(templates))
	}
	for _, tpl := range templates {
		prompt, _ := tpl["prompt"].(string)
		if tpl["name"] == "" || tpl["problem"] == "" || tpl["requirements"] == "" || tpl["acceptance"] == "" || prompt == "" {
			t.Fatalf("template incomplete: %v", tpl)
		}
		if len([]rune(tpl["name"].(string))) > astraAgentSpecMaxTitle || len([]rune(tpl["requirements"].(string))) > astraAgentSpecMaxReq {
			t.Fatalf("template exceeds spec limits: %s", tpl["name"])
		}
	}

	// 102 安装社区技能，正文与参考文件都写入个人技能库
	code, out = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/"+communityID+"/install", map[string]any{}, astraPromptWithUser(102, AstraAgentInstallMarketSkill), gin.Params{{Key: "id", Value: communityID}})
	if code != http.StatusOK || out["success"] != true {
		t.Fatalf("install community code=%d out=%v", code, out)
	}
	installed, _ := model.GetAstraAgentSkillByName(102, "合同审查")
	if installed == nil || installed.Content != "第一步检查主体与付款条款；第二步标注风险等级。" {
		t.Fatalf("installed skill = %+v", installed)
	}
	files, _ := model.ListAstraAgentSkillFiles(installed.Id)
	if len(files) != 1 || files[0].Path != "references/checklist.md" {
		t.Fatalf("installed files = %+v", files)
	}
	// 重复安装不重复计数
	code, _ = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/"+communityID+"/install", map[string]any{}, astraPromptWithUser(102, AstraAgentInstallMarketSkill), gin.Params{{Key: "id", Value: communityID}})
	if code != http.StatusOK {
		t.Fatalf("repeat install code=%d", code)
	}
	share, _ := model.GetAstraAgentCommunitySkillById(shareID)
	if share == nil || share.InstallCount != 1 {
		t.Fatalf("install count after repeat = %+v", share)
	}
	// 另一个用户安装后计数增加
	code, _ = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/"+communityID+"/install", map[string]any{}, astraPromptWithUser(103, AstraAgentInstallMarketSkill), gin.Params{{Key: "id", Value: communityID}})
	if code != http.StatusOK {
		t.Fatalf("third user install code=%d", code)
	}
	share, _ = model.GetAstraAgentCommunitySkillById(shareID)
	if share.InstallCount != 2 {
		t.Fatalf("install count after second user = %d", share.InstallCount)
	}

	// 其他用户不能用同名分享，避免安装来源混淆
	other, err := model.SaveAstraAgentSkill(103, "合同审查", "另一个版本", "body")
	if err != nil {
		t.Fatal(err)
	}
	code, _ = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/publish", map[string]any{"skill_id": other.Id, "category": "quality"}, astraPromptWithUser(103, AstraAgentPublishCommunitySkill), nil)
	if code != http.StatusConflict {
		t.Fatalf("duplicate community name code=%d, want 409", code)
	}

	// 作者更新分享：内容更新且保留安装量
	if _, err := model.SaveAstraAgentSkill(101, "合同审查", "逐条审查合同风险并输出修改建议", "更新后的审查步骤。"); err != nil {
		t.Fatal(err)
	}
	code, out = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/publish", map[string]any{"skill_id": sk.Id, "category": "docs"}, astraWithUserRole(101, 1, AstraAgentPublishCommunitySkill), nil)
	if code != http.StatusOK {
		t.Fatalf("republish code=%d out=%v", code, out)
	}
	share, _ = model.GetAstraAgentCommunitySkillById(shareID)
	if share == nil || share.Content != "更新后的审查步骤。" || share.Category != "docs" || share.InstallCount != 2 {
		t.Fatalf("republished share = %+v", share)
	}

	// 非作者且非管理员不能取消分享
	code, _ = astraPerformJSON(t, http.MethodDelete, "/marketplace/community-skills/1", nil, astraPromptWithUser(103, AstraAgentUnpublishCommunitySkill), gin.Params{{Key: "id", Value: "1"}})
	if code != http.StatusForbidden {
		t.Fatalf("non-owner unpublish code=%d, want 403", code)
	}

	// 管理员可下架；下架后市场不展示且安装返回 404
	code, _ = astraPerformJSON(t, http.MethodDelete, "/marketplace/community-skills/1", nil, astraWithUserRole(999, 10, AstraAgentUnpublishCommunitySkill), gin.Params{{Key: "id", Value: "1"}})
	if code != http.StatusOK {
		t.Fatalf("admin unpublish code=%d", code)
	}
	if len(astraAgentMarketplaceCatalog(102)["community_skills"].([]gin.H)) != 0 {
		t.Fatal("unpublished community skill should disappear from catalog")
	}
	code, _ = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/"+communityID+"/install", map[string]any{}, astraPromptWithUser(104, AstraAgentInstallMarketSkill), gin.Params{{Key: "id", Value: communityID}})
	if code != http.StatusNotFound {
		t.Fatalf("install unpublished skill code=%d, want 404", code)
	}

	// 文件快照被篡改为越界路径时拒绝安装
	if err := model.SetAstraAgentCommunitySkillStatus(shareID, model.AstraAgentCommunitySkillStatusPublished); err != nil {
		t.Fatal(err)
	}
	if err := model.DB.Model(&model.AstraAgentCommunitySkill{}).Where("id = ?", shareID).Update("files_json", `[{"path":"../secret.md","content":"x"}]`).Error; err != nil {
		t.Fatal(err)
	}
	code, _ = astraPerformJSON(t, http.MethodPost, "/marketplace/skills/"+communityID+"/install", map[string]any{}, astraPromptWithUser(105, AstraAgentInstallMarketSkill), gin.Params{{Key: "id", Value: communityID}})
	if code != http.StatusBadRequest {
		t.Fatalf("install tampered files code=%d, want 400", code)
	}
}
