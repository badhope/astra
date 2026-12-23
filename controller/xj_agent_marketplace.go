package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

type xjAgentMarketSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Content     string `json:"content"`
}

var xjAgentMarketSkills = []xjAgentMarketSkill{
	{
		ID: "code-review", Name: "code-review", Category: "quality",
		Description: "结构化代码审查：正确性、边界条件、安全、可维护性，并给出可执行的修改建议。",
		Content:     "# Code Review\n\n审查代码时按以下顺序输出：\n1. 阻断问题（正确性、安全、数据丢失）\n2. 重要问题（边界条件、并发、性能、兼容性）\n3. 可维护性建议\n每条问题给出文件与行号、原因、最小修复方案；没有问题也要明确说明已检查范围。不要泛泛而谈，不编造未读过的代码。",
	},
	{
		ID: "test-writer", Name: "test-writer", Category: "quality",
		Description: "为改动补充高价值单元测试，覆盖正常路径、边界条件与回归场景。",
		Content:     "# Test Writer\n\n先阅读现有测试风格与工具链，再为改动补充测试：\n1. 正常路径\n2. 边界与错误路径\n3. 能复现本次 bug 的回归用例\n遵循项目现有测试框架，不引入新依赖；测试必须可独立运行，不依赖外网与真实密钥。完成后运行测试并报告结果。",
	},
	{
		ID: "changelog-writer", Name: "changelog-writer", Category: "docs",
		Description: "根据提交与变更生成面向用户的更新日志，突出行为变化与升级注意事项。",
		Content:     "# Changelog Writer\n\n根据 git 历史或用户提供的变更生成更新日志：\n- 按「新增 / 修复 / 优化 / 升级注意」分组\n- 用用户能理解的语言描述行为变化，不堆砌内部实现细节\n- 破坏性变更与迁移步骤必须单独标出\n- 不编造不存在的提交或功能",
	},
	{
		ID: "security-audit", Name: "security-audit", Category: "security",
		Description: "检查常见安全风险：鉴权、越权、注入、SSRF、密钥泄露与权限边界。",
		Content:     "# Security Audit\n\n按以下清单审查代码与配置：\n1. 鉴权与越权（对象归属、角色权限）\n2. 注入（SQL/命令/模板/路径穿越）\n3. SSRF 与出站访问控制\n4. 密钥、令牌、日志脱敏\n5. 输入长度与资源限制\n输出风险等级、证据位置、影响与修复建议；不确定的结论标注需人工确认。",
	},
}

func xjAgentMarketplaceSkillByID(id string) *xjAgentMarketSkill {
	id = strings.TrimSpace(id)
	for i := range xjAgentMarketSkills {
		if xjAgentMarketSkills[i].ID == id {
			return &xjAgentMarketSkills[i]
		}
	}
	return nil
}

func xjAgentMarketplaceCatalog(userId int) gin.H {
	installed := map[string]bool{}
	if rows, err := model.ListXjAgentSkills(userId); err == nil {
		for _, row := range rows {
			if row != nil {
				installed[row.Name] = true
			}
		}
	}
	skillItems := make([]gin.H, 0, len(xjAgentMarketSkills))
	for _, sk := range xjAgentMarketSkills {
		skillItems = append(skillItems, gin.H{
			"id": sk.ID, "name": sk.Name, "description": sk.Description, "category": sk.Category,
			"installed": installed[sk.Name], "content_preview": sk.Content,
		})
	}
	workflows := []gin.H{
		{"id": "research_report", "name": "调研报告", "description": "researcher 只读调研 + 汇总成带引用的结论报告", "steps": 1},
		{"id": "implement_test", "name": "实现并测试", "description": "coder 实现改动，tester 补测试并验证", "steps": 2},
		{"id": "dual_review", "name": "双人审查", "description": "reviewer 从正确性与安全两个视角审查，再汇总阻断问题", "steps": 2},
	}
	connectors := []gin.H{
		{"id": "github", "name": "GitHub", "category": "代码托管", "kind": "git", "description": "公开仓库克隆、分支提交与 PR 引用；私有仓库需使用 MCP 或部署访问令牌。"},
		{"id": "gitlab", "name": "GitLab", "category": "代码托管", "kind": "git", "description": "公开项目浅克隆与分支/提交链接展示。"},
		{"id": "gitee", "name": "Gitee", "category": "代码托管", "kind": "git", "description": "公开仓库克隆与分支/提交链接展示。"},
		{"id": "gitcode", "name": "GitCode", "category": "代码托管", "kind": "git", "description": "公开仓库克隆与分支/提交链接展示。"},
		{"id": "feishu", "name": "飞书", "category": "协作与通知", "kind": "inbound+notify", "description": "入站机器人回调触发任务；任务事件/审批通知可推送到飞书 Webhook。"},
		{"id": "wecom", "name": "企业微信", "category": "协作与通知", "kind": "inbound+notify", "description": "群机器人回调触发任务与任务通知。"},
		{"id": "dingtalk", "name": "钉钉", "category": "协作与通知", "kind": "inbound+notify", "description": "机器人回调（可选加签）触发任务与通知。"},
		{"id": "mcp", "name": "MCP 工具连接器", "category": "扩展能力", "kind": "mcp", "description": "接入任意远程 MCP 服务（HTTP/SSE），工具自动发现并写入 Agent 工具清单。"},
		{"id": "browser", "name": "浏览器自动化", "category": "扩展能力", "kind": "builtin", "description": "通过浏览器 Worker 打开网页、截图与读取页面内容。"},
		{"id": "git-hook", "name": "Git Webhook 审查", "category": "自动化", "kind": "builtin", "description": "PR/MR 事件自动触发审查任务并回写检查结果。"},
	}
	return gin.H{
		"workflows": workflows, "connectors": connectors, "skills": skillItems,
		"limits": gin.H{"skill_max_count": xjAgentUserSkillMaxCount},
	}
}

// XjAgentMarketplaceCatalog 返回内置工作流、连接器目录与可安装技能。
func XjAgentMarketplaceCatalog(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentMarketplaceCatalog(userId)})
}

// XjAgentInstallMarketSkill 把内置技能安装到当前用户技能库（同名更新）。
func XjAgentInstallMarketSkill(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	sk := xjAgentMarketplaceSkillByID(c.Param("id"))
	if sk == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "技能不存在"})
		return
	}
	existing, err := model.GetXjAgentSkillByName(userId, sk.Name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取技能库失败"})
		return
	}
	if existing == nil {
		rows, _ := model.ListXjAgentSkills(userId)
		if len(rows) >= xjAgentUserSkillMaxCount {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能数量已达上限（20 个），请先删除不用的技能"})
			return
		}
	}
	saved, err := model.SaveXjAgentSkill(userId, sk.Name, sk.Description, sk.Content)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "安装技能失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "技能已安装", "data": xjAgentSkillItem(saved)})
}
