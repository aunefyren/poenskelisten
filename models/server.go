package models

// ServerInfoReply is the admin-only overview of the running configuration. It
// deliberately excludes every secret (private key, DB/SMTP passwords, OIDC client
// secret); only non-sensitive settings are exposed.
type ServerInfoReply struct {
	// Application
	AppName                  string `json:"app_name"`
	PoenskelistenVersion     string `json:"poenskelisten_version"`
	PoenskelistenEnvironment string `json:"poenskelisten_environment"`
	PoenskelistenExternalURL string `json:"poenskelisten_external_url"`
	// The extra login origins in effect (invalid entries are already dropped),
	// and the issuer, which is where login works when no external URL is set.
	PoenskelistenAdditionalURLs []string `json:"poenskelisten_additional_urls"`
	OAuthIssuer                 string   `json:"oauth_issuer"`
	PoenskelistenPort           int      `json:"poenskelisten_port"`
	Timezone                    string   `json:"timezone"`
	PoenskelistenLogLevel       string   `json:"poenskelisten_log_level"`
	// The default language in effect: the configured one's tag as its catalog
	// spells it, or English when none is configured or it has no catalog.
	PoenskelistenLanguage  string `json:"poenskelisten_language"`
	PoenskelistenTestEmail string `json:"poenskelisten_test_email"`
	// The reverse proxies in effect (invalid entries are already dropped). Empty
	// means no peer may report a visitor's IP through X-Forwarded-For.
	PoenskelistenTrustedProxies []string `json:"poenskelisten_trusted_proxies"`

	// Database
	DatabaseType     string `json:"database_type"`
	DatabaseName     string `json:"database_name"`
	DatabaseHost     string `json:"database_host"`
	DatabasePort     int    `json:"database_port"`
	DatabaseSSL      bool   `json:"database_ssl"`
	DatabaseLocation string `json:"database_location"`

	// Email (SMTP)
	SMTPEnabled bool   `json:"smtp_enabled"`
	SMTPHost    string `json:"smtp_host"`
	SMTPPort    int    `json:"smtp_port"`
	SMTPFrom    string `json:"smtp_from"`

	// Single sign-on (OIDC)
	OIDCEnabled         bool   `json:"oidc_enabled"`
	OIDCProviderName    string `json:"oidc_provider_name"`
	OIDCIssuerURL       string `json:"oidc_issuer_url"`
	OIDCClientID        string `json:"oidc_client_id"`
	OIDCRedirectURL     string `json:"oidc_redirect_url"`
	OIDCAutoCreateUsers bool   `json:"oidc_auto_create_users"`
	LocalLoginEnabled   bool   `json:"local_login_enabled"`

	// Security (MFA)
	MFAEnforced             bool `json:"mfa_enforced"`
	MFARecoveryCodesEnabled bool `json:"mfa_recovery_codes_enabled"`
	// Token lifetimes in effect (an unset or out-of-range value is already
	// replaced by the default).
	AccessTokenMinutes int `json:"access_token_minutes"`
	RefreshTokenDays   int `json:"refresh_token_days"`

	// AI assistants (MCP). Third-party app registration follows MCPEnabled.
	MCPEnabled  bool   `json:"mcp_enabled"`
	MCPEndpoint string `json:"mcp_endpoint"`
}
