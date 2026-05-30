package main

import (
	"flag"
	"fmt"
	"strings"
)

func runRaw(args []string) error {
	fs := flag.NewFlagSet("raw", flag.ContinueOnError)
	file := fs.String("file", "", "JSON body file (default: stdin, unused for GET/DELETE)")
	useApp := fs.Bool("app", false, "use an application (client_credentials) token instead of user token")
	if err := fs.Parse(reorderArgs(args, map[string]bool{"app": true})); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) < 2 {
		return fmt.Errorf("usage: ebay raw [--app] [--file body.json] <METHOD> <path>")
	}
	method := strings.ToUpper(rest[0])
	path := rest[1]

	var body interface{ Read(p []byte) (int, error) }
	if method != "GET" && method != "DELETE" && method != "HEAD" {
		r, err := readBody(*file)
		if err != nil {
			return err
		}
		body = r
	}
	resp, status, err := apiCall(!*useApp, method, path, body, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return httpError(status, resp)
	}
	return emit(resp)
}
