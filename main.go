package main

import (
	"fmt"
	"os"
)

const usage = `ebay — CLI for the eBay Buy/Sell APIs

Usage:
  ebay auth login              Interactive OAuth flow; prints a refresh token to export
  ebay auth token              Print a currently-valid application or user access token
  ebay auth status             Show which credentials are configured and env target

  ebay search <query> [flags]  Browse API item_summary/search
  ebay item <item-id>          Browse API item detail

  ebay inventory list [flags]  List inventory items
  ebay inventory get <sku>     Get inventory item
  ebay inventory put <sku>     Create/replace inventory item (body from stdin or --file)
  ebay inventory delete <sku>  Delete inventory item

  ebay offer list --sku <sku>  List offers for a SKU
  ebay offer get <offer-id>    Get an offer
  ebay offer create            Create an offer (body from stdin or --file)
  ebay offer publish <id>      Publish an offer (creates listing)
  ebay offer withdraw <id>     End/withdraw a published offer
  ebay offer delete <id>       Delete an unpublished offer

  ebay raw <METHOD> <path>     Call any eBay API path with an authed token

  ebay mcp [--listen :8080]    Serve the eBay API as an MCP server over Streamable HTTP

Environment:
  EBAY_ENV            "production" (default) or "sandbox"
  EBAY_CLIENT_ID      OAuth client ID (AppID)
  EBAY_CLIENT_SECRET  OAuth client secret (CertID)
  EBAY_REDIRECT_URI   RuName (required for 'auth login')
  EBAY_REFRESH_TOKEN  User refresh token (required for sell-scope calls)
  EBAY_SCOPES         Space-separated scopes for 'auth login' (default: sell.inventory)
  EBAY_MARKETPLACE    X-EBAY-C-MARKETPLACE-ID (default: EBAY_US)
  EBAY_CONFIG         Path to a file of shell-style exports to auto-load (default: ~/.config/ebay/env)
  MCP_LISTEN          Listen address for 'ebay mcp' (default: :8080)
  MCP_AUTH_TOKEN      Bearer token required on Authorization header when serving MCP

Flags:
  --json   Emit raw JSON (default for most commands)
  --file   Read JSON body from file (put/create)
  -h       Show command help
`

func main() {
	loadConfigFile()
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "-h", "--help", "help":
		fmt.Fprint(os.Stdout, usage)
	case "auth":
		err = runAuth(args)
	case "search":
		err = runSearch(args)
	case "item":
		err = runItem(args)
	case "inventory":
		err = runInventory(args)
	case "offer":
		err = runOffer(args)
	case "raw":
		err = runRaw(args)
	case "mcp":
		err = runMCP(args)
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
