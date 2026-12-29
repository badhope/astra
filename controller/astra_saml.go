package controller

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/russellhaering/gosaml2"
	dsig "github.com/russellhaering/goxmldsig"
	"gorm.io/gorm"
)

const (
	samlProviderName     = "saml"
	samlRelayFlowTTL     = 10 * time.Minute
	samlTicketFlowTTL    = 2 * time.Minute
	samlMaxResponseBytes = 2 << 20
	samlAssertionTTL     = 24 * time.Hour
)

type samlRelayPayload struct {
	Redirect  string `json:"redirect"`
	RequestID string `json:"request_id"`
}

type samlTicketPayload struct {
	UserId      int    `json:"user_id"`
	Redirect    string `json:"redirect,omitempty"`
	BrowserHash string `json:"browser_hash"`
}

const samlTicketCookieName = "astra_saml_ticket"

func samlNonce() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func samlHashNonce(nonce string) string {
	sum := sha256.Sum256([]byte(nonce))
	return hex.EncodeToString(sum[:])
}

func samlSafeRedirect(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return "/"
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\r\n\t\\") {
		return "/"
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" {
		return "/"
	}
	return raw
}

func samlBuildServiceProvider(cfg *system_setting.SAMLSettings) (*saml2.SAMLServiceProvider, error) {
	if cfg == nil {
		return nil, errors.New("SAML 配置为空")
	}
	idpCerts, err := system_setting.ParseSAMLIdPCertificates(cfg.IdPCertificate)
	if err != nil {
		return nil, err
	}
	spKey, spCert, err := model.GetOrCreateSAMLSPSigningKey()
	if err != nil {
		return nil, err
	}
	serverAddress := system_setting.ServerAddress
	sp := &saml2.SAMLServiceProvider{
		IdentityProviderSSOURL:      strings.TrimSpace(cfg.IdPSSOURL),
		IdentityProviderIssuer:      strings.TrimSpace(cfg.IdPEntityID),
		AssertionConsumerServiceURL: cfg.EffectiveACSURL(serverAddress),
		ServiceProviderIssuer:       cfg.EffectiveSPEntityID(serverAddress),
		AudienceURI:                 cfg.EffectiveSPEntityID(serverAddress),
		SignAuthnRequests:           true,
		IDPCertificateStore:         &dsig.MemoryX509CertificateStore{Roots: idpCerts},
		AllowMissingAttributes:      true,
	}
	sp.SetSPKeyStore(&saml2.KeyStore{Signer: spKey, Cert: spCert})
	return sp, nil
}

// AstraSAMLLogin 发起 SAML 2.0 SP-initiated 登录：生成签名 AuthnRequest 并跳转 IdP。
func AstraSAMLLogin(c *gin.Context) {
	cfg := system_setting.GetSAMLSettings()
	if !cfg.Enabled {
		samlRedirectError(c, "企业单点登录未启用")
		return
	}
	if err := cfg.ValidateConfiguration(); err != nil {
		common.SysError(common.LogText("[SAML] login configuration invalid: %s", err.Error()))
		samlRedirectError(c, "企业单点登录配置不完整，请联系管理员")
		return
	}
	sp, err := samlBuildServiceProvider(cfg)
	if err != nil {
		common.SysError(common.LogText("[SAML] build service provider failed: %s", err.Error()))
		samlRedirectError(c, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	doc, err := sp.BuildAuthRequestDocument()
	if err != nil || doc == nil || doc.Root() == nil {
		common.SysError(common.LogText("[SAML] build authn request failed: %v", err))
		samlRedirectError(c, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	requestID := strings.TrimSpace(doc.Root().SelectAttrValue("ID", ""))
	if requestID == "" {
		common.SysError(common.LogText("[SAML] authn request missing ID"))
		samlRedirectError(c, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	payload, err := common.Marshal(samlRelayPayload{
		Redirect:  samlSafeRedirect(c.Query("redirect")),
		RequestID: requestID,
	})
	if err != nil {
		samlRedirectError(c, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	state, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose:   model.AuthFlowPurposeOAuth,
		Provider:  samlProviderName,
		Intent:    model.AuthFlowIntentLogin,
		Payload:   string(payload),
		ExpiresAt: time.Now().Add(samlRelayFlowTTL),
	})
	if err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	authURL, err := sp.BuildAuthURLRedirect(state, doc)
	if err != nil {
		common.SysError(common.LogText("[SAML] build auth url failed: %v", err))
		samlRedirectError(c, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	setAuthNoStore(c)
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, authURL)
}

func samlRedirectError(c *gin.Context, message string) {
	setAuthNoStore(c)
	c.Redirect(http.StatusFound, "/oauth/saml?error="+url.QueryEscape(message))
}

func samlRedirectCallbackError(c *gin.Context, relayState, message string) {
	target := "/oauth/saml?error=" + url.QueryEscape(message)
	if relayState != "" {
		target += "&state=" + url.QueryEscape(relayState)
	}
	c.Redirect(http.StatusFound, target)
}

// AstraSAMLMetadata 输出现行 SP 元数据 XML，供 IdP 管理员导入。
func AstraSAMLMetadata(c *gin.Context) {
	cfg := system_setting.GetSAMLSettings()
	if err := cfg.ValidateConfiguration(); err != nil {
		writeAccountStatusError(c, http.StatusServiceUnavailable, "SAML is not configured")
		return
	}
	sp, err := samlBuildServiceProvider(cfg)
	if err != nil {
		common.SysError(common.LogText("[SAML] metadata build failed: %s", err.Error()))
		writeAccountStatusError(c, http.StatusInternalServerError, "Unable to build SAML metadata")
		return
	}
	desc, err := sp.Metadata()
	if err != nil {
		common.SysError(common.LogText("[SAML] metadata marshal failed: %s", err.Error()))
		writeAccountStatusError(c, http.StatusInternalServerError, "Unable to build SAML metadata")
		return
	}
	if desc.SPSSODescriptor != nil && len(desc.SPSSODescriptor.NameIDFormats) == 0 {
		desc.SPSSODescriptor.NameIDFormats = []string{
			"urn:oasis:names:tc:SAML:2.0:nameid-format:persistent",
			"urn:oasis:names:tc:SAML:2.0:nameid-format:emailAddress",
			"urn:oasis:names:tc:SAML:2.0:nameid-format:transient",
			"urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified",
		}
	}
	body, err := xml.MarshalIndent(desc, "", "  ")
	if err != nil {
		writeAccountStatusError(c, http.StatusInternalServerError, "Unable to build SAML metadata")
		return
	}
	c.Header("Content-Type", "application/samlmetadata+xml; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.String(http.StatusOK, "%s%s\n", xml.Header, string(body))
}

// AstraSAMLAcs 处理 IdP POST 回来的 SAML Response：
// 校验签名、受众、有效期、Recipient、InResponseTo 与防重放后，签发一次性登录票据并跳回前端回调路由。
func AstraSAMLAcs(c *gin.Context) {
	setAuthNoStore(c)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, samlMaxResponseBytes)
	if err := c.Request.ParseForm(); err != nil {
		samlRedirectCallbackError(c, "", "SAML 响应格式无效")
		return
	}
	relayState := strings.TrimSpace(c.PostForm("RelayState"))
	encodedResponse := strings.TrimSpace(c.PostForm("SAMLResponse"))
	cfg := system_setting.GetSAMLSettings()
	if !cfg.Enabled {
		samlRedirectCallbackError(c, relayState, "企业单点登录未启用")
		return
	}
	if encodedResponse == "" || relayState == "" {
		samlRedirectCallbackError(c, relayState, "SAML 响应或状态参数缺失")
		return
	}
	if err := cfg.ValidateConfiguration(); err != nil {
		common.SysError(common.LogText("[SAML] ACS configuration invalid: %s", err.Error()))
		samlRedirectCallbackError(c, relayState, "企业单点登录配置不完整，请联系管理员")
		return
	}

	pendingFlow, err := model.GetAuthFlow(relayState, model.AuthFlowMatch{
		Purpose:  model.AuthFlowPurposeOAuth,
		Provider: samlProviderName,
		Intent:   model.AuthFlowIntentLogin,
	})
	if err != nil {
		samlRedirectCallbackError(c, relayState, "登录会话已过期，请重新发起登录")
		return
	}
	var relay samlRelayPayload
	if err := common.UnmarshalJsonStr(pendingFlow.Payload, &relay); err != nil || strings.TrimSpace(relay.RequestID) == "" {
		samlRedirectCallbackError(c, relayState, "登录会话无效，请重新发起登录")
		return
	}

	unverified, err := saml2.DecodeUnverifiedBaseResponse(encodedResponse)
	if err != nil || unverified == nil {
		samlRedirectCallbackError(c, relayState, "SAML 响应格式无效")
		return
	}
	if unverified.InResponseTo == "" ||
		subtle.ConstantTimeCompare([]byte(unverified.InResponseTo), []byte(relay.RequestID)) != 1 {
		samlRedirectCallbackError(c, relayState, "SAML 响应的请求标识不匹配，请重新发起登录")
		return
	}
	if unverified.Destination != "" && unverified.Destination != cfg.EffectiveACSURL(system_setting.ServerAddress) {
		samlRedirectCallbackError(c, relayState, "SAML 响应目标地址不匹配")
		return
	}

	sp, err := samlBuildServiceProvider(cfg)
	if err != nil {
		common.SysError(common.LogText("[SAML] build service provider failed: %s", err.Error()))
		samlRedirectCallbackError(c, relayState, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	info, err := sp.RetrieveAssertionInfo(encodedResponse)
	if err != nil {
		common.SysError(common.LogText("[SAML] assertion verification failed: %s", err.Error()))
		samlRedirectCallbackError(c, relayState, "企业单点登录校验失败，请重试或联系管理员")
		return
	}
	if info == nil {
		samlRedirectCallbackError(c, relayState, "企业单点登录校验失败，请重试或联系管理员")
		return
	}
	if info.WarningInfo != nil && (info.WarningInfo.InvalidTime || info.WarningInfo.NotInAudience) {
		common.SysError(common.LogText("[SAML] assertion warning invalid_time=%v not_in_audience=%v",
			info.WarningInfo.InvalidTime, info.WarningInfo.NotInAudience))
		samlRedirectCallbackError(c, relayState, "企业单点登录断言已失效或受众不匹配，请重新登录")
		return
	}
	signatureValidated := info.ResponseSignatureValidated
	if !signatureValidated {
		for _, assertion := range info.Assertions {
			if assertion.SignatureValidated {
				signatureValidated = true
				break
			}
		}
	}
	if !signatureValidated {
		samlRedirectCallbackError(c, relayState, "企业单点登录断言未通过签名校验")
		return
	}
	if unverified.ID == "" {
		samlRedirectCallbackError(c, relayState, "SAML 响应缺少唯一标识")
		return
	}
	if err := model.ClaimExternalAuthAssertion(model.AuthFlowPurposeSAMLAssertion, unverified.ID, time.Now().Add(samlAssertionTTL)); err != nil {
		if errors.Is(err, model.ErrAuthFlowConsumed) {
			samlRedirectCallbackError(c, relayState, "SAML 响应已被使用，请重新发起登录")
			return
		}
		writeSecurityOperationError(c, err)
		return
	}

	nameID := strings.TrimSpace(info.NameID)
	if nameID == "" || len(nameID) > 255 {
		samlRedirectCallbackError(c, relayState, "企业 SSO 未返回有效的用户标识")
		return
	}
	emailRaw := samlAttributeValue(info.Values, cfg.AttributeEmail,
		"email", "mail", "Email", "EmailAddress",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress",
		"urn:oid:0.9.2342.19200300.100.1.3",
		"urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
	)
	if emailRaw == "" && strings.Contains(nameID, "@") {
		emailRaw = nameID
	}
	email, err := samlNormalizeEmail(emailRaw)
	if err != nil {
		samlRedirectCallbackError(c, relayState, "企业 SSO 返回的邮箱地址无效，请联系管理员检查属性映射")
		return
	}
	if !samlEmailDomainAllowed(email, cfg.AllowedDomains()) {
		samlRedirectCallbackError(c, relayState, "该邮箱域名未获准通过企业单点登录访问")
		return
	}
	// 消费本次登录状态，后续即使失败也必须重新发起。
	if _, err := model.ConsumeAuthFlow(relayState, model.AuthFlowMatch{
		Purpose:  model.AuthFlowPurposeOAuth,
		Provider: samlProviderName,
		Intent:   model.AuthFlowIntentLogin,
	}); err != nil {
		samlRedirectCallbackError(c, relayState, "登录会话已过期，请重新发起登录")
		return
	}

	displayName := samlAttributeValue(info.Values, cfg.AttributeDisplayName,
		"displayName", "display_name", "DisplayName", "name", "Name", "cn",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name",
		"urn:oid:2.16.840.1.113730.3.1.241",
	)
	username := samlAttributeValue(info.Values, cfg.AttributeUsername,
		"username", "userName", "preferred_username", "uid", "sAMAccountName", "nickname",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name",
		"urn:oid:0.9.2342.19200300.100.1.1",
	)
	user, err := samlResolveUser(nameID, email, displayName, username, cfg)
	if err != nil {
		samlRedirectCallbackError(c, relayState, err.Error())
		return
	}
	if user.Status != common.UserStatusEnabled {
		samlRedirectCallbackError(c, relayState, "该账号已被禁用，请联系管理员")
		return
	}

	nonce, err := samlNonce()
	if err != nil {
		samlRedirectCallbackError(c, relayState, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	ticketPayload, err := common.Marshal(samlTicketPayload{
		UserId:      user.Id,
		Redirect:    relay.Redirect,
		BrowserHash: samlHashNonce(nonce),
	})
	if err != nil {
		samlRedirectCallbackError(c, relayState, "企业单点登录暂时不可用，请稍后重试")
		return
	}
	ticket, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose:   model.AuthFlowPurposeOAuth,
		Provider:  samlProviderName,
		Intent:    model.AuthFlowIntentLogin,
		UserId:    user.Id,
		Payload:   string(ticketPayload),
		ExpiresAt: time.Now().Add(samlTicketFlowTTL),
	})
	if err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	// 把一次性票据绑定到当前浏览器：登录回调必须带上这个 HttpOnly Cookie，
	// 防止攻击者把自己登录得到的回调链接发给他人完成登录 CSRF。
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     samlTicketCookieName,
		Value:    nonce,
		Path:     "/api/oauth/saml",
		MaxAge:   int(samlTicketFlowTTL.Seconds()),
		HttpOnly: true,
		Secure:   common.SessionCookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	target := "/oauth/saml?code=" + url.QueryEscape(ticket)
	if relay.Redirect != "" && relay.Redirect != "/" {
		target += "&redirect=" + url.QueryEscape(relay.Redirect)
	}
	if relayState != "" {
		target += "&state=" + url.QueryEscape(relayState)
	}
	c.Redirect(http.StatusFound, target)
}

// AstraSAMLCallback 由前端 /oauth/saml 页面调用：消费一次性票据并建立登录会话。
func AstraSAMLCallback(c *gin.Context) {
	setAuthNoStore(c)
	c.Header("Cache-Control", "no-store")
	if errParam := strings.TrimSpace(c.Query("error")); errParam != "" {
		if len(errParam) > 300 {
			errParam = errParam[:300]
		}
		c.JSON(http.StatusOK, gin.H{"success": false, "message": errParam})
		return
	}
	ticket := strings.TrimSpace(c.Query("code"))
	if ticket == "" {
		writeAccountStatusError(c, http.StatusBadRequest, "Missing SAML login ticket")
		return
	}
	cfg := system_setting.GetSAMLSettings()
	if !cfg.Enabled {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "企业单点登录未启用"})
		return
	}
	pending, err := model.GetAuthFlow(ticket, model.AuthFlowMatch{
		Purpose:  model.AuthFlowPurposeOAuth,
		Provider: samlProviderName,
		Intent:   model.AuthFlowIntentLogin,
	})
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "登录票据无效或已过期，请重新登录"})
		return
	}
	var payload samlTicketPayload
	if err := common.UnmarshalJsonStr(pending.Payload, &payload); err != nil || payload.UserId <= 0 || payload.BrowserHash == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "登录票据无效，请重新登录"})
		return
	}
	browserNonce, cookieErr := c.Cookie(samlTicketCookieName)
	if cookieErr != nil || browserNonce == "" ||
		subtle.ConstantTimeCompare([]byte(samlHashNonce(browserNonce)), []byte(payload.BrowserHash)) != 1 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "登录票据与当前浏览器不匹配，请在本浏览器重新发起登录"})
		return
	}
	_, err = model.ConsumeAuthFlow(ticket, model.AuthFlowMatch{
		Purpose:  model.AuthFlowPurposeOAuth,
		Provider: samlProviderName,
		Intent:   model.AuthFlowIntentLogin,
	})
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "登录票据无效或已过期，请重新登录"})
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     samlTicketCookieName,
		Value:    "",
		Path:     "/api/oauth/saml",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   common.SessionCookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	user, err := model.GetUserById(payload.UserId, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "账号不存在或已被删除"})
		return
	}
	if user.Status != common.UserStatusEnabled {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "该账号已被禁用，请联系管理员"})
		return
	}
	c.Set("login_method", samlProviderName)
	setupLogin(user, nil, c)
}

func samlAttributeValue(values saml2.Values, configured string, fallbacks ...string) string {
	if len(values) == 0 {
		return ""
	}
	want := make(map[string]bool)
	add := func(k string) {
		k = strings.TrimSpace(k)
		if k != "" {
			want[strings.ToLower(k)] = true
		}
	}
	add(configured)
	for _, k := range fallbacks {
		add(k)
	}
	for _, key := range []string{configured} {
		if strings.TrimSpace(key) != "" {
			if attr, ok := values[key]; ok && len(attr.Values) > 0 {
				if v := strings.TrimSpace(attr.Values[0].Value); v != "" {
					return v
				}
			}
		}
	}
	for _, attr := range values {
		if !want[strings.ToLower(strings.TrimSpace(attr.Name))] && !want[strings.ToLower(strings.TrimSpace(attr.FriendlyName))] {
			continue
		}
		for _, v := range attr.Values {
			if strings.TrimSpace(v.Value) != "" {
				return strings.TrimSpace(v.Value)
			}
		}
	}
	return ""
}

func samlNormalizeEmail(raw string) (string, error) {
	email := model.NormalizeEmail(raw)
	if email == "" || len(email) > 50 {
		return "", errors.New("invalid email")
	}
	if common.Validate.Var(email, "required,email") != nil {
		return "", errors.New("invalid email")
	}
	parts := strings.Split(email, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", errors.New("invalid email")
	}
	return email, nil
}

func samlEmailDomainAllowed(email string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	parts := strings.SplitN(strings.ToLower(email), "@", 2)
	if len(parts) != 2 {
		return false
	}
	domain := parts[1]
	for _, d := range allowed {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}

var samlUsernameSanitizer = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func samlUniqueUsername(candidate, email string) string {
	base := strings.TrimSpace(candidate)
	if base == "" {
		if at := strings.Index(email, "@"); at > 0 {
			base = email[:at]
		}
	}
	base = samlUsernameSanitizer.ReplaceAllString(base, "")
	base = strings.Trim(base, "._-")
	if base == "" {
		base = "samluser"
	}
	limit := model.UserNameMaxLength
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	if len(base) > limit {
		base = strings.TrimRight(base[:limit], "._-")
		if base == "" {
			base = "samluser"
		}
	}
	if exists, err := model.CheckUserExistOrDeleted(base, ""); err == nil && !exists {
		return base
	}
	for i := 0; i < 8; i++ {
		suffix := "-" + common.GetRandomString(4)
		trimmed := base
		if len(trimmed)+len(suffix) > limit {
			trimmed = strings.TrimRight(trimmed[:limit-len(suffix)], "._-")
		}
		if trimmed == "" {
			trimmed = "saml"
		}
		name := trimmed + strings.ToLower(suffix)
		if exists, err := model.CheckUserExistOrDeleted(name, ""); err == nil && !exists {
			return name
		}
	}
	return "saml" + common.GetRandomString(8)
}

func samlTruncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:max]))
}

func samlResolveUser(nameID, email, displayName, username string, cfg *system_setting.SAMLSettings) (*model.User, error) {
	// 1) 已绑定 SAML 身份：直接登录。
	if user, err := model.GetUserBySamlId(nameID); err == nil {
		return user, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("查询企业 SSO 账号失败，请稍后重试")
	}
	// 2) 同邮箱既有账号：仅在未绑定其它 SAML 身份时自动关联。
	if existing, err := model.GetUserByNormalizedEmail(email); err == nil {
		if existing.SamlId != "" && existing.SamlId != nameID {
			return nil, errors.New("该邮箱对应的账号已绑定其他企业 SSO 身份，请联系管理员处理")
		}
		if existing.SamlId == "" {
			if err := model.BindSAMLAuthIdentity(existing.Id, nameID); err != nil {
				if strings.Contains(err.Error(), "已绑定") {
					return nil, errors.New(err.Error())
				}
				return nil, errors.New("关联企业 SSO 身份失败，请稍后重试")
			}
			existing.SamlId = nameID
		}
		return existing, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		if strings.Contains(err.Error(), "多个相同邮箱") {
			return nil, errors.New("存在多个相同邮箱的账号，无法自动关联企业 SSO，请联系管理员")
		}
		return nil, errors.New("查询企业 SSO 账号失败，请稍后重试")
	}
	// 3) 新用户：受自动创建开关与站点注册开关约束。
	if !cfg.AutoCreate {
		return nil, errors.New("企业 SSO 尚未为你开通账号，且管理员未开启自动创建，请联系管理员")
	}
	if !common.RegisterEnabled {
		return nil, errors.New("站点当前已关闭新用户注册，请联系管理员开通企业 SSO 账号")
	}
	if err := model.EnsureEmailAvailable(email, 0); err != nil {
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			return nil, errors.New("该邮箱地址已被占用，请联系管理员处理")
		}
		return nil, errors.New("校验邮箱失败，请稍后重试")
	}
	uname := samlUniqueUsername(username, email)
	display := samlTruncateRunes(displayName, 20)
	if display == "" {
		display = uname
	}
	user := &model.User{
		Username:    uname,
		DisplayName: display,
		Email:       email,
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		SamlId:      nameID,
	}
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		return user.InsertWithTx(tx, 0)
	})
	if err != nil {
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			return nil, errors.New("该邮箱地址已被占用，请联系管理员处理")
		}
		common.SysError(common.LogText("[SAML] create user failed: %s", err.Error()))
		return nil, errors.New("创建企业 SSO 账号失败，请稍后重试或联系管理员")
	}
	user.FinalizeOAuthUserCreation(0)
	if reloaded, rerr := model.GetUserById(user.Id, false); rerr == nil {
		user = reloaded
	}
	return user, nil
}

// AstraSAMLAdminTest 校验当前已保存的 SAML 配置是否可用，并返回元数据地址等只读信息。
func AstraSAMLAdminTest(c *gin.Context) {
	cfg := system_setting.GetSAMLSettings()
	result := gin.H{
		"enabled":       cfg.Enabled,
		"display_name":  cfg.GetEffectiveDisplayName(),
		"sp_entity_id":  cfg.EffectiveSPEntityID(system_setting.ServerAddress),
		"acs_url":       cfg.EffectiveACSURL(system_setting.ServerAddress),
		"metadata_url":  cfg.EffectiveMetadataURL(system_setting.ServerAddress),
		"idp_entity_id": strings.TrimSpace(cfg.IdPEntityID),
		"idp_sso_url":   strings.TrimSpace(cfg.IdPSSOURL),
	}
	if err := cfg.ValidateConfiguration(); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{
			"valid": false, "error": err.Error(),
		}})
		return
	}
	sp, err := samlBuildServiceProvider(cfg)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{
			"valid": false, "error": err.Error(),
		}})
		return
	}
	doc, err := sp.BuildAuthRequestDocument()
	if err != nil || doc == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{
			"valid": false, "error": "生成 AuthnRequest 失败",
		}})
		return
	}
	result["valid"] = true
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": result})
}
