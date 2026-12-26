// Copyright 2017 Patrick Fernie
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from cookie_store 0.22.0, src/cookie_store.rs, src/cookie.rs, src/cookie_domain.rs, src/cookie_path.rs,
// src/cookie_expiration.rs and src/utils.rs.

package cookiestore

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/url"
)

// cookie is Cookie of crate cookie_store.
type cookie struct {
	raw      Raw
	path     string
	fromAttr bool   // the header has the path
	domain   string // canonical
	hostOnly bool
	expires  *time.Time // nil at the end of the session
}

// Store is CookieStore. Rust gives its cookies in a random order; here it is the order in which they came. It is not for
// use by several goroutines at once.
type Store struct{ cookies []*cookie }

// Set takes the header Set-Cookie of an answer from u, which is an address of http or https. A cookie that is not valid or
// not for u is an error, and stays away.
func (s *Store) Set(header string, u *url.URL) error {
	raw, err := Parse(header)
	if err != nil {
		return err
	}
	c, err := fromRaw(raw, u)
	if err != nil {
		return err
	}
	now := time.Now()
	for i, old := range s.cookies {
		if old.domain != c.domain || old.path != c.path || old.raw.Name != c.raw.Name {
			continue
		}
		if c.expired(now) && !old.expired(now) {
			old.expires = new(time.Time)
			*old.expires = time.Unix(0, 0).UTC()
			return nil
		}
		if !c.expired(now) {
			s.cookies[i] = c
			return nil
		}
	}
	if c.expired(now) {
		return errors.New("attempted to utilize an Expired Cookie")
	}
	s.cookies = append(s.cookies, c)
	return nil
}

// Header is the value of the header Cookie for a request to u. It is empty if there are none.
func (s *Store) Header(u *url.URL) string {
	var b strings.Builder
	now := time.Now()
	for _, c := range s.cookies {
		if !c.expired(now) && c.matches(u) {
			if b.Len() > 0 {
				b.WriteString("; ")
			}
			b.WriteString(c.raw.Name + "=" + c.raw.Value)
		}
	}
	return b.String()
}

// fromRaw is Cookie::try_from_raw_cookie.
func fromRaw(raw Raw, u *url.URL) (*cookie, error) {
	c := &cookie{raw: raw}
	domain := ""
	if text, ok := raw.domain(); ok {
		if domain, ok = url.DomainToASCII(strings.TrimSpace(text)); !ok {
			return nil, errors.New("unable to parse string as cookie::Cookie")
		}
	}
	host, ok := u.Host()
	if !ok {
		return nil, errors.New("request-uri is not a relative scheme; cannot determine host")
	}
	if c.domain, c.hostOnly = domain, domain == ""; c.hostOnly {
		c.domain = host.String()
	}
	if !c.matchesDomain(u) {
		return nil, errors.New("request-uri does not domain-match the cookie")
	}

	if c.fromAttr = raw.Path != nil && strings.HasPrefix(*raw.Path, "/"); c.fromAttr {
		c.path = *raw.Path
	} else {
		c.path = "/"
		if at := strings.LastIndexByte(u.Path(), '/'); at > 0 && !u.CannotBeABase() {
			c.path = u.Path()[:at]
		}
	}

	switch {
	case raw.MaxAge != nil && *raw.MaxAge == 0:
		epoch := time.Unix(0, 0).UTC()
		c.expires = &epoch
	case raw.MaxAge != nil:
		now := time.Now().UTC()
		last := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
		seconds := min(*raw.MaxAge, last.Unix()-now.Unix())
		end := time.Unix(now.Unix()+seconds, int64(now.Nanosecond())).UTC()
		if end.After(last) {
			end = last
		}
		c.expires = &end
	case raw.Expires != nil:
		c.expires = raw.Expires
	}
	return c, nil
}

// expired is is_expired.
func (c *cookie) expired(now time.Time) bool { return c.expires != nil && !c.expires.After(now) }

func (c *cookie) matches(u *url.URL) bool {
	if u.CannotBeABase() || !c.matchesDomain(u) || c.raw.Secure && !secure(u) || c.raw.HTTPOnly && !strings.HasPrefix(u.Scheme(), "http") {
		return false
	}
	path := u.Path()
	return path == c.path || strings.HasPrefix(path, c.path) && (strings.HasSuffix(c.path, "/") || path[len(c.path)] == '/')
}

func (c *cookie) matchesDomain(u *url.URL) bool {
	host := u.HostStr()
	if !u.HasHost() || c.hostOnly || host == c.domain {
		return u.HasHost() && host == c.domain
	}
	_, err := netip.ParseAddr(host)
	return err != nil && strings.HasSuffix(host, "."+c.domain)
}

// secure is is_secure: TLS, or a server on this machine.
func secure(u *url.URL) bool {
	if u.Scheme() == "https" || u.HostStr() == "localhost" {
		return true
	}
	address, err := netip.ParseAddr(strings.Trim(u.HostStr(), "[]"))
	return err == nil && address.IsLoopback() && !address.Is4In6()
}

const timeFormat = "2006-01-02T15:04:05Z"

// Save writes the cookies that stay after the end of the session.
func (s *Store) Save() ([]byte, error) {
	list := []any{}
	now := time.Now()
	for _, c := range s.cookies {
		if c.expires == nil || c.expired(now) {
			continue
		}
		if y := c.expires.Year(); y < 0 || y > 9999 {
			return nil, fmt.Errorf("the year %d of a cookie cannot be written", y)
		}
		kind := "Suffix"
		if c.hostOnly {
			kind = "HostOnly"
		}
		list = append(list, struct {
			Raw     string            `json:"raw_cookie"`
			Path    [2]any            `json:"path"`
			Domain  map[string]string `json:"domain"`
			Expires map[string]string `json:"expires"`
		}{c.raw.String(), [2]any{c.path, c.fromAttr}, map[string]string{kind: c.domain}, map[string]string{"AtUtc": c.expires.UTC().Format(timeFormat)}})
	}
	text, err := serdejson.Marshal(list)
	return []byte(text), err
}

// Load reads what Save has written, or a Tauri application. Any fault in it is an error.
func Load(data []byte) (*Store, error) {
	var list []stored
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	s, now := &Store{}, time.Now()
next:
	for _, l := range list {
		if c := l.cookie; !c.expired(now) {
			for i, old := range s.cookies {
				if old.domain == c.domain && old.path == c.path && old.raw.Name == c.raw.Name {
					s.cookies[i] = &c
					continue next
				}
			}
			s.cookies = append(s.cookies, &c)
		}
	}
	return s, nil
}

type stored struct{ cookie }

func (c *stored) UnmarshalJSON(data []byte) error {
	var v struct {
		Raw     *string `json:"raw_cookie"`
		Path    []any
		Domain  serdeEnum
		Expires serdeEnum
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.Raw == nil {
		return errors.New("missing field `raw_cookie`")
	}
	var err error
	if c.raw, err = Parse(*v.Raw); err != nil {
		return err
	}
	if len(v.Path) != 2 {
		return fmt.Errorf("invalid length %d, expected tuple struct CookiePath with 2 elements", len(v.Path))
	}
	var isText, isBool bool
	c.path, isText = v.Path[0].(string)
	if c.fromAttr, isBool = v.Path[1].(bool); !isText || !isBool {
		return errors.New("invalid type, expected tuple struct CookiePath with 2 elements")
	}
	switch domain := v.Domain; domain.name {
	case "HostOnly", "Suffix":
		c.domain, c.hostOnly = domain.value, domain.name == "HostOnly"
	case "NotPresent", "Empty": // matches nothing
		c.hostOnly = true
	default:
		return fmt.Errorf("unknown variant `%s` of CookieDomain", domain.name)
	}
	switch expires := v.Expires; expires.name {
	case "AtUtc":
		t, err := time.Parse(time.RFC3339, expires.value)
		if err != nil {
			return err
		}
		c.expires = &t
	case "SessionEnd":
	default:
		return fmt.Errorf("unknown variant `%s` of CookieExpiration", expires.name)
	}
	return nil
}

// serdeEnum is a name, or an object with a name and its text.
type serdeEnum struct{ name, value string }

func (e *serdeEnum) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &e.name) == nil {
		return nil
	}
	var object map[string]string
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	if len(object) != 1 {
		return errors.New("expected value")
	}
	for e.name, e.value = range object {
	}
	return nil
}
