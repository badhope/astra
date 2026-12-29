package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

type astraAgentMarketSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Content     string `json:"content"`
}

var astraAgentMarketSkills = []astraAgentMarketSkill{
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
	{
		ID: "data-audit", Name: "data-audit", Category: "data",
		Description: "对表格与指标做口径核验、异常检查与可追溯的数据分析结论。",
		Content:     "# Data Audit\n\n分析数据前先确认字段含义、统计口径与缺失值处理方式：\n1. 检查重复、缺失、异常值与单位不一致\n2. 区分事实、推断与不确定结论\n3. 关键数字给出计算过程或来源位置\n4. 不只给数字，给出可执行结论与下一步建议\n禁止编造数据，不用未经验证的假设补齐结论。",
	},
	{
		ID: "ops-runbook", Name: "ops-runbook", Category: "ops",
		Description: "把线上巡检、部署、回滚与故障处置整理成可执行、可复验的运维手册。",
		Content:     "# Ops Runbook\n\n输出运维方案时包含：\n1. 适用范围、前置检查与影响面\n2. 分步骤命令、预期输出与失败判断\n3. 回滚路径与备份位置\n4. 验证清单（服务状态、接口、日志、资源占用）\n5. 不执行未经确认的破坏性操作；涉及密钥时只写变量名，不输出真实值",
	},
}

type astraAgentMarketTemplate struct {
	ID           string
	Name         string
	Category     string
	Description  string
	Problem      string
	Requirements string
	Acceptance   string
	Steps        int
}

var astraAgentMarketTemplates = []astraAgentMarketTemplate{
	{
		ID: "web-feature", Name: "前端功能迭代", Category: "研发 / 前端", Steps: 4,
		Description:  "在现有页面与设计规范内实现新功能，补齐加载、空态、错误态、移动端适配与构建验证。",
		Problem:      "需要在现有前端项目中新增一个用户可见功能。先阅读路由、组件结构、样式体系与现有交互模式，沿用既有视觉与组件规范，避免另起一套风格。",
		Requirements: "1. 说明改动涉及的文件、现有实现位置与影响范围\n2. 按项目现有组件与样式体系实现，不引入不必要依赖\n3. 覆盖加载、空态、错误态与移动端布局\n4. 运行前端构建/类型检查，修复本次引入的问题\n5. 总结改动点与需要人工确认的交互细节",
		Acceptance:   "1. 功能可实际操作，刷新后状态正常\n2. 移动端与桌面端布局均可用，无明显遮挡或溢出\n3. 构建通过且无新增 console 报错\n4. 未破坏既有页面与样式",
	},
	{
		ID: "api-feature", Name: "后端接口开发", Category: "研发 / 后端", Steps: 5,
		Description:  "按现有分层、鉴权与错误处理规范实现接口，补齐校验、持久化、单元测试与兼容性检查。",
		Problem:      "需要新增或调整后端接口。先梳理路由、中间件、模型迁移、权限校验和现有调用方，明确接口契约与错误返回格式。",
		Requirements: "1. 列出接口路径、请求/响应字段、错误码与权限边界\n2. 校验输入长度、归属关系与非法参数，敏感错误脱敏\n3. 数据变更考虑向后兼容与迁移失败回滚\n4. 补充正常路径、越权、边界与错误路径测试\n5. 运行相关测试与构建，报告真实结果",
		Acceptance:   "1. 接口契约与权限校验符合预期，越权请求被拒绝\n2. 新增测试可独立运行并通过，既有测试不回归\n3. 数据库迁移或字段兼容方案明确且可回滚\n4. 构建通过，日志中无敏感信息泄露",
	},
	{
		ID: "bug-triage", Name: "问题定位与修复", Category: "研发 / 排障", Steps: 4,
		Description:  "先复现与定位根因，再做最小修复，补回归测试，避免只修表面现象。",
		Problem:      "线上或测试环境出现异常行为。提供复现步骤、预期结果、实际结果与相关日志，先定位根因与触发位置，不要直接猜改。",
		Requirements: "1. 尝试复现并记录失败证据，说明触发条件\n2. 追踪调用链，给出根因与影响范围\n3. 采用最小必要修复，避免顺带重构扩大风险\n4. 补一条能复现问题的回归测试\n5. 运行测试并验证原复现场景已恢复",
		Acceptance:   "1. 根因、触发位置与修复说明清晰可追溯\n2. 回归测试在修复前失败、修复后通过\n3. 相关测试与构建通过，无新增告警\n4. 修复未破坏相邻功能",
	},
	{
		ID: "security-review", Name: "安全审查与加固", Category: "安全 / 合规", Steps: 5,
		Description:  "围绕鉴权、越权、注入、SSRF、密钥泄露与滥用风险做证据化审查，并给出分级修复建议。",
		Problem:      "需要对指定模块、接口或配置做安全审查。先明确信任边界、数据流和权限模型，再按风险面逐项检查，不假设不存在的防护。",
		Requirements: "1. 覆盖鉴权、对象归属、角色越权、输入校验与注入\n2. 检查 SSRF、命令执行、路径穿越与文件上传边界\n3. 检查密钥、令牌、日志与错误信息是否泄露\n4. 检查限流、配额、并发与资源滥用风险\n5. 每项发现给出位置、证据、影响、等级与最小修复方案",
		Acceptance:   "1. 高风险问题均有可定位的证据与修复建议\n2. 已说明审查范围与未能验证的部分\n3. 不输出真实密钥或敏感数据\n4. 修复后补充对应回归测试或验证步骤",
	},
	{
		ID: "data-report", Name: "数据分析与结论", Category: "数据 / 分析", Steps: 4,
		Description:  "从数据口径核验开始，做清洗、统计、异动归因与可执行结论，不编造数据。",
		Problem:      "需要基于现有表格、日志或数据库数据回答业务问题。先确认字段含义、统计口径、时间范围与数据完整性，再开始计算。",
		Requirements: "1. 明确数据来源、字段定义、筛选与清洗规则\n2. 检查重复、缺失、异常值与单位不一致\n3. 给出总量、分布、趋势与关键异常，关键数字可复算\n4. 区分事实、推断与需进一步验证的假设\n5. 输出面向决策的结论与下一步动作",
		Acceptance:   "1. 口径与计算过程可复核，关键指标有来源\n2. 图表或表格能支撑主要结论\n3. 未用猜测填补缺失数据\n4. 结论包含明确建议与风险提示",
	},
	{
		ID: "docs-release", Name: "文档与发布说明", Category: "内容 / 文档", Steps: 3,
		Description:  "同步更新 README、使用文档与更新日志，确保行为变化、迁移步骤和注意事项完整准确。",
		Problem:      "本次改动影响了用户可见行为或部署方式，需要更新相关文档。先阅读现有文档结构与命名习惯，保持风格一致，不堆砌内部实现细节。",
		Requirements: "1. 找出受影响的 README、帮助文档与示例\n2. 更新操作步骤、配置项、截图或命令示例\n3. 更新日志按新增 / 修复 / 优化 / 升级注意分组\n4. 破坏性变更与迁移步骤单独标出\n5. 检查文档中的命令、路径与链接实际可访问",
		Acceptance:   "1. 文档描述与实际行为一致，无过期步骤\n2. 关键流程按文档可复现\n3. 升级注意事项完整\n4. 未编造不存在的功能或链接",
	},
	{
		ID: "ops-check", Name: "运维巡检与自动化", Category: "运维 / 自动化", Steps: 4,
		Description:  "对服务、进程、磁盘、证书、备份和日志做只读巡检，再给出可执行且可回滚的自动化方案。",
		Problem:      "需要检查服务器当前状态或把重复运维操作自动化。先确认目标环境、服务归属与授权边界，优先只读检查，不触碰其他项目资源。",
		Requirements: "1. 检查服务状态、端口、进程、资源、证书与备份最近结果\n2. 查看近端日志中的错误、重启与异常趋势\n3. 给出风险清单与优先级，区分正在发生的问题和潜在隐患\n4. 自动化脚本包含前置检查、幂等、失败退出与回滚说明\n5. 不输出密钥、令牌或密码",
		Acceptance:   "1. 巡检结果有具体命令输出或日志证据\n2. 操作范围明确，不影响其他服务\n3. 脚本可重复执行且有失败保护\n4. 验证步骤与回滚路径清晰",
	},
	{
		ID: "research-report", Name: "调研与核验报告", Category: "研究 / 写作", Steps: 4,
		Description:  "围绕主题检索资料、交叉核验来源、区分事实与观点，输出结构清晰、带出处的报告。",
		Problem:      "需要围绕一个主题形成调研结论。先明确问题边界与判断标准，优先使用一手资料和可访问来源，对相互冲突的信息单独说明。",
		Requirements: "1. 列出调研问题、范围与判断标准\n2. 检索并筛选可靠来源，记录发布时间与出处\n3. 交叉核验关键事实，区分事实、观点与推测\n4. 按主题归纳，而不是逐篇摘抄\n5. 给出结论、风险与仍待验证的问题",
		Acceptance:   "1. 关键结论可追溯到来源，不编造引用\n2. 冲突信息与不确定性有明确说明\n3. 结构清晰，能直接支持决策\n4. 未将旧信息当作当前事实",
	},
}

func astraAgentTemplatePrompt(t astraAgentMarketTemplate) string {
	return fmt.Sprintf("目标：%s\n\n背景与范围：\n%s\n\n执行要求：\n%s\n\n验收标准：\n%s\n\n请先阅读项目现状并给出简短计划，再逐步执行；修改后运行相关测试或构建，结束前逐条自检验收标准。",
		t.Name, t.Problem, t.Requirements, t.Acceptance)
}

func astraAgentMarketplaceSkillByID(id string) *astraAgentMarketSkill {
	id = strings.TrimSpace(id)
	for i := range astraAgentMarketSkills {
		if astraAgentMarketSkills[i].ID == id {
			return &astraAgentMarketSkills[i]
		}
	}
	return nil
}

func astraAgentMarketplaceTemplateByID(id string) *astraAgentMarketTemplate {
	id = strings.TrimSpace(id)
	for i := range astraAgentMarketTemplates {
		if astraAgentMarketTemplates[i].ID == id {
			return &astraAgentMarketTemplates[i]
		}
	}
	return nil
}

var astraAgentCommunityCategoryLabels = map[string]string{
	"general": "通用", "quality": "质量", "docs": "文档", "security": "安全",
	"data": "数据", "ops": "运维", "research": "调研", "frontend": "前端", "backend": "后端",
}

func astraAgentNormalizeCommunityCategory(raw string) string {
	cat := strings.ToLower(strings.TrimSpace(raw))
	if cat == "" {
		return "general"
	}
	if _, ok := astraAgentCommunityCategoryLabels[cat]; !ok {
		return ""
	}
	return cat
}

type astraAgentCommunitySkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func astraAgentCommunitySkillFilesJSON(files []*model.AstraAgentSkillFile) (string, error) {
	snapshot := make([]astraAgentCommunitySkillFile, 0, len(files))
	for _, f := range files {
		if f == nil {
			continue
		}
		snapshot = append(snapshot, astraAgentCommunitySkillFile{Path: f.Path, Content: f.Content})
	}
	if len(snapshot) == 0 {
		return "", nil
	}
	b, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func astraAgentParseCommunitySkillFiles(raw string) ([]*model.AstraAgentSkillFile, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	var snapshot []astraAgentCommunitySkillFile
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return nil, false
	}
	if len(snapshot) > astraAgentUserSkillMaxFiles {
		return nil, false
	}
	now := common.GetTimestamp()
	out := make([]*model.AstraAgentSkillFile, 0, len(snapshot))
	seen := map[string]bool{}
	total := 0
	for _, f := range snapshot {
		path, msg := astraAgentNormalizeSkillFilePath(f.Path)
		if msg != "" || seen[path] {
			return nil, false
		}
		content := strings.TrimSpace(f.Content)
		if content == "" || utf8.RuneCountInString(content) > astraAgentUserSkillMaxFileContent {
			return nil, false
		}
		seen[path] = true
		total += utf8.RuneCountInString(content)
		if total > astraAgentUserSkillMaxFilesTotal {
			return nil, false
		}
		out = append(out, &model.AstraAgentSkillFile{Path: path, Content: content, CreatedAt: now, UpdatedAt: now})
	}
	return out, true
}

func astraAgentCommunityAuthorName(c *gin.Context, userId int) string {
	if u, err := model.GetUserById(userId, false); err == nil && u != nil {
		if dn := strings.TrimSpace(u.DisplayName); dn != "" {
			return dn
		}
		if un := strings.TrimSpace(u.Username); un != "" {
			return un
		}
	}
	if un := strings.TrimSpace(c.GetString("username")); un != "" {
		return un
	}
	return "用户" + strconv.Itoa(userId)
}

func astraAgentCommunitySkillPreview(content string) string {
	r := []rune(strings.TrimSpace(content))
	if len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return string(r)
}

func astraAgentCommunitySkillItem(row *model.AstraAgentCommunitySkill, userId int, installed map[string]bool) gin.H {
	return gin.H{
		"id":              fmt.Sprintf("community-%d", row.Id),
		"share_id":        row.Id,
		"name":            row.Name,
		"description":     row.Description,
		"category":        row.Category,
		"category_label":  astraAgentCommunityCategoryLabels[row.Category],
		"author_name":     row.AuthorName,
		"source":          "community",
		"install_count":   row.InstallCount,
		"owned":           row.UserId == userId,
		"installed":       installed[row.Name],
		"content_preview": astraAgentCommunitySkillPreview(row.Content),
		"updated_at":      row.UpdatedAt,
	}
}

func astraAgentMarketplaceCatalog(userId int) gin.H {
	installed := map[string]bool{}
	if rows, err := model.ListAstraAgentSkills(userId); err == nil {
		for _, row := range rows {
			if row != nil {
				installed[row.Name] = true
			}
		}
	}
	skillItems := make([]gin.H, 0, len(astraAgentMarketSkills))
	for _, sk := range astraAgentMarketSkills {
		skillItems = append(skillItems, gin.H{
			"id": sk.ID, "name": sk.Name, "description": sk.Description, "category": sk.Category,
			"category_label": astraAgentCommunityCategoryLabels[sk.Category], "source": "builtin",
			"installed": installed[sk.Name], "content_preview": sk.Content,
		})
	}
	communityItems := make([]gin.H, 0)
	if rows, err := model.ListPublishedAstraAgentCommunitySkills(100); err == nil {
		for _, row := range rows {
			if row == nil || row.Status != model.AstraAgentCommunitySkillStatusPublished {
				continue
			}
			communityItems = append(communityItems, astraAgentCommunitySkillItem(row, userId, installed))
		}
	}
	templateItems := make([]gin.H, 0, len(astraAgentMarketTemplates))
	for _, t := range astraAgentMarketTemplates {
		templateItems = append(templateItems, gin.H{
			"id": t.ID, "name": t.Name, "category": t.Category, "description": t.Description,
			"problem": t.Problem, "requirements": t.Requirements, "acceptance": t.Acceptance,
			"prompt": astraAgentTemplatePrompt(t), "steps": t.Steps,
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
		"community_skills": communityItems, "templates": templateItems,
		"limits": gin.H{"skill_max_count": astraAgentUserSkillMaxCount},
	}
}

// AstraAgentMarketplaceCatalog 返回内置技能、社区分享技能、行业模板、工作流与连接器目录。
func AstraAgentMarketplaceCatalog(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentMarketplaceCatalog(userId)})
}

// AstraAgentPublishCommunitySkill 把当前用户的一条技能发布或更新到技能市场，附带参考文件快照。
func AstraAgentPublishCommunitySkill(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req struct {
		SkillId  int    `json:"skill_id"`
		Category string `json:"category"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if req.SkillId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请选择要分享的技能"})
		return
	}
	sk, err := model.GetAstraAgentSkillById(req.SkillId, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取技能失败"})
		return
	}
	if sk == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "技能不存在或不属于当前用户"})
		return
	}
	name := strings.TrimSpace(sk.Name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能名称需为 1–60 个字符"})
		return
	}
	if astraAgentMarketplaceSkillByID(name) != nil || strings.HasPrefix(strings.ToLower(name), "community-") {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能名称与市场预留名称冲突，请改名后再分享"})
		return
	}
	desc := strings.TrimSpace(sk.Description)
	if utf8.RuneCountInString(desc) > 300 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能说明最多 300 个字符，请精简后再分享"})
		return
	}
	content := strings.TrimSpace(sk.Content)
	if content == "" || utf8.RuneCountInString(content) > astraAgentUserSkillMaxContent {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能正文不能为空，且最多 12000 个字符"})
		return
	}
	category := astraAgentNormalizeCommunityCategory(req.Category)
	if category == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能分类无效"})
		return
	}
	files, err := model.ListAstraAgentSkillFiles(sk.Id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取技能参考文件失败"})
		return
	}
	filesJSON, err := astraAgentCommunitySkillFilesJSON(files)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "整理技能参考文件失败"})
		return
	}
	saved, err := model.SaveAstraAgentCommunitySkill(userId, astraAgentCommunityAuthorName(c, userId), name, desc, category, content, filesJSON)
	if err != nil {
		if errors.Is(err, model.ErrAstraAgentCommunitySkillNameTaken) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该技能名称已被其他用户分享，请修改技能名称后重试"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "分享技能失败"})
		return
	}
	installed := map[string]bool{name: true}
	c.JSON(http.StatusOK, gin.H{
		"success": true, "message": "已分享到技能市场",
		"data": astraAgentCommunitySkillItem(saved, userId, installed),
	})
}

// AstraAgentUnpublishCommunitySkill 取消分享；作者本人或管理员可操作，仅下架不删除他人已安装副本。
func AstraAgentUnpublishCommunitySkill(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "分享编号无效"})
		return
	}
	row, err := model.GetAstraAgentCommunitySkillById(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取分享技能失败"})
		return
	}
	if row == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "分享技能不存在"})
		return
	}
	if row.UserId != userId && c.GetInt("role") < 10 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只能取消自己分享的技能"})
		return
	}
	if err := model.SetAstraAgentCommunitySkillStatus(row.Id, model.AstraAgentCommunitySkillStatusHidden); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "取消分享失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "已取消分享"})
}

// AstraAgentInstallMarketSkill 安装内置技能或社区分享技能到当前用户技能库（同名更新）。
func AstraAgentInstallMarketSkill(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if strings.HasPrefix(id, "community-") {
		astraAgentInstallCommunitySkill(c, userId, strings.TrimPrefix(id, "community-"))
		return
	}
	sk := astraAgentMarketplaceSkillByID(id)
	if sk == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "技能不存在"})
		return
	}
	existing, err := model.GetAstraAgentSkillByName(userId, sk.Name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取技能库失败"})
		return
	}
	if existing == nil {
		rows, _ := model.ListAstraAgentSkills(userId)
		if len(rows) >= astraAgentUserSkillMaxCount {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能数量已达上限（20 个），请先删除不用的技能"})
			return
		}
	}
	saved, err := model.SaveAstraAgentSkill(userId, sk.Name, sk.Description, sk.Content)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "安装技能失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "技能已安装", "data": astraAgentSkillItem(saved)})
}

func astraAgentInstallCommunitySkill(c *gin.Context, userId int, rawId string) {
	shareId, err := strconv.Atoi(rawId)
	if err != nil || shareId <= 0 {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "社区技能不存在"})
		return
	}
	row, err := model.GetAstraAgentCommunitySkillById(shareId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取社区技能失败"})
		return
	}
	if row == nil || row.Status != model.AstraAgentCommunitySkillStatusPublished {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "社区技能不存在或已下架"})
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(row.Content)) > astraAgentUserSkillMaxContent {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "分享技能内容超过安装上限"})
		return
	}
	files, ok := astraAgentParseCommunitySkillFiles(row.FilesJson)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "分享技能参考文件无效，无法安装"})
		return
	}
	existing, err := model.GetAstraAgentSkillByName(userId, row.Name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取技能库失败"})
		return
	}
	if existing == nil {
		rows, _ := model.ListAstraAgentSkills(userId)
		if len(rows) >= astraAgentUserSkillMaxCount {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能数量已达上限（20 个），请先删除不用的技能"})
			return
		}
	}
	saved, err := model.SaveAstraAgentSkill(userId, row.Name, row.Description, row.Content)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "安装技能失败"})
		return
	}
	if err := model.ReplaceAstraAgentSkillFiles(userId, saved.Id, files); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "写入技能参考文件失败"})
		return
	}
	// 安装量统计失败不影响用户拿到技能，仅忽略这里的幂等记录错误。
	_, _ = model.RecordAstraAgentCommunitySkillInstall(row.Id, userId)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "社区技能已安装", "data": astraAgentSkillItem(saved)})
}
