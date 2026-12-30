# zitadel 分析（Wave 5）

Zitadel（zitadel/zitadel，AGPL-3.0，只读设计不复制代码）：云原生 OIDC/SAML IdP、组织/项目/角色、动作扩展、管理控制台。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| OAuth/OIDC/SAML/2FA 一体 | Astra 已支持对应协议与二步验证；按 AGPL 只读设计 | 已覆盖核心，不复制代码 |
| 组织/项目/角色模型 | Astra 有用户分组、令牌分组/权限与管理员角色；未做多租户 IdP 项目模型 | 记录 P2：非当前需求，不引外部 IdP |
| 动作扩展（hooks） | Astra requestplugin/agent hooks 已覆盖业务扩展 | 已覆盖（自研机制） |

## 结论

按 AGPL 只读设计；Astra 现有认证体系覆盖站点需求，不引入 Zitadel。
