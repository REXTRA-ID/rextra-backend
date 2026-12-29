// Package weblink normalizes links that users type into profile and
// portfolio forms, where "github.com/abc" is as common as a full URL.
package weblink

import (
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"
)

// MaxLength is the longest link stored.
const MaxLength = 500

// Normalize trims raw, adds https:// when no scheme is given and checks
// that the result is an http(s) URL with a dotted host. Empty stays empty.
func Normalize(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if utf8.RuneCountInString(v) > MaxLength {
		return "", errors.New("at most 500 characters")
	}
	if !strings.Contains(v, "://") {
		if strings.Contains(strings.SplitN(v, "/", 2)[0], ":") {
			return "", errors.New("must be an http or https link")
		}
		v = "https://" + v
	}
	u, err := url.Parse(v)
	if err != nil || strings.ContainsAny(v, " \t\n") {
		return "", errors.New("must be a valid link")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("must be an http or https link")
	}
	host := u.Hostname()
	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return "", errors.New("must be a valid link")
	}
	return u.String(), nil
}

// Host returns the lowercase host of a normalized link without "www.".
func Host(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
