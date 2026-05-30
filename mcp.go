package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func runMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	listen := fs.String("listen", envOr("MCP_LISTEN", ":8080"), "listen address (host:port)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tokenPath := envOr("EBAY_TOKEN_FILE", "/data/ebay-token.json")
	globalTokenStore = newTokenStore(tokenPath)
	if err := globalTokenStore.Load(); err != nil {
		log.Printf("ebay-mcp: token store load warning (%s): %v", tokenPath, err)
	} else if d := globalTokenStore.Get(); d != nil {
		log.Printf("ebay-mcp: loaded refresh token from %s (obtained %s)",
			tokenPath, d.ObtainedAt.Format(time.RFC3339))
	} else {
		log.Printf("ebay-mcp: no stored refresh token at %s — visit /auth to sign in", tokenPath)
	}

	s := server.NewMCPServer(
		"ebay",
		"0.1.0",
		server.WithToolCapabilities(false),
	)
	registerEbayTools(s)
	mcpHandler := server.NewStreamableHTTPServer(s)

	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpBearerAuth(mcpHandler))
	mux.Handle("/mcp/", mcpBearerAuth(mcpHandler))

	mux.HandleFunc("/auth", adminBasicAuth(authStatusPage))
	mux.HandleFunc("/auth/login", adminBasicAuth(authLoginHandler))
	mux.HandleFunc("/auth/logout", adminBasicAuth(authLogoutHandler))
	mux.HandleFunc("/auth/callback", authCallbackHandler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok"))
	})

	if os.Getenv("MCP_AUTH_TOKEN") == "" {
		log.Printf("ebay-mcp: WARNING MCP_AUTH_TOKEN not set — /mcp is open to anyone who can reach the network")
	} else {
		log.Printf("ebay-mcp: /mcp bearer auth enabled")
	}
	if os.Getenv("ADMIN_TOKEN") == "" {
		log.Printf("ebay-mcp: WARNING ADMIN_TOKEN not set — /auth UI is disabled")
	} else {
		log.Printf("ebay-mcp: /auth basic auth enabled (user 'admin')")
	}

	log.Printf("ebay-mcp listening on %s", *listen)
	return http.ListenAndServe(*listen, mux)
}

func registerEbayTools(s *server.MCPServer) {
	s.AddTool(mcp.NewTool("ebay_search",
		mcp.WithDescription("Search eBay listings via Browse API item_summary/search."),
		mcp.WithString("query", mcp.Required(), mcp.Description("Search query string")),
		mcp.WithNumber("limit", mcp.Description("Max results (1-200, default 25)")),
		mcp.WithNumber("offset", mcp.Description("Pagination offset (default 0)")),
		mcp.WithString("sort", mcp.Description("Sort order: 'price', '-price', 'newlyListed', 'endingSoonest', etc.")),
		mcp.WithString("filter", mcp.Description("eBay filter grammar, e.g. 'conditionIds:{1000},price:[10..50]'")),
		mcp.WithString("category", mcp.Description("category_ids to restrict to")),
		mcp.WithString("aspect", mcp.Description("aspect_filter, e.g. 'categoryId:9355,Brand:{Apple|Samsung}'")),
	), handleSearch)

	s.AddTool(mcp.NewTool("ebay_item",
		mcp.WithDescription("Get full item detail via Browse API."),
		mcp.WithString("item_id", mcp.Required(), mcp.Description("eBay item ID, e.g. 'v1|123456789012|0'")),
	), handleItem)

	s.AddTool(mcp.NewTool("ebay_inventory_list",
		mcp.WithDescription("List seller inventory items (requires user token)."),
		mcp.WithNumber("limit", mcp.Description("Results per page (1-200, default 50)")),
		mcp.WithNumber("offset", mcp.Description("Pagination offset")),
	), handleInventoryList)

	s.AddTool(mcp.NewTool("ebay_inventory_get",
		mcp.WithDescription("Get an inventory item by SKU."),
		mcp.WithString("sku", mcp.Required()),
	), handleInventoryGet)

	s.AddTool(mcp.NewTool("ebay_inventory_put",
		mcp.WithDescription("Create or replace an inventory item. 'body' is a JSON string of the eBay inventory_item resource."),
		mcp.WithString("sku", mcp.Required()),
		mcp.WithString("body", mcp.Required(), mcp.Description("JSON-stringified inventory_item body")),
	), handleInventoryPut)

	s.AddTool(mcp.NewTool("ebay_inventory_delete",
		mcp.WithDescription("Delete an inventory item by SKU."),
		mcp.WithString("sku", mcp.Required()),
	), handleInventoryDelete)

	s.AddTool(mcp.NewTool("ebay_offer_list",
		mcp.WithDescription("List offers for a SKU."),
		mcp.WithString("sku", mcp.Required()),
		mcp.WithNumber("limit", mcp.Description("Results per page (default 50)")),
		mcp.WithNumber("offset", mcp.Description("Pagination offset")),
	), handleOfferList)

	s.AddTool(mcp.NewTool("ebay_offer_get",
		mcp.WithDescription("Get an offer by ID."),
		mcp.WithString("offer_id", mcp.Required()),
	), handleOfferGet)

	s.AddTool(mcp.NewTool("ebay_offer_create",
		mcp.WithDescription("Create an offer. 'body' is a JSON string of the eBay offer resource."),
		mcp.WithString("body", mcp.Required(), mcp.Description("JSON-stringified offer body")),
	), handleOfferCreate)

	s.AddTool(mcp.NewTool("ebay_offer_publish",
		mcp.WithDescription("Publish an offer to create a live listing."),
		mcp.WithString("offer_id", mcp.Required()),
	), handleOfferPublish)

	s.AddTool(mcp.NewTool("ebay_offer_withdraw",
		mcp.WithDescription("Withdraw (end) a published offer."),
		mcp.WithString("offer_id", mcp.Required()),
	), handleOfferWithdraw)

	s.AddTool(mcp.NewTool("ebay_offer_delete",
		mcp.WithDescription("Delete an unpublished offer."),
		mcp.WithString("offer_id", mcp.Required()),
	), handleOfferDelete)

	s.AddTool(mcp.NewTool("ebay_raw",
		mcp.WithDescription("Call any eBay REST endpoint with an authenticated token. Use for endpoints not covered by other tools (account/policies, fulfillment, analytics, etc.)."),
		mcp.WithString("method", mcp.Required(), mcp.Description("HTTP method: GET/POST/PUT/DELETE")),
		mcp.WithString("path", mcp.Required(), mcp.Description("API path, e.g. '/sell/account/v1/fulfillment_policy?marketplace_id=EBAY_US'")),
		mcp.WithString("body", mcp.Description("JSON-stringified body (ignored for GET/DELETE/HEAD)")),
		mcp.WithBoolean("use_app_token", mcp.Description("Use application (client_credentials) token instead of user token. Default false.")),
	), handleRaw)
}

func toolResult(body []byte, status int, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status >= 400 {
		return mcp.NewToolResultError(fmt.Sprintf("eBay API %d: %s", status, string(body))), nil
	}
	if len(body) == 0 {
		return mcp.NewToolResultText(fmt.Sprintf("OK (%d)", status)), nil
	}
	return mcp.NewToolResultText(string(body)), nil
}

func handleSearch(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := req.GetArguments()
	q := argString(a, "query", "")
	if q == "" {
		return mcp.NewToolResultError("query is required"), nil
	}
	params := url.Values{}
	params.Set("q", q)
	if v := argInt(a, "limit", 25); v > 0 {
		params.Set("limit", fmt.Sprint(v))
	}
	if v := argInt(a, "offset", 0); v > 0 {
		params.Set("offset", fmt.Sprint(v))
	}
	if v := argString(a, "sort", ""); v != "" {
		params.Set("sort", v)
	}
	if v := argString(a, "filter", ""); v != "" {
		params.Set("filter", v)
	}
	if v := argString(a, "category", ""); v != "" {
		params.Set("category_ids", v)
	}
	if v := argString(a, "aspect", ""); v != "" {
		params.Set("aspect_filter", v)
	}
	body, status, err := apiCall(false, "GET", "/buy/browse/v1/item_summary/search?"+params.Encode(), nil, nil)
	return toolResult(body, status, err)
}

func handleItem(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id := argString(req.GetArguments(), "item_id", "")
	if id == "" {
		return mcp.NewToolResultError("item_id is required"), nil
	}
	body, status, err := apiCall(false, "GET", "/buy/browse/v1/item/"+url.PathEscape(id), nil, nil)
	return toolResult(body, status, err)
}

func handleInventoryList(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := req.GetArguments()
	params := url.Values{}
	params.Set("limit", fmt.Sprint(argInt(a, "limit", 50)))
	if v := argInt(a, "offset", 0); v > 0 {
		params.Set("offset", fmt.Sprint(v))
	}
	body, status, err := apiCall(true, "GET", "/sell/inventory/v1/inventory_item?"+params.Encode(), nil, nil)
	return toolResult(body, status, err)
}

func handleInventoryGet(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sku := argString(req.GetArguments(), "sku", "")
	if sku == "" {
		return mcp.NewToolResultError("sku is required"), nil
	}
	body, status, err := apiCall(true, "GET", "/sell/inventory/v1/inventory_item/"+url.PathEscape(sku), nil, nil)
	return toolResult(body, status, err)
}

func handleInventoryPut(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := req.GetArguments()
	sku := argString(a, "sku", "")
	body := argString(a, "body", "")
	if sku == "" || body == "" {
		return mcp.NewToolResultError("sku and body are required"), nil
	}
	resp, status, err := apiCall(true, "PUT", "/sell/inventory/v1/inventory_item/"+url.PathEscape(sku), strings.NewReader(body), nil)
	return toolResult(resp, status, err)
}

func handleInventoryDelete(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sku := argString(req.GetArguments(), "sku", "")
	if sku == "" {
		return mcp.NewToolResultError("sku is required"), nil
	}
	resp, status, err := apiCall(true, "DELETE", "/sell/inventory/v1/inventory_item/"+url.PathEscape(sku), nil, nil)
	return toolResult(resp, status, err)
}

func handleOfferList(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := req.GetArguments()
	sku := argString(a, "sku", "")
	if sku == "" {
		return mcp.NewToolResultError("sku is required"), nil
	}
	params := url.Values{}
	params.Set("sku", sku)
	params.Set("limit", fmt.Sprint(argInt(a, "limit", 50)))
	if v := argInt(a, "offset", 0); v > 0 {
		params.Set("offset", fmt.Sprint(v))
	}
	body, status, err := apiCall(true, "GET", "/sell/inventory/v1/offer?"+params.Encode(), nil, nil)
	return toolResult(body, status, err)
}

func handleOfferGet(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id := argString(req.GetArguments(), "offer_id", "")
	if id == "" {
		return mcp.NewToolResultError("offer_id is required"), nil
	}
	body, status, err := apiCall(true, "GET", "/sell/inventory/v1/offer/"+url.PathEscape(id), nil, nil)
	return toolResult(body, status, err)
}

func handleOfferCreate(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	body := argString(req.GetArguments(), "body", "")
	if body == "" {
		return mcp.NewToolResultError("body is required"), nil
	}
	resp, status, err := apiCall(true, "POST", "/sell/inventory/v1/offer", strings.NewReader(body), nil)
	return toolResult(resp, status, err)
}

func handleOfferPublish(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id := argString(req.GetArguments(), "offer_id", "")
	if id == "" {
		return mcp.NewToolResultError("offer_id is required"), nil
	}
	resp, status, err := apiCall(true, "POST", "/sell/inventory/v1/offer/"+url.PathEscape(id)+"/publish", strings.NewReader(""), nil)
	return toolResult(resp, status, err)
}

func handleOfferWithdraw(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id := argString(req.GetArguments(), "offer_id", "")
	if id == "" {
		return mcp.NewToolResultError("offer_id is required"), nil
	}
	resp, status, err := apiCall(true, "POST", "/sell/inventory/v1/offer/"+url.PathEscape(id)+"/withdraw", strings.NewReader(""), nil)
	return toolResult(resp, status, err)
}

func handleOfferDelete(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id := argString(req.GetArguments(), "offer_id", "")
	if id == "" {
		return mcp.NewToolResultError("offer_id is required"), nil
	}
	resp, status, err := apiCall(true, "DELETE", "/sell/inventory/v1/offer/"+url.PathEscape(id), nil, nil)
	return toolResult(resp, status, err)
}

func handleRaw(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a := req.GetArguments()
	method := strings.ToUpper(argString(a, "method", ""))
	path := argString(a, "path", "")
	if method == "" || path == "" {
		return mcp.NewToolResultError("method and path are required"), nil
	}
	useApp := argBool(a, "use_app_token", false)
	var body io.Reader
	if b := argString(a, "body", ""); b != "" && method != "GET" && method != "DELETE" && method != "HEAD" {
		body = strings.NewReader(b)
	}
	resp, status, err := apiCall(!useApp, method, path, body, nil)
	return toolResult(resp, status, err)
}

func argString(m map[string]any, k, def string) string {
	if v, ok := m[k]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return def
}

func argInt(m map[string]any, k string, def int) int {
	if v, ok := m[k]; ok {
		switch x := v.(type) {
		case float64:
			return int(x)
		case int:
			return x
		case json.Number:
			i, _ := x.Int64()
			return int(i)
		}
	}
	return def
}

func argBool(m map[string]any, k string, def bool) bool {
	if v, ok := m[k]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}
