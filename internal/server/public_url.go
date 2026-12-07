package server

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ParsePublicURL checks a server's public URL, as agora serve --public-url
// takes it, and returns it as the server carries it in Agora-URL: http:// or
// https://, the host in lower case, and the port, if any, without a final /.
func ParsePublicURL(s string) (string, error) {
	if strings.ContainsAny(s, "?#") {
		return "", errors.New("want http:// or https://, a host, and a port, without a query or a fragment")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", errors.New("want an absolute URL, such as http://100.64.0.1:7777 or https://agora.example")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("want an http:// or https:// URL, such as http://100.64.0.1:7777 or https://agora.example")
	}
	if u.Opaque != "" || u.Hostname() == "" {
		return "", errors.New("want a host after " + u.Scheme + "://")
	}
	if u.User != nil {
		return "", errors.New("want no user in the URL")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("want no path: the pages' addresses start at /")
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", errors.New("want a port from 1 to 65535")
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("want a port after the colon that follows the host")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// publicURL is a server's public URL, in the parts that requests are
// checked against.
type publicURL struct {
	// url is the URL as Agora-URL carries it, empty without one.
	url string
	// host is its host's name, without a port or brackets.
	host string
	// origin is its origin as browsers send it, without a default port.
	origin string
}

// newPublicURL returns the parts of the public URL s, which ParsePublicURL
// returned, or of none if s is empty.
func newPublicURL(s string) publicURL {
	u, err := url.Parse(s)
	if s == "" || err != nil {
		return publicURL{}
	}
	origin := s
	switch {
	case u.Scheme == "http" && u.Port() == "80", u.Scheme == "https" && u.Port() == "443":
		origin = strings.TrimSuffix(s, ":"+u.Port())
	}
	return publicURL{url: s, host: strings.ToLower(u.Hostname()), origin: origin}
}

// allows reports whether a request's Host, with or without a port, names
// the public URL's host.
func (p publicURL) allows(host string) bool {
	if p.host == "" {
		return false
	}
	h := host
	if hh, _, err := net.SplitHostPort(host); err == nil {
		h = hh
	}
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	return strings.EqualFold(strings.TrimSuffix(h, "."), strings.TrimSuffix(p.host, "."))
}

// sentFrom reports whether a request's Origin is the public URL's origin.
func (p publicURL) sentFrom(origin string) bool {
	return p.url != "" && (strings.EqualFold(origin, p.origin) || strings.EqualFold(origin, p.url))
}
