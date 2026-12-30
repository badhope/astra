# casdoor 分析（Wave 5）

Casdoor（casdoor/casdoor，Apache-2.0，Go + React）：OAuth2/OIDC/SAML/CAS 一体化认证平台，管理后台、账号合并/解绑、2FA/Passkey、多租户应用。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| OAuth/OIDC/SAML 一体设计 | Astra 已有 OAuth/OIDC/SAML 与 Passkey/2FA（设置中心安全页、controller/oauth/saml/passkey 相关） | 已覆盖主要协议 |
| 管理后台 | Astra `web/src/features/admin-console` + 用户/权限/策略管理 | 已覆盖 |
| 账号合并/解绑 | Astra 设置中心 `/bindings` 账号绑定/解绑页 | 已覆盖 |
| 独立 IdP/多租户产品化 | Astra 面向自身站点账号体系 | 不采纳：不替换为外部 IdP 服务 |

## 结论

核心认证协议、2FA/Passkey、绑定解绑与管理后台 Astra 已实现；不引入 Casdoor 服务。
