//go:build windows

package main

import "testing"

func TestExtractHost(t *testing.T) {
	cases := map[string]string{
		"http://118.196.53.240:8005/":  "118.196.53.240",
		"https://example.com":          "example.com",
		"http://example.com/path?q=1":  "example.com",
		"example.com:8005":             "example.com",
		"example.com/":                 "example.com",
		"example.com/path/to":          "example.com",
		"  www.example.com  ":          "www.example.com",
		"118.196.53.240":               "118.196.53.240",
		"[::1]:80":                     "::1",
		"http://Example.COM:8080/Page": "Example.COM",
		"HTTP://118.196.53.240:8005/":  "118.196.53.240",
	}
	for in, want := range cases {
		if got := extractHost(in); got != want {
			t.Errorf("extractHost(%q) = %q, want %q", in, got, want)
		}
	}
}
