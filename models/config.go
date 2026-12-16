package models

type ConfigStruct struct {
	Timezone                    string `json:"timezone"`
	PrivateKey                  string `json:"private_key"`
	DBType                      string `json:"db_type"`
	DBUsername                  string `json:"db_username"`
	DBPassword                  string `json:"db_password"`
	DBName                      string `json:"db_name"`
	DBIP                        string `json:"db_ip"`
	DBPort                      int    `json:"db_port"`
	DBSSL                       bool   `json:"db_ssl"`
	DBLocation                  string `json:"db_location"`
	PoenskelistenPort           int    `json:"poenskelisten_port"`
	PoenskelistenName           string `json:"poenskelisten_name"`
	PoenskelistenDescription    string `json:"poenskelisten_description"`
	PoenskelistenExternalURL    string `json:"poenskelisten_external_url"`
	PoenskelistenAdditionalURLs string `json:"poenskelisten_additional_urls"`
	PoenskelistenTrustedProxies string `json:"poenskelisten_trusted_proxies"`
	PoenskelistenVersion        string `json:"poenskelisten_version"`
	PoenskelistenCurrency       string `json:"poenskelisten_currency"`
	PoenskelistenCurrencyPad    bool   `json:"poenskelisten_currency_pad"`
	PoenskelistenCurrencyLeft   bool   `json:"poenskelisten_currency_left"`
	PoenskelistenLanguage       string `json:"poenskelisten_language"`
	PoenskelistenEnvironment    string `json:"poenskelisten_environment"`
	PoenskelistenTestEmail      string `json:"poenskelisten_test_email"`
	PoenskelistenLogLevel       string `json:"poenskelisten_log_level"`
	MFAEnforced                 bool   `json:"mfa_enforced"`
	MFARecoveryCodesEnabled     bool   `json:"mfa_recovery_codes_enabled"`
	AccessTokenMinutes          int    `json:"access_token_minutes"`
	RefreshTokenDays            int    `json:"refresh_token_days"`
	MaxImagePixels              int    `json:"max_image_pixels"`
	RateLimitLogin              string `json:"rate_limit_login"`
	RateLimitMFA                string `json:"rate_limit_mfa"`
	RateLimitReset              string `json:"rate_limit_reset"`
	RateLimitAuthorize          string `json:"rate_limit_authorize"`
	RateLimitToken              string `json:"rate_limit_token"`
	RateLimitRegister           string `json:"rate_limit_register"`
	RateLimitAccount            string `json:"rate_limit_account"`
	OIDCEnabled                 bool   `json:"oidc_enabled"`
	OIDCProviderName            string `json:"oidc_provider_name"`
	OIDCIssuerURL               string `json:"oidc_issuer_url"`
	OIDCClientID                string `json:"oidc_client_id"`
	OIDCClientSecret            string `json:"oidc_client_secret"`
	OIDCRedirectURL             string `json:"oidc_redirect_url"`
	OIDCAutoCreateUsers         bool   `json:"oidc_auto_create_users"`
	LocalLoginDisabled          bool   `json:"local_login_disabled"`
	OAuthSigningKey             string `json:"oauth_signing_key"`
	OAuthSigningKeyID           string `json:"oauth_signing_key_id"`
	MCPEnabled                  bool   `json:"mcp_enabled"`
	SMTPEnabled                 bool   `json:"smtp_enabled"`
	SMTPHost                    string `json:"smtp_host"`
	SMTPPort                    int    `json:"smtp_port"`
	SMTPUsername                string `json:"smtp_username"`
	SMTPPassword                string `json:"smtp_password"`
	SMTPFrom                    string `json:"smtp_from"`
}

type UpdateCurrencyRequest struct {
	PoenskelistenCurrency     string `json:"poenskelisten_currency" sanitize:"trim,text"`
	PoenskelistenCurrencyPad  bool   `json:"poenskelisten_currency_pad"`
	PoenskelistenCurrencyLeft bool   `json:"poenskelisten_currency_left"`
}
