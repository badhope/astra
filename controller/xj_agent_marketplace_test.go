package controller

import (
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestXjAgentMarketplaceCatalogAndInstall(t *testing.T) {
	sk := xjAgentMarketplaceSkillByID("code-review")
	if sk == nil || sk.Name != "code-review" || len(sk.Content) == 0 {
		t.Fatalf("curated skill missing: %+v", sk)
	}
	if xjAgentMarketplaceSkillByID("not-exist") != nil {
		t.Fatal("unknown skill should be nil")
	}
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.XjAgentSkill{}, &model.XjAgentSkillFile{}, &model.XjAgentCommunitySkill{}, &model.XjAgentCommunitySkillInstall{}); err != nil {
		t.Fatal(err)
	}
	cat := xjAgentMarketplaceCatalog(7)
	if len(cat["workflows"].([]gin.H)) < 3 || len(cat["connectors"].([]gin.H)) < 8 || len(cat["skills"].([]gin.H)) != len(xjAgentMarketSkills) {
		t.Fatalf("catalog incomplete: %+v", cat)
	}
	if len(cat["templates"].([]gin.H)) != len(xjAgentMarketTemplates) || len(xjAgentMarketTemplates) < 8 {
		t.Fatalf("industry templates missing: %+v", cat["templates"])
	}
	if xjAgentMarketplaceTemplateByID("web-feature") == nil || xjAgentMarketplaceTemplateByID("not-exist") != nil {
		t.Fatal("template lookup by id failed")
	}
	if _, ok := cat["community_skills"].([]gin.H); !ok {
		t.Fatalf("community_skills should always be a list: %+v", cat)
	}
	if _, err := model.SaveXjAgentSkill(7, sk.Name, sk.Description, sk.Content); err != nil {
		t.Fatal(err)
	}
	cat2 := xjAgentMarketplaceCatalog(7)
	installed := false
	for _, m := range cat2["skills"].([]gin.H) {
		if m["id"] == "code-review" && m["installed"] == true {
			installed = true
		}
	}
	if !installed {
		t.Fatal("installed skill should be marked installed")
	}
}
