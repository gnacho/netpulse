package auth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

const oidcLoginTTL = 5 * time.Minute

// No reenviar el código ni las credenciales del cliente en una redirección HTTP.
var oidcHTTP = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type oidcLogin struct {
	state, nonce, verifier string
	expires                time.Time
}

// OIDCClient mantiene los intentos de acceso de un servidor. La cookie solo
// contiene la clave aleatoria; el state por sí solo no permite canjear el código.
type OIDCClient struct {
	cfg *config.OIDC

	mu       sync.Mutex
	pending  map[string]oidcLogin
	retryAt  time.Time
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func NewOIDCClient(cfg *config.OIDC) *OIDCClient {
	return &OIDCClient{cfg: cfg, pending: make(map[string]oidcLogin)}
}

// Se descubre el proveedor bajo demanda para que una caída no impida el arranque
// ni el acceso local. Con mu adquirido, se reutilizan el cliente y la caché JWKS.
func (c *OIDCClient) discover(ctx context.Context) bool {
	if c.verifier != nil {
		return true
	}
	if time.Now().Before(c.retryAt) {
		return false
	}
	p, err := oidc.NewProvider(oidc.ClientContext(ctx, oidcHTTP), c.cfg.Issuer)
	if err != nil {
		c.retryAt = time.Now().Add(10 * time.Second)
		log.Print("[netpulse] OIDC discovery failed; check issuer, connectivity and TLS")
		return false
	}
	var metadata struct {
		JWKS string `json:"jwks_uri"`
	}
	ep := p.Endpoint()
	if p.Claims(&metadata) != nil {
		return false
	}
	for _, raw := range []string{ep.AuthURL, ep.TokenURL, metadata.JWKS} {
		u := config.OIDCURL(raw)
		if u == nil || (u.Scheme != "https" && !strings.HasPrefix(c.cfg.Issuer, "http://")) {
			c.retryAt = time.Now().Add(10 * time.Second)
			log.Print("[netpulse] OIDC discovery returned a missing or insecure endpoint")
			return false
		}
	}
	c.oauth = oauth2.Config{
		ClientID:     c.cfg.ClientID,
		ClientSecret: c.cfg.ClientSecret,
		RedirectURL:  c.cfg.RedirectURL.String(),
		Endpoint:     ep,
		Scopes:       c.cfg.Scopes,
	}
	c.verifier = p.Verifier(&oidc.Config{ClientID: c.cfg.ClientID})
	return true
}

func (c *OIDCClient) cookie(r *http.Request) *http.Cookie {
	u := c.cfg.RedirectURL
	secure := u.Scheme == "https"
	if IsSecureRequest(r) != secure || !strings.EqualFold(effectiveHost(r), u.Host) {
		return nil
	}
	name := "oidc-login"
	if secure {
		name = "__Host-oidc-login"
	}
	return &http.Cookie{Name: name, Path: "/", Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// Begin inicia una autorización de un solo uso vinculada al navegador.
func (c *OIDCClient) Begin(w http.ResponseWriter, r *http.Request) string {
	cookie := c.cookie(r)
	if cookie == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.discover(r.Context()) {
		return ""
	}
	// Limitar la memoria sin que los intentos abandonados bloqueen nuevos accesos.
	if prev, err := r.Cookie(cookie.Name); err == nil {
		delete(c.pending, prev.Value)
	}
	if len(c.pending) >= 512 {
		var oldest string
		for key, login := range c.pending {
			if oldest == "" || login.expires.Before(c.pending[oldest].expires) {
				oldest = key
			}
		}
		delete(c.pending, oldest)
	}
	login := oidcLogin{rand.Text(), rand.Text(), oauth2.GenerateVerifier(), time.Now().Add(oidcLoginTTL)}
	cookie.Value = rand.Text()
	cookie.MaxAge = int(oidcLoginTTL.Seconds())
	c.pending[cookie.Value] = login
	http.SetCookie(w, cookie)
	return c.oauth.AuthCodeURL(login.state, oidc.Nonce(login.nonce), oauth2.S256ChallengeOption(login.verifier))
}

// Un rol vacío solo confirma la pérdida de acceso si se pudieron leer
// todos los grupos. Sin ese dato se deniega el inicio de sesión sin revocar.
func (c *OIDCClient) initialRole(raw json.RawMessage) (role string, known bool) {
	var claim any
	if err := json.Unmarshal(raw, &claim); err != nil {
		return "", false
	}
	groups, ok := claim.([]any)
	if !ok {
		groups = []any{claim}
	}
	allowed, admin := false, false
	for _, value := range groups {
		group, ok := value.(string)
		if !ok {
			return "", false
		}
		allowed = allowed || slices.Contains(c.cfg.AllowedGroups, group)
		admin = admin || slices.Contains(c.cfg.AdminGroups, group)
	}
	if !allowed {
		return "", true
	}
	if admin {
		return "admin", true
	}
	return "user", true
}

// Complete consume el intento antes de canjear el código. Solo los atributos
// del ID token verificado pueden autorizar o modificar una cuenta local.
func (c *OIDCClient) Complete(w http.ResponseWriter, r *http.Request, d *db.DB, secret string) *LoginResult {
	cookie := c.cookie(r)
	if cookie == nil {
		return nil
	}
	key, err := r.Cookie(cookie.Name)
	if err != nil {
		return nil
	}
	cookie.MaxAge = -1
	http.SetCookie(w, cookie)
	c.mu.Lock()
	login, ok := c.pending[key.Value]
	delete(c.pending, key.Value)
	c.mu.Unlock()
	q := r.URL.Query()
	if !ok || !time.Now().Before(login.expires) || q.Has("error") || len(q["state"]) != 1 || q.Get("state") != login.state ||
		len(q["code"]) != 1 || q.Get("code") == "" || (q.Has("iss") && q.Get("iss") != c.cfg.Issuer) {
		return nil
	}
	ctx := oidc.ClientContext(r.Context(), oidcHTTP)
	tokens, err := c.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(login.verifier))
	if err != nil {
		log.Print("[netpulse] OIDC code exchange failed")
		return nil
	}
	raw, _ := tokens.Extra("id_token").(string)
	id, err := c.verifier.Verify(ctx, raw)
	if err != nil || id.Nonce != login.nonce || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) {
		log.Print("[netpulse] OIDC ID token validation failed")
		return nil
	}
	var claims map[string]json.RawMessage
	if id.Claims(&claims) != nil || strings.TrimSpace(id.Subject) == "" || id.Issuer != c.cfg.Issuer {
		return nil
	}
	if azp, present := claims["azp"]; present || len(id.Audience) > 1 {
		var party string
		if json.Unmarshal(azp, &party) != nil || party != c.cfg.ClientID {
			return nil
		}
	}
	initialRole, known := c.initialRole(claims[c.cfg.GroupsClaim])
	if !known {
		log.Print("[netpulse] OIDC groups claim missing or invalid; check provider scopes and OIDC_GROUPS_CLAIM")
		return nil
	}
	var username string
	_ = json.Unmarshal(claims["preferred_username"], &username)
	result, err := loginOIDC(d, secret, r, id.Issuer, id.Subject, username, initialRole)
	if err != nil {
		log.Print("[netpulse] OIDC account or session update failed")
		return nil
	}
	return result
}
