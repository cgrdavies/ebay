package main

import (
	"flag"
	"fmt"
	"net/url"
	"strings"
)

func runOffer(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay offer <list|get|create|publish|withdraw|delete> ...")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "list":
		return offerList(rest)
	case "get":
		return offerGet(rest)
	case "create":
		return offerCreate(rest)
	case "publish":
		return offerPublish(rest)
	case "withdraw":
		return offerWithdraw(rest)
	case "delete":
		return offerDelete(rest)
	default:
		return fmt.Errorf("unknown offer subcommand: %s", sub)
	}
}

func offerList(args []string) error {
	fs := flag.NewFlagSet("offer list", flag.ContinueOnError)
	sku := fs.String("sku", "", "SKU to list offers for (required)")
	limit := fs.Int("limit", 50, "results per page")
	offset := fs.Int("offset", 0, "pagination offset")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sku == "" {
		return fmt.Errorf("--sku is required")
	}
	q := url.Values{}
	q.Set("sku", *sku)
	q.Set("limit", fmt.Sprint(*limit))
	if *offset > 0 {
		q.Set("offset", fmt.Sprint(*offset))
	}
	body, status, err := apiCall(true, "GET", "/sell/inventory/v1/offer?"+q.Encode(), nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, body)
	}
	return emit(body)
}

func offerGet(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay offer get <offer-id>")
	}
	path := "/sell/inventory/v1/offer/" + url.PathEscape(args[0])
	body, status, err := apiCall(true, "GET", path, nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, body)
	}
	return emit(body)
}

func offerCreate(args []string) error {
	fs := flag.NewFlagSet("offer create", flag.ContinueOnError)
	file := fs.String("file", "", "JSON body file (default: stdin)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	body, err := readBody(*file)
	if err != nil {
		return err
	}
	resp, status, err := apiCall(true, "POST", "/sell/inventory/v1/offer", body, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, resp)
	}
	return emit(resp)
}

func offerPublish(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay offer publish <offer-id>")
	}
	path := "/sell/inventory/v1/offer/" + url.PathEscape(args[0]) + "/publish"
	resp, status, err := apiCall(true, "POST", path, strings.NewReader(""), nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, resp)
	}
	return emit(resp)
}

func offerWithdraw(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay offer withdraw <offer-id>")
	}
	path := "/sell/inventory/v1/offer/" + url.PathEscape(args[0]) + "/withdraw"
	resp, status, err := apiCall(true, "POST", path, strings.NewReader(""), nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, resp)
	}
	return emit(resp)
}

func offerDelete(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ebay offer delete <offer-id>")
	}
	path := "/sell/inventory/v1/offer/" + url.PathEscape(args[0])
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
