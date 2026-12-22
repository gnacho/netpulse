package config

import (
	"maps"
	"strings"
	"testing"
)

func TestOIDCConfig(t *testing.T) {
	root := t.TempDir()
	env := map[string]string{"AUTH_PASS": "local-password"}
	if c, err := Load(env, root); err != nil || c.OIDC != nil {
		t.Fatalf("local-only configuration: %v", err)
	}
	env["OIDC_ISSUER_URL"] = "https://login.example.org/realms/home"
	env["OIDC_CLIENT_ID"] = "netpulse"
	env["OIDC_CLIENT_SECRET"] = "sensitive-client-value"
	env["NETPULSE_PUBLIC_URL"] = "https://net.example.org:8443/"
	env["NETPULSE_AGENT_URL"] = "http://192.168.1.1:3000"
	env["OIDC_ALLOWED_GROUPS"] = " readers, operators "
	cfg, err := Load(env, root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.RedirectURL.String() != "https://net.example.org:8443/api/auth/oidc/callback" ||
		cfg.OIDC.GroupsClaim != "groups" || strings.Join(cfg.OIDC.AllowedGroups, ",") != "readers,operators" || len(cfg.OIDC.AdminGroups) != 0 {
		t.Fatal("incorrect callback or group settings")
	}
	for _, tc := range []struct{ key, value string }{
		{"OIDC_ISSUER_URL", "http://login.example.org"},
		{"OIDC_ISSUER_URL", "https://user:pass@idp.example.org"},
		{"OIDC_CLIENT_ID", ""}, {"OIDC_CLIENT_SECRET", ""},
		{"NETPULSE_PUBLIC_URL", ""}, {"NETPULSE_PUBLIC_URL", "http://net.example.org"},
		{"NETPULSE_PUBLIC_URL", "https://net.example.org?next=x"},
		{"NETPULSE_PUBLIC_URL", "https://net.example.org/login"},
		{"OIDC_ALLOWED_GROUPS", ""}, {"OIDC_ALLOWED_GROUPS", " , "},
		{"OIDC_SCOPES", "profile groups"},
		{"COOKIE_SECURE", "never"},
	} {
		bad := maps.Clone(env)
		bad[tc.key] = tc.value
		_, err := Load(bad, root)
		if err == nil || !strings.Contains(err.Error(), tc.key) || strings.Contains(err.Error(), env["OIDC_CLIENT_SECRET"]) {
			t.Errorf("invalid %s=%q: %v", tc.key, tc.value, err)
		}
	}
}
