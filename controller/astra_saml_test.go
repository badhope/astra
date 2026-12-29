package controller

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/system_setting"
	"github.com/beevik/etree"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/russellhaering/goxmldsig"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type astraSAMLTestKeyStore struct {
	priv *rsa.PrivateKey
	cert []byte
}

func (k astraSAMLTestKeyStore) GetKeyPair() (*rsa.PrivateKey, []byte, error) {
	return k.priv, k.cert, nil
}

type astraSAMLTestIdP struct {
	priv    *rsa.PrivateKey
	certDER []byte
	certPEM string
}

func newAstraSAMLTestIdP(t *testing.T) *astraSAMLTestIdP {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "Astra Test IdP"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	return &astraSAMLTestIdP{
		priv:    priv,
		certDER: der,
		certPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
	}
}

func astraSAMLTestDB(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "token.key")
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_TOKEN_KEY_FILE", keyFile)
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(dir, "saml.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.AuthFlow{}, &model.Option{}, &model.TwoFA{}, &model.PasskeyCredential{},
		&model.UserSession{}, &model.Log{}, &model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
}

func astraSAMLTestSetup(t *testing.T, idp *astraSAMLTestIdP) {
	t.Helper()
	astraSAMLTestDB(t)
	oldCfg := *system_setting.GetSAMLSettings()
	oldAddr := system_setting.ServerAddress
	oldRegister := common.RegisterEnabled
	oldPasswordRegister := common.PasswordRegisterEnabled
	oldOptionMap := common.OptionMap
	oldRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	common.OptionMap = map[string]string{}
	t.Cleanup(func() {
		*system_setting.GetSAMLSettings() = oldCfg
		system_setting.ServerAddress = oldAddr
		common.RegisterEnabled = oldRegister
		common.PasswordRegisterEnabled = oldPasswordRegister
		common.OptionMap = oldOptionMap
		common.RedisEnabled = oldRedisEnabled
	})
	*cfg = system_setting.SAMLSettings{Enabled: true}
	cfg.DisplayName = "企业 SSO"
	cfg.IdPEntityID = "https://idp.astra.test"
	cfg.IdPSSOURL = "https://idp.astra.test/sso"
	cfg.IdPCertificate = idp.certPEM
	cfg.SPEntityID = "https://astra.test/api/oauth/saml/metadata"
	cfg.AutoCreate = true
	cfg.AttributeEmail = "email"
	cfg.AttributeDisplayName = "displayName"
	cfg.AttributeUsername = "username"
	system_setting.ServerAddress = "https://astra.test"
	common.RegisterEnabled = true
	common.PasswordRegisterEnabled = true
}

var cfg = system_setting.GetSAMLSettings()

type astraSAMLResponseOptions struct {
	InResponseTo string
	Audience     string
	NameID       string
	Email        string
	DisplayName  string
	Username     string
	NotBefore    time.Time
	NotOnOrAfter time.Time
	TamperSig    bool
	StatusCode   string
	Recipient    string
}

func astraSAMLTestBuildResponse(t *testing.T, idp *astraSAMLTestIdP, opts astraSAMLResponseOptions) string {
	t.Helper()
	if opts.Audience == "" {
		opts.Audience = "https://astra.test/api/oauth/saml/metadata"
	}
	if opts.Recipient == "" {
		opts.Recipient = "https://astra.test/api/oauth/saml/acs"
	}
	if opts.StatusCode == "" {
		opts.StatusCode = "urn:oasis:names:tc:SAML:2.0:status:Success"
	}
	if opts.NotBefore.IsZero() {
		opts.NotBefore = time.Now().UTC().Add(-time.Minute)
	}
	if opts.NotOnOrAfter.IsZero() {
		opts.NotOnOrAfter = time.Now().UTC().Add(5 * time.Minute)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	responseID := "_resp_" + common.GetRandomString(12)
	raw := `<?xml version="1.0" encoding="UTF-8"?>
<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="` + responseID + `" Version="2.0" IssueInstant="` + now + `" Destination="https://astra.test/api/oauth/saml/acs" InResponseTo="` + opts.InResponseTo + `">
  <saml:Issuer>https://idp.astra.test</saml:Issuer>
  <samlp:Status><samlp:StatusCode Value="` + opts.StatusCode + `"/></samlp:Status>
  <saml:Assertion ID="_assert_` + common.GetRandomString(10) + `" Version="2.0" IssueInstant="` + now + `">
    <saml:Issuer>https://idp.astra.test</saml:Issuer>
    <saml:Subject>
      <saml:NameID Format="urn:oasis:names:tc:SAML:2.0:nameid-format:persistent">` + opts.NameID + `</saml:NameID>
      <saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer">
        <saml:SubjectConfirmationData NotOnOrAfter="` + opts.NotOnOrAfter.Format(time.RFC3339) + `" Recipient="` + opts.Recipient + `"/>
      </saml:SubjectConfirmation>
    </saml:Subject>
    <saml:Conditions NotBefore="` + opts.NotBefore.Format(time.RFC3339) + `" NotOnOrAfter="` + opts.NotOnOrAfter.Format(time.RFC3339) + `">
      <saml:AudienceRestriction><saml:Audience>` + opts.Audience + `</saml:Audience></saml:AudienceRestriction>
    </saml:Conditions>
    <saml:AuthnStatement AuthnInstant="` + now + `" SessionIndex="_session">
      <saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:unspecified</saml:AuthnContextClassRef></saml:AuthnContext>
    </saml:AuthnStatement>
    <saml:AttributeStatement>
      <saml:Attribute Name="email"><saml:AttributeValue>` + opts.Email + `</saml:AttributeValue></saml:Attribute>
      <saml:Attribute Name="displayName"><saml:AttributeValue>` + opts.DisplayName + `</saml:AttributeValue></saml:Attribute>
      <saml:Attribute Name="username"><saml:AttributeValue>` + opts.Username + `</saml:AttributeValue></saml:Attribute>
    </saml:AttributeStatement>
  </saml:Assertion>
</samlp:Response>`
	doc := etree.NewDocument()
	if err := doc.ReadFromString(raw); err != nil {
		t.Fatal(err)
	}
	ctx := dsig.NewDefaultSigningContext(astraSAMLTestKeyStore{priv: idp.priv, cert: idp.certDER})
	if err := ctx.SetSignatureMethod(dsig.RSASHA256SignatureMethod); err != nil {
		t.Fatal(err)
	}
	signed, err := ctx.SignEnveloped(doc.Root())
	if err != nil {
		t.Fatal(err)
	}
	doc.SetRoot(signed)
	out, err := doc.WriteToString()
	if err != nil {
		t.Fatal(err)
	}
	if opts.TamperSig {
		out = strings.Replace(out, "<saml:AttributeValue>"+opts.Email+"</saml:AttributeValue>", "<saml:AttributeValue>tampered@evil.test</saml:AttributeValue>", 1)
	}
	return base64.StdEncoding.EncodeToString([]byte(out))
}

func astraSAMLRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/oauth/saml/login", AstraSAMLLogin)
	r.POST("/api/oauth/saml/acs", AstraSAMLAcs)
	r.GET("/api/oauth/saml/metadata", AstraSAMLMetadata)
	r.GET("/api/oauth/saml", AstraSAMLCallback)
	return r
}

type astraSAMLStartResult struct {
	RelayState string
	RequestID  string
}

func astraSAMLTestStart(t *testing.T, r *gin.Engine, redirect string) astraSAMLStartResult {
	t.Helper()
	target := "/api/oauth/saml/login"
	if redirect != "" {
		target += "?redirect=" + url.QueryEscape(redirect)
	}
	req := httptest.NewRequest(http.MethodGet, target, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d body=%s", w.Code, w.Body.String())
	}
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if loc.Host != "idp.astra.test" {
		t.Fatalf("unexpected IdP redirect: %s", loc.String())
	}
	q := loc.Query()
	relay := q.Get("RelayState")
	if relay == "" {
		t.Fatalf("missing RelayState in %s", loc.String())
	}
	raw, err := base64.StdEncoding.DecodeString(q.Get("SAMLRequest"))
	if err != nil {
		t.Fatalf("decode SAMLRequest: %v (loc=%s)", err, loc.String())
	}
	zr := flate.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("inflate SAMLRequest: %v", err)
	}
	xmlBytes, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read SAMLRequest: %v", err)
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(xmlBytes); err != nil {
		t.Fatalf("parse SAMLRequest: %v", err)
	}
	reqID := doc.Root().SelectAttrValue("ID", "")
	if reqID == "" {
		t.Fatal("AuthnRequest missing ID")
	}
	return astraSAMLStartResult{RelayState: relay, RequestID: reqID}
}

func astraSAMLTestPostACS(t *testing.T, r *gin.Engine, relay, samlResponse string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"SAMLResponse": {samlResponse}, "RelayState": {relay}}
	req := httptest.NewRequest(http.MethodPost, "/api/oauth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func astraSAMLTestTicketCookie(w *httptest.ResponseRecorder) string {
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == samlTicketCookieName {
			return cookie.Name + "=" + cookie.Value
		}
	}
	return ""
}

func astraSAMLTestCallback(t *testing.T, r *gin.Engine, ticket, cookie string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/oauth/saml?code="+url.QueryEscape(ticket), nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("callback response not json: %s", w.Body.String())
	}
	return body
}

func TestAstraSAMLHappyPathLoginAndReplay(t *testing.T) {
	idp := newAstraSAMLTestIdP(t)
	astraSAMLTestSetup(t, idp)
	r := astraSAMLRouter()

	start := astraSAMLTestStart(t, r, "/dashboard?tab=agent")
	resp := astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: start.RequestID,
		NameID:       "nameid-001",
		Email:        "Alice@Corp.Test",
		DisplayName:  "Alice Zhang",
		Username:     "alice",
	})
	w := astraSAMLTestPostACS(t, r, start.RelayState, resp)
	if w.Code != http.StatusFound {
		t.Fatalf("ACS expected 302, got %d body=%s", w.Code, w.Body.String())
	}
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if loc.Path != "/oauth/saml" || loc.Query().Get("error") != "" || loc.Query().Get("code") == "" {
		t.Fatalf("unexpected ACS redirect: %s", loc.String())
	}
	if loc.Query().Get("redirect") != "/dashboard?tab=agent" {
		t.Fatalf("redirect not preserved: %s", loc.String())
	}
	user, err := model.GetUserBySamlId("nameid-001")
	if err != nil {
		t.Fatalf("user not created: %v", err)
	}
	if user.Email != "alice@corp.test" || user.DisplayName != "Alice Zhang" || user.Username != "alice" {
		t.Fatalf("unexpected created user: %+v", user)
	}
	ticket := loc.Query().Get("code")
	cookie := astraSAMLTestTicketCookie(w)
	if cookie == "" {
		t.Fatal("ACS must set SAML browser-binding cookie")
	}
	// Missing cookie (link forwarded to another browser) must be rejected without consuming the ticket.
	if body := astraSAMLTestCallback(t, r, ticket, ""); body["success"] == true {
		t.Fatalf("ticket without browser cookie must fail: %v", body)
	}
	body := astraSAMLTestCallback(t, r, ticket, cookie)
	if body["success"] != true {
		t.Fatalf("callback login failed: %v", body)
	}
	data, _ := body["data"].(map[string]any)
	if data == nil || data["user"] == nil || data["access_token"] == "" {
		t.Fatalf("callback missing login data: %v", body)
	}
	session, _ := data["session"].(map[string]any)
	if session == nil || session["login_method"] != "saml" {
		t.Fatalf("expected saml login method, got %v", session)
	}

	// One-time ticket cannot be replayed.
	replay := astraSAMLTestCallback(t, r, ticket, cookie)
	if replay["success"] == true {
		t.Fatalf("ticket replay should fail: %v", replay)
	}

	// Relay state is one-time: posting the same response again fails.
	w2 := astraSAMLTestPostACS(t, r, start.RelayState, resp)
	loc2, _ := url.Parse(w2.Header().Get("Location"))
	if loc2 == nil || loc2.Query().Get("error") == "" {
		t.Fatalf("expected replay rejection redirect, got %s", w2.Header().Get("Location"))
	}

	// Existing SAML user logs in again without creating a duplicate.
	start2 := astraSAMLTestStart(t, r, "")
	resp2 := astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: start2.RequestID,
		NameID:       "nameid-001",
		Email:        "alice@corp.test",
	})
	w3 := astraSAMLTestPostACS(t, r, start2.RelayState, resp2)
	loc3, _ := url.Parse(w3.Header().Get("Location"))
	if loc3 == nil || loc3.Query().Get("error") != "" || loc3.Query().Get("code") == "" {
		t.Fatalf("second login failed: %s", w3.Header().Get("Location"))
	}
	var count int64
	model.DB.Model(&model.User{}).Where("saml_id = ?", "nameid-001").Count(&count)
	if count != 1 {
		t.Fatalf("expected 1 user, got %d", count)
	}
}

func TestAstraSAMLRejectsInvalidAssertions(t *testing.T) {
	idp := newAstraSAMLTestIdP(t)
	astraSAMLTestSetup(t, idp)
	r := astraSAMLRouter()

	cases := []struct {
		name   string
		mutate func(*astraSAMLResponseOptions)
	}{
		{"wrong_audience", func(o *astraSAMLResponseOptions) { o.Audience = "https://other-sp.test/metadata" }},
		{"expired", func(o *astraSAMLResponseOptions) {
			o.NotBefore = time.Now().UTC().Add(-10 * time.Minute)
			o.NotOnOrAfter = time.Now().UTC().Add(-1 * time.Minute)
		}},
		{"not_yet_valid", func(o *astraSAMLResponseOptions) {
			o.NotBefore = time.Now().UTC().Add(2 * time.Minute)
			o.NotOnOrAfter = time.Now().UTC().Add(10 * time.Minute)
		}},
		{"tampered_signature", func(o *astraSAMLResponseOptions) { o.TamperSig = true }},
		{"wrong_recipient", func(o *astraSAMLResponseOptions) { o.Recipient = "https://evil.test/acs" }},
		{"failed_status", func(o *astraSAMLResponseOptions) { o.StatusCode = "urn:oasis:names:tc:SAML:2.0:status:Requester" }},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := astraSAMLTestStart(t, r, "")
			opts := astraSAMLResponseOptions{
				InResponseTo: start.RequestID,
				NameID:       "bad-" + tc.name,
				Email:        "bad" + string(rune('a'+i)) + "@corp.test",
				Username:     "baduser",
			}
			tc.mutate(&opts)
			resp := astraSAMLTestBuildResponse(t, idp, opts)
			w := astraSAMLTestPostACS(t, r, start.RelayState, resp)
			loc, err := url.Parse(w.Header().Get("Location"))
			if err != nil || loc == nil || loc.Query().Get("error") == "" {
				t.Fatalf("case %s should be rejected, got status=%d location=%q body=%s", tc.name, w.Code, w.Header().Get("Location"), w.Body.String())
			}
			if _, err := model.GetUserBySamlId("bad-" + tc.name); err == nil {
				t.Fatalf("case %s must not create user", tc.name)
			}
		})
	}

	// InResponseTo mismatch is rejected before verification.
	start := astraSAMLTestStart(t, r, "")
	resp := astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: "wrong-request-id", NameID: "wrong-req", Email: "wrongreq@corp.test",
	})
	w := astraSAMLTestPostACS(t, r, start.RelayState, resp)
	loc, _ := url.Parse(w.Header().Get("Location"))
	if loc == nil || loc.Query().Get("error") == "" {
		t.Fatalf("InResponseTo mismatch should fail: %s", w.Header().Get("Location"))
	}

	// Unknown relay state.
	w = astraSAMLTestPostACS(t, r, "not-a-real-state", resp)
	loc, _ = url.Parse(w.Header().Get("Location"))
	if loc == nil || loc.Query().Get("error") == "" {
		t.Fatalf("unknown RelayState should fail: %s", w.Header().Get("Location"))
	}
}

func TestAstraSAMLExistingUserLinkAndConflict(t *testing.T) {
	idp := newAstraSAMLTestIdP(t)
	astraSAMLTestSetup(t, idp)
	r := astraSAMLRouter()

	existing := &model.User{
		Username: "existing", DisplayName: "Existing User", Email: "existing@corp.test",
		Password: "password123", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1,
	}
	if err := model.DB.Create(existing).Error; err != nil {
		t.Fatal(err)
	}
	start := astraSAMLTestStart(t, r, "")
	resp := astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: start.RequestID, NameID: "existing-nameid", Email: "existing@corp.test",
		DisplayName: "Should Not Overwrite", Username: "other",
	})
	w := astraSAMLTestPostACS(t, r, start.RelayState, resp)
	loc, _ := url.Parse(w.Header().Get("Location"))
	if loc == nil || loc.Query().Get("error") != "" || loc.Query().Get("code") == "" {
		t.Fatalf("existing user link failed: %s", w.Header().Get("Location"))
	}
	linked, err := model.GetUserById(existing.Id, true)
	if err != nil {
		t.Fatal(err)
	}
	if linked.SamlId != "existing-nameid" || linked.DisplayName != "Existing User" || linked.Username != "existing" {
		t.Fatalf("existing user mutated unexpectedly: %+v", linked)
	}
	if body := astraSAMLTestCallback(t, r, loc.Query().Get("code"), astraSAMLTestTicketCookie(w)); body["success"] != true {
		t.Fatalf("existing user callback failed: %v", body)
	}

	// Another SAML subject with the same email but user already bound to a different subject -> conflict.
	start2 := astraSAMLTestStart(t, r, "")
	resp2 := astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: start2.RequestID, NameID: "different-nameid", Email: "existing@corp.test",
	})
	w2 := astraSAMLTestPostACS(t, r, start2.RelayState, resp2)
	loc2, _ := url.Parse(w2.Header().Get("Location"))
	if loc2 == nil || !strings.Contains(loc2.Query().Get("error"), "已绑定其他") {
		t.Fatalf("expected binding conflict, got %s", w2.Header().Get("Location"))
	}
}

func TestAstraSAMLDomainsAndAutoCreate(t *testing.T) {
	idp := newAstraSAMLTestIdP(t)
	astraSAMLTestSetup(t, idp)
	r := astraSAMLRouter()
	cfg.AllowedEmailDomains = "corp.test, subsidiary.test"
	cfg.AutoCreate = false

	// Domain not allowed: rejected, no user.
	start := astraSAMLTestStart(t, r, "")
	resp := astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: start.RequestID, NameID: "outsider", Email: "user@evil.test", Username: "outsider",
	})
	w := astraSAMLTestPostACS(t, r, start.RelayState, resp)
	loc, _ := url.Parse(w.Header().Get("Location"))
	if loc == nil || !strings.Contains(loc.Query().Get("error"), "域名") {
		t.Fatalf("expected domain rejection, got %s", w.Header().Get("Location"))
	}

	// Allowed subdomain but auto-create off: rejected.
	start = astraSAMLTestStart(t, r, "")
	resp = astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: start.RequestID, NameID: "new-person", Email: "new@sub.subsidiary.test", Username: "newperson",
	})
	w = astraSAMLTestPostACS(t, r, start.RelayState, resp)
	loc, _ = url.Parse(w.Header().Get("Location"))
	if loc == nil || !strings.Contains(loc.Query().Get("error"), "自动创建") {
		t.Fatalf("expected auto-create rejection, got %s", w.Header().Get("Location"))
	}
	if _, err := model.GetUserBySamlId("new-person"); err == nil {
		t.Fatal("auto_create=false must not create user")
	}

	// Existing user with allowed domain can still log in when auto-create is off.
	existing := &model.User{Username: "vip", DisplayName: "VIP", Email: "vip@corp.test", Password: "password123", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1}
	if err := model.DB.Create(existing).Error; err != nil {
		t.Fatal(err)
	}
	start = astraSAMLTestStart(t, r, "")
	resp = astraSAMLTestBuildResponse(t, idp, astraSAMLResponseOptions{
		InResponseTo: start.RequestID, NameID: "vip-nameid", Email: "vip@corp.test",
	})
	w = astraSAMLTestPostACS(t, r, start.RelayState, resp)
	loc, _ = url.Parse(w.Header().Get("Location"))
	if loc == nil || loc.Query().Get("error") != "" || loc.Query().Get("code") == "" {
		t.Fatalf("existing user should pass with auto_create off: %s", w.Header().Get("Location"))
	}
	if body := astraSAMLTestCallback(t, r, loc.Query().Get("code"), astraSAMLTestTicketCookie(w)); body["success"] != true {
		t.Fatalf("existing user callback failed: %v", body)
	}
}

func TestAstraSAMLSPKeyAndMetadata(t *testing.T) {
	idp := newAstraSAMLTestIdP(t)
	astraSAMLTestSetup(t, idp)
	r := astraSAMLRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/oauth/saml/metadata", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("metadata expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{
		"https://astra.test/api/oauth/saml/metadata",
		"https://astra.test/api/oauth/saml/acs",
		"X509Certificate",
		"WantAssertionsSigned=\"true\"",
		"AuthnRequestsSigned=\"true\"",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metadata missing %q: %s", want, body)
		}
	}

	var keyOpt, certOpt model.Option
	if err := model.DB.First(&keyOpt, "`key` = ?", "astra.saml.sp.signing_key").Error; err != nil {
		t.Fatalf("SP key option missing: %v", err)
	}
	if err := model.DB.First(&certOpt, "`key` = ?", "astra.saml.sp.signing_cert").Error; err != nil {
		t.Fatalf("SP cert option missing: %v", err)
	}
	if !strings.Contains(keyOpt.Value, "enc:") {
		t.Fatalf("SP private key must be encrypted at rest, got prefix %.12q", keyOpt.Value)
	}
	if strings.Contains(keyOpt.Value, "PRIVATE KEY") {
		t.Fatal("SP private key stored in plaintext")
	}
	if !strings.Contains(certOpt.Value, "BEGIN CERTIFICATE") {
		t.Fatalf("SP cert option invalid: %.40q", certOpt.Value)
	}
	// Stable across calls.
	priv1, cert1, err := model.GetOrCreateSAMLSPSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	priv2, cert2, err := model.GetOrCreateSAMLSPSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	if priv1.N.Cmp(priv2.N) != 0 || !bytes.Equal(cert1, cert2) {
		t.Fatal("SP key/cert must be stable across calls")
	}
}

func TestAstraSAMLLoginConfigAndDisabled(t *testing.T) {
	idp := newAstraSAMLTestIdP(t)
	astraSAMLTestSetup(t, idp)
	r := astraSAMLRouter()

	cfg.Enabled = false
	req := httptest.NewRequest(http.MethodGet, "/api/oauth/saml/login", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	loc, _ := url.Parse(w.Header().Get("Location"))
	if loc == nil || !strings.Contains(loc.Query().Get("error"), "未启用") {
		t.Fatalf("disabled login should redirect with error, got %d %s", w.Code, w.Header().Get("Location"))
	}

	cfg.Enabled = true
	cfg.IdPCertificate = "not-a-cert"
	req = httptest.NewRequest(http.MethodGet, "/api/oauth/saml/login", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	loc, _ = url.Parse(w.Header().Get("Location"))
	if loc == nil || !strings.Contains(loc.Query().Get("error"), "配置不完整") {
		t.Fatalf("invalid config should redirect with error, got %s", w.Header().Get("Location"))
	}
}

func TestAstraSAMLHelpers(t *testing.T) {
	idp := newAstraSAMLTestIdP(t)
	astraSAMLTestSetup(t, idp)
	_ = idp
	if got := samlSafeRedirect("/dashboard?x=1"); got != "/dashboard?x=1" {
		t.Fatalf("safe redirect changed: %q", got)
	}
	for _, bad := range []string{"//evil.test", "https://evil.test", "javascript:alert(1)", "/ok\\evil", "/\r\nLocation: x"} {
		if got := samlSafeRedirect(bad); got != "/" {
			t.Fatalf("unsafe redirect %q accepted as %q", bad, got)
		}
	}
	if !samlEmailDomainAllowed("a@corp.test", []string{"corp.test"}) || !samlEmailDomainAllowed("a@sub.corp.test", []string{"corp.test"}) || samlEmailDomainAllowed("a@evilcorp.test", []string{"corp.test"}) {
		t.Fatal("email domain matching incorrect")
	}
	if got := samlTruncateRunes("张三丰是一个很长很长很长很长很长很长的名字", 6); got != "张三丰是一个" || len([]rune(got)) != 6 {
		t.Fatalf("truncate runes incorrect: %q", got)
	}
	if got := samlUniqueUsername("Alice Zhang!", "alice@corp.test"); got != "AliceZhang" {
		t.Fatalf("username sanitize: %q", got)
	}
	if got := samlUniqueUsername("", "bob.smith@corp.test"); got != "bob.smith" {
		t.Fatalf("username fallback: %q", got)
	}
}
