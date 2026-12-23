package controller

import (
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/model"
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
	if err := db.AutoMigrate(&model.XjAgentSkill{}, &model.XjAgentSkillFile{}); err != nil {
		t.Fatal(err)
	}
	cat := xjAgentMarketplaceCatalog(7)
	if len(cat["workflows"].([]gin.H)) < 3 || len(cat["connectors"].([]gin.H)) < 8 || len(cat["skills"].([]gin.H)) != len(xjAgentMarketSkills) {
		t.Fatalf("catalog incomplete: %+v", cat)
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
