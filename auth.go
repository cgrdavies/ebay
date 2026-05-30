package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"strings"
)

func runAuth(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay auth <login|token|status>")
	}
	switch args[0] {
	case "login":
		return authLogin(args[1:])
	case "token":
		return authToken(args[1:])
	case "status":
		return authStatus()
	default:
		return fmt.Errorf("unknown auth subcommand: %s", args[0])
	}
}

func authLogin(args []string) error {
	cfg := loadEnv()
	if cfg.ClientID == "" || cfg.ClientSec == "" || cfg.RedirectURI == "" {
		return fmt.Errorf("EBAY_CLIENT_ID, EBAY_CLIENT_SECRET, and EBAY_REDIRECT_URI (RuName) must be set")
	}
	scopes := os.Getenv("EBAY_SCOPES")
	if scopes == "" {
		scopes = "https://api.ebay.com/oauth/api_scope/sell.inventory"
	}

	q := url.Values{}
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", scopes)
	authURL := cfg.SignInHost + "/oauth2/authorize?" + q.Encode()

	fmt.Println("Open this URL in a browser, sign in with the eBay seller account,")
	fmt.Println("and approve the scopes. You'll be redirected to your RuName destination")
	fmt.Println("with a ?code=... query parameter. Paste that code below.")
	fmt.Println()
	fmt.Println(authURL)
	fmt.Println()
	fmt.Print("Paste the 'code' value here: ")

	r := bufio.NewReader(os.Stdin)
	line, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	code := strings.TrimSpace(line)
	// eBay URL-encodes the code in the redirect query; decode if needed.
	if dec, derr := url.QueryUnescape(code); derr == nil {
		code = dec
	}

	tok, err := exchangeCode(cfg, code)
	if err != nil {
		return err
	}
	fmt.Println()
	fmt.Println("Success. Save these to your shell (e.g. ~/.zshenv):")
	fmt.Println()
	fmt.Printf("  export EBAY_REFRESH_TOKEN='%s'\n", tok.RefreshToken)
	fmt.Println()
	fmt.Printf("  # refresh token expires in ~%d days; access token in %d seconds\n",
		tok.RefreshExpiresIn/86400, tok.ExpiresIn)
	return nil
}

func authToken(args []string) error {
	cfg := loadEnv()
	user := cfg.RefreshTok != ""
	for _, a := range args {
		if a == "--app" {
			user = false
		}
		if a == "--user" {
			user = true
		}
	}
	if user {
		t, err := userToken(cfg, "")
		if err != nil {
			return err
		}
		fmt.Println(t.AccessToken)
		return nil
	}
	t, err := applicationToken(cfg, "")
	if err != nil {
		return err
	}
	fmt.Println(t.AccessToken)
	return nil
}

func authStatus() error {
	cfg := loadEnv()
	env := os.Getenv("EBAY_ENV")
	if env == "" {
		env = "production"
	}
	fmt.Printf("Environment:       %s\n", env)
	fmt.Printf("API host:          %s\n", cfg.APIHost)
	fmt.Printf("Marketplace:       %s\n", cfg.Marketplace)
	fmt.Printf("Client ID set:     %v\n", cfg.ClientID != "")
	fmt.Printf("Client secret set: %v\n", cfg.ClientSec != "")
	fmt.Printf("Redirect URI set:  %v\n", cfg.RedirectURI != "")
	fmt.Printf("Refresh token set: %v\n", cfg.RefreshTok != "")
	fmt.Println()
	if cfg.ClientID != "" && cfg.ClientSec != "" {
		if _, err := applicationToken(cfg, ""); err == nil {
			fmt.Println("Application token: OK")
		} else {
			fmt.Printf("Application token: FAILED (%v)\n", err)
		}
	}
	if cfg.RefreshTok != "" {
		if _, err := userToken(cfg, ""); err == nil {
			fmt.Println("User token:        OK")
		} else {
			fmt.Printf("User token:        FAILED (%v)\n", err)
		}
	}
	return nil
}
