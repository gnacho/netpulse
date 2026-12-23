package config

import (
	"cmp"
	"net"
	"net/url"
	"slices"
	"strings"
)

const OIDCCallbackPath = "/api/auth/oidc/callback"

type OIDC struct {
	Issuer        string
	ClientID      string
	ClientSecret  string
	RedirectURL   *url.URL
	AllowedGroups []string
	AdminGroups   []string
	GroupsClaim   string
	Scopes        []string
}

// OIDCURL permite HTTP sin TLS solo en loopback para desarrollo. Los endpoints
// del proveedor admiten parámetros de consulta; el emisor y el retorno no.
func OIDCURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.Contains(raw, "#") {
		return nil
	}
	if u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return u
	}
	return nil
}

func oidcGroups(raw string) []string {
	var groups []string
	for g := range strings.SplitSeq(raw, ",") {
		if g = strings.TrimSpace(g); g != "" {
			groups = append(groups, g)
		}
	}
	return groups
}

func loadOIDC(env map[string]string, publicURL, cookieSecure string, errs *ValidationError) *OIDC {
	keys := []string{"OIDC_ISSUER_URL", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "OIDC_ALLOWED_GROUPS"}
	var missing []string
	for _, key := range keys {
		if strings.TrimSpace(env[key]) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) == len(keys) && env["OIDC_ADMIN_GROUPS"] == "" && env["OIDC_GROUPS_CLAIM"] == "" && env["OIDC_SCOPES"] == "" {
		return nil
	}
	if len(missing) > 0 {
		for _, key := range missing {
			errs.issues = append(errs.issues, issue{key, "required when OIDC is configured"})
		}
		return nil
	}
	cfg := &OIDC{
		Issuer:        strings.TrimSpace(env["OIDC_ISSUER_URL"]),
		ClientID:      strings.TrimSpace(env["OIDC_CLIENT_ID"]),
		ClientSecret:  env["OIDC_CLIENT_SECRET"],
		AllowedGroups: oidcGroups(env["OIDC_ALLOWED_GROUPS"]),
		AdminGroups:   oidcGroups(env["OIDC_ADMIN_GROUPS"]),
		GroupsClaim:   cmp.Or(strings.TrimSpace(env["OIDC_GROUPS_CLAIM"]), "groups"),
		Scopes:        strings.Fields(cmp.Or(strings.TrimSpace(env["OIDC_SCOPES"]), "openid profile groups")),
	}
	if u := OIDCURL(cfg.Issuer); u == nil || u.RawQuery != "" || u.ForceQuery {
		errs.issues = append(errs.issues, issue{"OIDC_ISSUER_URL", "expected an HTTPS issuer without query or fragment (HTTP only on loopback)"})
	}
	if u := OIDCURL(publicURL); u == nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery {
		errs.issues = append(errs.issues, issue{"NETPULSE_PUBLIC_URL", "OIDC requires the panel's HTTPS origin, without a path (HTTP only on loopback)"})
	} else if (u.Scheme == "https" && cookieSecure == "never") || (u.Scheme == "http" && cookieSecure == "always") {
		errs.issues = append(errs.issues, issue{"COOKIE_SECURE", "incompatible with NETPULSE_PUBLIC_URL; use auto"})
	} else {
		cfg.RedirectURL = u.JoinPath(OIDCCallbackPath)
	}
	if len(cfg.AllowedGroups) == 0 {
		errs.issues = append(errs.issues, issue{"OIDC_ALLOWED_GROUPS", "at least one group is required"})
	}
	if !slices.Contains(cfg.Scopes, "openid") {
		errs.issues = append(errs.issues, issue{"OIDC_SCOPES", "must include openid"})
	}
	return cfg
}
