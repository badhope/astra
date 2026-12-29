package controller

import (
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentMarketplaceCatalogAndInstall(t *testing.T) {
	sk := astraAgentMarketplaceSkillByID("code-review")
	if sk == nil || sk.Name != "code-review" || len(sk.Content) == 0 {
		t.Fatalf("curated skill missing: %+v", sk)
	}
	if astraAgentMarketplaceSkillByID("not-exist") != nil {
		t.Fatal("unknown skill should be nil")
	}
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
	cat := astraAgentMarketplaceCatalog(7)
	if len(cat["workflows"].([]gin.H)) < 3 || len(cat["connectors"].([]gin.H)) < 8 || len(cat["skills"].([]gin.H)) != len(astraAgentMarketSkills) {
		t.Fatalf("catalog incomplete: %+v", cat)
	}
	if len(cat["templates"].([]gin.H)) != len(astraAgentMarketTemplates) || len(astraAgentMarketTemplates) < 8 {
		t.Fatalf("industry templates missing: %+v", cat["templates"])
	}
	if astraAgentMarketplaceTemplateByID("web-feature") == nil || astraAgentMarketplaceTemplateByID("not-exist") != nil {
		t.Fatal("template lookup by id failed")
	}
	if _, ok := cat["community_skills"].([]gin.H); !ok {
		t.Fatalf("community_skills should always be a list: %+v", cat)
	}
	if _, err := model.SaveAstraAgentSkill(7, sk.Name, sk.Description, sk.Content); err != nil {
		t.Fatal(err)
	}
	cat2 := astraAgentMarketplaceCatalog(7)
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
