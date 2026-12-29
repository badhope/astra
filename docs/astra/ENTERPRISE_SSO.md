# 企业单点登录（SAML 2.0）接入指南

Astra 作为 SAML 2.0 Service Provider（SP），支持 Okta、Microsoft Entra ID（Azure AD）、Google Workspace、Keycloak、Authentik、JumpCloud、飞书、钉钉、企业微信（自建 SAML 应用）等标准 IdP。登录方式与现有 OIDC、GitHub、Discord、LinuxDO、Telegram、微信、Passkey 并行，不影响已有用户。

## 一、管理员配置

进入 **系统设置 → 认证 → OAuth 集成 → SAML SSO**。

### 1. 先准备 IdP 信息

| 字段 | 说明 |
| --- | --- |
| IdP Entity ID / Issuer | IdP 的唯一实体标识，必须与 SAML 断言中的 `<Issuer>` 完全一致 |
| IdP SSO URL | IdP 的 HTTP-Redirect 或 HTTP-POST 单点登录地址（以 `http://` 或 `https://` 开头） |
| IdP X.509 签名证书 | 粘贴 PEM 证书；支持一次粘贴多张 PEM（最多 5 张）做证书轮换；也支持纯 base64 DER；证书过期会被拒绝保存 |
| SP Entity ID（可选） | 留空时自动使用 `{站点地址}/api/oauth/saml/metadata`；填写时必须是有效 HTTP(S) 地址，且需与 IdP 中登记的 Audience 一致 |
| 登录按钮名称 | 登录页按钮前缀，留空显示「SAML SSO」 |
| 允许的邮箱域名（可选） | 逗号分隔，如 `corp.com, subsidiary.corp.com`，同时匹配子域；留空表示信任 IdP 返回的任意域名 |
| 邮箱 / 显示名 / 用户名属性 | 默认 `email` / `displayName` / `username`，同时兼容常见 claim URI 与 `urn:oid:*`；邮箱缺失时若 NameID 是邮箱格式会自动使用 NameID |
| 首次登录自动创建账号 | 开启后，未匹配到既有账号的已验证邮箱会自动创建普通用户；关闭后仅允许已存在或已绑定的账号登录 |

### 2. 在 IdP 中登记 SP

在 SAML 配置页可直接复制以下信息，或把元数据 URL 导入 IdP：

- **ACS URL（Assertion Consumer Service）**：`{站点地址}/api/oauth/saml/acs`，绑定方式 **HTTP-POST**
- **SP Entity ID / Audience**：`{站点地址}/api/oauth/saml/metadata`（或管理员自定义的 SP Entity ID）
- **SP Metadata**：`{站点地址}/api/oauth/saml/metadata`，包含 SP 实体、ACS 地址、SP 签名证书与 NameID 格式

IdP 侧要求：

- 对 **SAML Response 或 Assertion 签名**（至少一处签名；未签名或签名校验失败会被拒绝）
- `Destination` 如填写必须等于 ACS URL，`SubjectConfirmationData.Recipient` 必须等于 ACS URL
- `Conditions` 的 `NotBefore` / `NotOnOrAfter` 在有效期内，`AudienceRestriction` 包含 SP Entity ID
- `InResponseTo` 必须与本次 AuthnRequest 的 `ID` 一致（SP 发起登录，防 CSRF / 响应替换）
- NameID 使用稳定不变的值（推荐 persistent 或不可变邮箱），否则同一用户会被当作新身份

### 3. 保存并自检

1. 先保存 IdP 配置字段，再打开「启用 SAML SSO」开关；后端在启用时会校验完整配置（IdP Entity ID、SSO URL、证书等）。
2. 配置保存后点击「Check saved configuration」调用 `GET /api/option/saml/test`，确认后端能用当前配置生成已签名的 AuthnRequest。
3. 打开无痕窗口访问登录页，确认出现企业 SSO 登录按钮并完成一次登录。
4. 登录日志中的 `login_method` 为 `saml`，可在审计日志中与密码 / OIDC 登录区分。

## 二、账号关联与权限

- 已有用户按 **SAML NameID** 匹配（`users.saml_id`）；首次匹配成功后写入绑定。
- 若 NameID 未匹配，但已验证的 IdP 邮箱与站内既有账号相同，且该账号尚未绑定其它 SAML 身份，则自动绑定并登录；**不会覆盖既有用户名、显示名与角色**。
- 若该邮箱对应账号已绑定到另一个 SAML NameID，登录会被拒绝并提示冲突，需管理员在后台处理。
- 若邮箱对应多个站内账号，也会拒绝自动关联，避免误登。
- 自动创建的新用户默认为普通用户（角色 common）、启用状态、无密码；后续可正常设置密码 / 2FA / Passkey。
- 自动创建同时受站点「注册开关」与 SAML「自动创建」开关约束；关闭自动创建不影响既有用户登录。
- 管理员权限不会通过 SAML 自动授予，角色仍由站内管理员管理。
- 新用户创建使用事务；如果已绑定账号启用了 2FA / Passkey，会继续走站内二次验证流程。

## 三、安全设计

- SP 签名私钥（RSA-2048）首次使用时自动生成，使用 Token 级 AES-GCM 加密后存入 `options` 表（`astra.saml.sp.signing_key`），证书明文存入 `astra.saml.sp.signing_cert`；剩余有效期不足 30 天自动轮换。
- AuthnRequest 采用 HTTP-Redirect 绑定并签名（`SAMLRequest`、`RelayState`、`SigAlg`、`Signature`）。
- 登录前后使用一次性 `AuthFlow`：RelayState 有效期 10 分钟，只消费一次；IdP 回调校验通过后签发 2 分钟一次性登录票据，并通过 HttpOnly + SameSite=Lax Cookie 将票据绑定到当前浏览器，前端 `/oauth/saml` 回调校验 Cookie 后消费票据并建立会话，避免回调链接被转发导致登录 CSRF。
- 校验 `InResponseTo`、`Destination`、`Recipient`、`Issuer`、`StatusCode=Success`、`NotBefore/NotOnOrAfter`、`AudienceRestriction`、签名有效性；响应 ID 通过 `ClaimExternalAuthAssertion` 做重放保护。
- 所有错误只向用户显示通用描述，详细证书 / 签名错误只写入服务端日志；日志不记录完整 SAMLResponse。

## 四、常见问题

| 现象 | 排查方向 |
| --- | --- |
| IdP 提示 Audience 不匹配 | 检查 IdP 中 SP Entity ID 与 Astra 的「SP Entity ID」完全一致（含协议、域名、路径、末尾斜杠） |
| IdP 提示 ACS URL 不匹配 | 检查 IdP 的 ACS URL 是否精确等于 `{站点地址}/api/oauth/saml/acs`，绑定方式为 HTTP-POST；检查系统设置里的站点地址是否为公网 HTTPS 地址 |
| 登录后提示「响应格式无效」 | IdP 返回的是 HTTP-POST 表单；请检查是否误用了 IdP 的 IdP-initiated 链接，本 SP 仅接受 SP-initiated |
| 提示「断言已失效或受众不匹配」 | 服务器时间与 IdP 时间偏差过大，或 IdP 未设置 Audience 为 SP Entity ID |
| 提示「响应已被使用」 | 同一 SAMLResponse 被重复提交；请重新从登录页发起 |
| 提示「邮箱域名未获准」 | 检查「允许的邮箱域名」配置与 IdP 返回的邮箱属性 |
| 提示「账号已绑定其他企业 SSO 身份」 | 该邮箱用户已绑定另一个 NameID；由管理员确认后在数据库中处理该用户 `saml_id` 绑定 |
| 提示「配置不完整」 | 检查 IdP Entity ID、SSO URL、证书是否都已保存且证书未过期 |

## 五、管理员接口

- `GET /api/option/saml/test`：校验已保存配置，返回 `valid`、`sp_entity_id`、`acs_url`、`metadata_url` 或具体 `error`（需管理员权限）。
- `GET /api/oauth/saml/metadata`：公开 SP 元数据 XML（配置不完整时返回 503）。
- `GET /api/oauth/saml/login?redirect=/path`：发起登录并跳转 IdP。
- `POST /api/oauth/saml/acs`：IdP 回调地址。
- `GET /api/oauth/saml`：前端一次性票据兑换登录态。
