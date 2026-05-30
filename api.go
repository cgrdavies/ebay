package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// loadConfigFile reads ~/.config/ebay/env (override with $EBAY_CONFIG) and sets
// any variables that aren't already in the environment. Format is shell-style:
// KEY=VALUE or 'export KEY=VALUE' per line; blank lines and '#' comments ignored.
func loadConfigFile() {
	path := os.Getenv("EBAY_CONFIG")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		path = filepath.Join(home, ".config", "ebay", "env")
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if n := len(val); n >= 2 && (val[0] == '"' && val[n-1] == '"' || val[0] == '\'' && val[n-1] == '\'') {
			val = val[1 : n-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, val)
		}
	}
}

type envConfig struct {
	APIHost     string
	AuthHost    string
	SignInHost  string
	ClientID    string
	ClientSec   string
	RedirectURI string
	RefreshTok  string
	Marketplace string
}

func loadEnv() envConfig {
	env := strings.ToLower(os.Getenv("EBAY_ENV"))
	c := envConfig{
		ClientID:    os.Getenv("EBAY_CLIENT_ID"),
		ClientSec:   os.Getenv("EBAY_CLIENT_SECRET"),
		RedirectURI: os.Getenv("EBAY_REDIRECT_URI"),
		RefreshTok:  os.Getenv("EBAY_REFRESH_TOKEN"),
		Marketplace: envOr("EBAY_MARKETPLACE", "EBAY_US"),
	}
	if env == "sandbox" {
		c.APIHost = "https://api.sandbox.ebay.com"
		c.AuthHost = "https://api.sandbox.ebay.com"
		c.SignInHost = "https://auth.sandbox.ebay.com"
	} else {
		c.APIHost = "https://api.ebay.com"
		c.AuthHost = "https://api.ebay.com"
		c.SignInHost = "https://auth.ebay.com"
	}
	// MCP mode: the persisted token store wins over any env-provided refresh token.
	if d := globalTokenStore.Get(); d != nil && d.RefreshToken != "" {
		c.RefreshTok = d.RefreshToken
	}
	return c
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

type tokenResp struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token,omitempty"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshExpiresIn int    `json:"refresh_token_expires_in,omitempty"`
	TokenType        string `json:"token_type"`
	Scope            string `json:"scope,omitempty"`
	Error            string `json:"error,omitempty"`
	ErrorDesc        string `json:"error_description,omitempty"`
}

// applicationToken: client_credentials flow (public Browse API access).
func applicationToken(cfg envConfig, scopes string) (*tokenResp, error) {
	if scopes == "" {
		scopes = "https://api.ebay.com/oauth/api_scope"
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("scope", scopes)
	return postToken(cfg, form)
}

// userToken: exchange a refresh_token for an access_token.
func userToken(cfg envConfig, scopes string) (*tokenResp, error) {
	if cfg.RefreshTok == "" {
		return nil, fmt.Errorf("EBAY_REFRESH_TOKEN is not set — run 'ebay auth login' first")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", cfg.RefreshTok)
	if scopes != "" {
		form.Set("scope", scopes)
	}
	return postToken(cfg, form)
}

// exchangeCode: trades an authorization code for access+refresh tokens.
func exchangeCode(cfg envConfig, code string) (*tokenResp, error) {
	if cfg.RedirectURI == "" {
		return nil, fmt.Errorf("EBAY_REDIRECT_URI (RuName) is required to exchange the auth code")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", cfg.RedirectURI)
	return postToken(cfg, form)
}

func postToken(cfg envConfig, form url.Values) (*tokenResp, error) {
	if cfg.ClientID == "" || cfg.ClientSec == "" {
		return nil, fmt.Errorf("EBAY_CLIENT_ID and EBAY_CLIENT_SECRET must be set")
	}
	req, err := http.NewRequest("POST",
		cfg.AuthHost+"/identity/v1/oauth2/token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(cfg.ClientID, cfg.ClientSec)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var t tokenResp
	if jerr := json.Unmarshal(body, &t); jerr != nil {
		return nil, fmt.Errorf("token response parse: %w (status %d, body %s)", jerr, resp.StatusCode, string(body))
	}
	if resp.StatusCode >= 400 || t.Error != "" {
		return nil, fmt.Errorf("token request failed (%d): %s %s", resp.StatusCode, t.Error, t.ErrorDesc)
	}
	return &t, nil
}

// apiCall issues an authed request to the eBay REST API and returns raw body.
// If 'user' is true it uses the user token (refresh_token); otherwise an application token.
func apiCall(user bool, method, path string, body io.Reader, extraHeaders map[string]string) ([]byte, int, error) {
	cfg := loadEnv()
	var tok string
	if user {
		t, err := userToken(cfg, "")
		if err != nil {
			return nil, 0, err
		}
		tok = t.AccessToken
	} else {
		t, err := applicationToken(cfg, "")
		if err != nil {
			return nil, 0, err
		}
		tok = t.AccessToken
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	req, err := http.NewRequest(method, cfg.APIHost+path, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Language", "en-US")
	req.Header.Set("X-EBAY-C-MARKETPLACE-ID", cfg.Marketplace)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return b, resp.StatusCode, nil
}

// emit writes the body as-is to stdout; if it parses as JSON, pretty-prints it.
func emit(body []byte) error {
	if len(body) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(body, &v); err == nil {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	_, err := os.Stdout.Write(body)
	return err
}

// readBody returns a body reader from --file <path> or stdin (if stdin is a pipe).
func readBody(fileFlag string) (io.Reader, error) {
	if fileFlag != "" {
		f, err := os.Open(fileFlag)
		if err != nil {
			return nil, err
		}
		return f, nil
	}
	fi, _ := os.Stdin.Stat()
	if (fi.Mode() & os.ModeCharDevice) == 0 {
		buf, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, err
		}
		return bytes.NewReader(buf), nil
	}
	return nil, fmt.Errorf("no request body provided — pass --file <path> or pipe JSON on stdin")
}

// httpError returns a readable error when an API call fails.
func httpError(status int, body []byte) error {
	return fmt.Errorf("eBay API returned %d: %s", status, strings.TrimSpace(string(body)))
}

// reorderArgs moves flag-prefixed tokens to the front so stdlib flag.Parse works
// when positional arguments come before flags. boolFlags names flags that do NOT
// consume the following token as a value (long form without leading dashes).
func reorderArgs(args []string, boolFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") || boolFlags[name] {
			continue
		}
		if i+1 < len(args) {
			flags = append(flags, args[i+1])
			i++
		}
	}
	return append(flags, pos...)
}
