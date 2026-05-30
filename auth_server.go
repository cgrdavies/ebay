package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// globalTokenStore is populated only when running as the MCP server.
// When nil, token storage behaves as a no-op and loadEnv() falls back to EBAY_REFRESH_TOKEN.
var globalTokenStore *tokenStore

type tokenData struct {
	RefreshToken     string    `json:"refresh_token"`
	Scope            string    `json:"scope,omitempty"`
	ObtainedAt       time.Time `json:"obtained_at"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at,omitempty"`
}

type tokenStore struct {
	path string
	mu   sync.RWMutex
	data *tokenData
}

func newTokenStore(path string) *tokenStore {
	return &tokenStore{path: path}
}

func (t *tokenStore) Load() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := os.Open(t.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	var d tokenData
	if err := json.NewDecoder(f).Decode(&d); err != nil {
		return err
	}
	t.data = &d
	return nil
}

func (t *tokenStore) Save(d *tokenData) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(t.path), 0o700); err != nil {
		return err
	}
	tmp := t.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(d); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, t.path); err != nil {
		return err
	}
	t.data = d
	return nil
}

func (t *tokenStore) Clear() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := os.Remove(t.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	t.data = nil
	return nil
}

func (t *tokenStore) Get() *tokenData {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.data
}

// adminBasicAuth protects admin endpoints with HTTP Basic auth (user="admin", pass=$ADMIN_TOKEN).
func adminBasicAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected := os.Getenv("ADMIN_TOKEN")
		if expected == "" {
			http.Error(w, "admin disabled: ADMIN_TOKEN not set on server", http.StatusServiceUnavailable)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || subtle.ConstantTimeCompare([]byte(pass), []byte(expected)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="ebay-mcp-admin"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// mcpBearerAuth protects the MCP endpoint with a bearer token. Pass-through if unset
// (a warning is logged at startup in that case).
func mcpBearerAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := os.Getenv("MCP_AUTH_TOKEN")
		if expected == "" {
			next.ServeHTTP(w, r)
			return
		}
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") ||
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))), []byte(expected)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

const statusTpl = `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<title>eBay MCP — Auth</title>
<style>
body { font: 14px -apple-system, system-ui, sans-serif; max-width: 640px; margin: 48px auto; padding: 0 16px; color: #222; }
h1 { font-size: 20px; }
.status { padding: 14px 16px; border-radius: 6px; background: {{if .HasToken}}#e6f4ea{{else}}#fce8e6{{end}}; border: 1px solid {{if .HasToken}}#b5dcba{{else}}#f6cac5{{end}}; }
dl { display: grid; grid-template-columns: max-content 1fr; gap: 4px 16px; margin: 16px 0; }
dt { font-weight: 600; color: #555; }
dd { margin: 0; }
button { background: #0064d2; color: white; border: 0; padding: 10px 16px; border-radius: 4px; cursor: pointer; font-size: 14px; }
button.danger { background: #c12f2f; }
button:hover { filter: brightness(1.1); }
form { display: inline-block; margin-right: 8px; }
.env { font-family: ui-monospace, monospace; font-size: 12px; color: #666; word-break: break-all; }
.footer { margin-top: 32px; color: #888; font-size: 12px; border-top: 1px solid #eee; padding-top: 12px; }
</style>
</head>
<body>
<h1>eBay MCP — Auth</h1>
<div class="status">
{{if .HasToken}}
<strong>✓ Refresh token present.</strong> The MCP server is fully operational.
<dl>
<dt>Obtained</dt><dd>{{.ObtainedAt}}</dd>
<dt>Refresh expires</dt><dd>{{.ExpiresAt}}</dd>
<dt>Scopes</dt><dd class="env">{{.Scopes}}</dd>
</dl>
{{else}}
<strong>✗ No refresh token stored.</strong> Sign in with eBay to enable Sell API calls.
Without a refresh token, only public Browse API calls (search, item lookup) will work.
{{end}}
</div>
<div style="margin-top:24px">
<form method="POST" action="/auth/login">
<button type="submit">{{if .HasToken}}Re-authenticate{{else}}Sign in with eBay{{end}}</button>
</form>
{{if .HasToken}}
<form method="POST" action="/auth/logout" onsubmit="return confirm('Clear the stored refresh token?')">
<button type="submit" class="danger">Clear token</button>
</form>
{{end}}
</div>
<p class="footer">
Environment: <span class="env">{{.Env}}</span> · Client ID: <span class="env">{{.ClientIDMasked}}</span> · RuName: <span class="env">{{.RuName}}</span>
</p>
</body>
</html>
`

var statusTemplate = template.Must(template.New("status").Parse(statusTpl))

func authStatusPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/auth" && r.URL.Path != "/auth/" {
		http.NotFound(w, r)
		return
	}
	cfg := loadEnv()
	data := globalTokenStore.Get()
	page := struct {
		HasToken       bool
		ObtainedAt     string
		ExpiresAt      string
		Scopes         string
		Env            string
		ClientIDMasked string
		RuName         string
	}{
		Env:            envOr("EBAY_ENV", "production"),
		ClientIDMasked: maskMiddle(cfg.ClientID, 6, 4),
		RuName:         cfg.RedirectURI,
	}
	if data != nil && data.RefreshToken != "" {
		page.HasToken = true
		page.ObtainedAt = data.ObtainedAt.Format(time.RFC1123)
		if !data.RefreshExpiresAt.IsZero() {
			page.ExpiresAt = data.RefreshExpiresAt.Format(time.RFC1123) +
				fmt.Sprintf(" — %s from now", durationUntil(data.RefreshExpiresAt))
		} else {
			page.ExpiresAt = "unknown"
		}
		page.Scopes = data.Scope
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = statusTemplate.Execute(w, page)
}

func authLoginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg := loadEnv()
	if cfg.ClientID == "" || cfg.ClientSec == "" || cfg.RedirectURI == "" {
		http.Error(w, "server not configured — EBAY_CLIENT_ID, EBAY_CLIENT_SECRET, EBAY_REDIRECT_URI must all be set", http.StatusInternalServerError)
		return
	}
	scopes := envOr("EBAY_SCOPES",
		"https://api.ebay.com/oauth/api_scope/sell.inventory "+
			"https://api.ebay.com/oauth/api_scope/sell.account")

	state, err := randomToken(24)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	secure := r.TLS != nil || strings.HasPrefix(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "ebay_oauth_state",
		Value:    state,
		MaxAge:   600,
		Path:     "/auth",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})

	q := url.Values{}
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", scopes)
	q.Set("state", state)
	http.Redirect(w, r, cfg.SignInHost+"/oauth2/authorize?"+q.Encode(), http.StatusFound)
}

// authCallbackHandler is the OAuth redirect destination. Intentionally NOT wrapped
// in basic auth — eBay's consent page redirects the user's browser here directly.
// CSRF protection is provided via the `state` cookie set in authLoginHandler.
func authCallbackHandler(w http.ResponseWriter, r *http.Request) {
	if errStr := r.URL.Query().Get("error"); errStr != "" {
		http.Error(w,
			"eBay rejected the authorization: "+errStr+" "+r.URL.Query().Get("error_description"),
			http.StatusBadRequest)
		return
	}
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" {
		http.Error(w, "missing code parameter", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie("ebay_oauth_state")
	if err != nil || cookie.Value == "" ||
		subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		http.Error(w,
			"state mismatch — possible CSRF or expired session. Start over from /auth.",
			http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "ebay_oauth_state", MaxAge: -1, Path: "/auth"})

	if dec, derr := url.QueryUnescape(code); derr == nil {
		code = dec
	}
	cfg := loadEnv()
	tok, err := exchangeCode(cfg, code)
	if err != nil {
		http.Error(w, "code exchange failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	now := time.Now()
	data := &tokenData{
		RefreshToken: tok.RefreshToken,
		Scope:        tok.Scope,
		ObtainedAt:   now,
	}
	if tok.RefreshExpiresIn > 0 {
		data.RefreshExpiresAt = now.Add(time.Duration(tok.RefreshExpiresIn) * time.Second)
	}
	if err := globalTokenStore.Save(data); err != nil {
		log.Printf("ebay-mcp: token save failed: %v", err)
		http.Error(w, "token save failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	log.Printf("ebay-mcp: refresh token saved (expires %s)", data.RefreshExpiresAt.Format(time.RFC3339))
	http.Redirect(w, r, "/auth", http.StatusFound)
}

func authLogoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := globalTokenStore.Clear(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/auth", http.StatusFound)
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func maskMiddle(s string, keepLeft, keepRight int) string {
	if len(s) <= keepLeft+keepRight {
		return s
	}
	return s[:keepLeft] + strings.Repeat("*", len(s)-keepLeft-keepRight) + s[len(s)-keepRight:]
}

func durationUntil(t time.Time) string {
	d := time.Until(t)
	if d <= 0 {
		return "EXPIRED"
	}
	days := int(d.Hours()) / 24
	if days > 60 {
		return fmt.Sprintf("~%d months", days/30)
	}
	if days > 0 {
		return fmt.Sprintf("%d days", days)
	}
	return d.Truncate(time.Minute).String()
}
