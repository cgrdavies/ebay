package main

import (
	"flag"
	"fmt"
	"net/url"
	"strings"
)

func runSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	limit := fs.Int("limit", 25, "max results (1-200)")
	offset := fs.Int("offset", 0, "pagination offset")
	sort := fs.String("sort", "", "sort order (e.g. price, -price, newlyListed)")
	filter := fs.String("filter", "", "eBay filter string, e.g. 'conditionIds:{1000|1500},price:[10..50]'")
	category := fs.String("category", "", "category_ids to restrict to")
	aspect := fs.String("aspect", "", "aspect_filter, e.g. 'categoryId:9355,Brand:{Apple|Samsung}'")
	if err := fs.Parse(reorderArgs(args, nil)); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return fmt.Errorf("usage: ebay search <query> [flags]")
	}
	q := url.Values{}
	q.Set("q", strings.Join(rest, " "))
	q.Set("limit", fmt.Sprint(*limit))
	if *offset > 0 {
		q.Set("offset", fmt.Sprint(*offset))
	}
	if *sort != "" {
		q.Set("sort", *sort)
	}
	if *filter != "" {
		q.Set("filter", *filter)
	}
	if *category != "" {
		q.Set("category_ids", *category)
	}
	if *aspect != "" {
		q.Set("aspect_filter", *aspect)
	}
	path := "/buy/browse/v1/item_summary/search?" + q.Encode()
	body, status, err := apiCall(false, "GET", path, nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, body)
	}
	return emit(body)
}

func runItem(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay item <item-id>")
	}
	id := args[0]
	path := "/buy/browse/v1/item/" + url.PathEscape(id)
	body, status, err := apiCall(false, "GET", path, nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, body)
	}
	return emit(body)
}
