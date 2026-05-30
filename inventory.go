package main

import (
	"flag"
	"fmt"
	"net/url"
)

func runInventory(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay inventory <list|get|put|delete> ...")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "list":
		return inventoryList(rest)
	case "get":
		return inventoryGet(rest)
	case "put":
		return inventoryPut(rest)
	case "delete":
		return inventoryDelete(rest)
	default:
		return fmt.Errorf("unknown inventory subcommand: %s", sub)
	}
}

func inventoryList(args []string) error {
	fs := flag.NewFlagSet("inventory list", flag.ContinueOnError)
	limit := fs.Int("limit", 50, "results per page (1-200)")
	offset := fs.Int("offset", 0, "pagination offset")
	if err := fs.Parse(args); err != nil {
		return err
	}
	q := url.Values{}
	q.Set("limit", fmt.Sprint(*limit))
	if *offset > 0 {
		q.Set("offset", fmt.Sprint(*offset))
	}
	body, status, err := apiCall(true, "GET", "/sell/inventory/v1/inventory_item?"+q.Encode(), nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, body)
	}
	return emit(body)
}

func inventoryGet(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay inventory get <sku>")
	}
	path := "/sell/inventory/v1/inventory_item/" + url.PathEscape(args[0])
	body, status, err := apiCall(true, "GET", path, nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, body)
	}
	return emit(body)
}

func inventoryPut(args []string) error {
	fs := flag.NewFlagSet("inventory put", flag.ContinueOnError)
	file := fs.String("file", "", "JSON body file (default: stdin)")
	if err := fs.Parse(reorderArgs(args, nil)); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return fmt.Errorf("usage: ebay inventory put <sku> [--file body.json | stdin]")
	}
	body, err := readBody(*file)
	if err != nil {
		return err
	}
	path := "/sell/inventory/v1/inventory_item/" + url.PathEscape(rest[0])
	resp, status, err := apiCall(true, "PUT", path, body, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, resp)
	}
	if len(resp) == 0 {
		fmt.Printf("OK (%d)\n", status)
		return nil
	}
	return emit(resp)
}

func inventoryDelete(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay inventory delete <sku>")
	}
	path := "/sell/inventory/v1/inventory_item/" + url.PathEscape(args[0])
	resp, status, err := apiCall(true, "DELETE", path, nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, resp)
	}
	fmt.Printf("OK (%d)\n", status)
	return nil
}
