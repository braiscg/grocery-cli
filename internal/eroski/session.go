package eroski

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The local session is the cookies Eroski set for the user's own login. It
// lives in one JSON file outside the repository (GROCERY_CONFIG_DIR, or
// ~/.grocery), never holds the password and is removed by logout.
//
// Cookies are kept per host and are only sent back to the host that set them,
// over HTTPS. Only the hosts the observed login and cart flows use are kept:
// the shop and the SSO host. The Domain attribute never widens that.
//
// On Unix the file is 0600 in a 0700 directory and a file that other users can
// read is refused. Windows has no such mode bits: there the file relies on the
// ACL of the user's profile directory, which by default only grants the user,
// SYSTEM and Administrators.

const (
	ssoHost         = "areacliente.eroski.es"
	sessionFileName = "eroski-session.json"
	sessionVersion  = 1
)

// sessionHosts are the hosts whose cookies the session keeps.
var sessionHosts = map[string]bool{host: true, ssoHost: true}

var (
	// ErrNotLoggedIn means there is no local session to use.
	ErrNotLoggedIn = errors.New("eroski: no local session; run `grocery --store eroski login`")
	// ErrSessionExpired means Eroski sent the session to its login, or every
	// stored cookie has expired. The local file stays until logout or login.
	ErrSessionExpired = errors.New("eroski: the session has expired or is no longer valid; run `grocery --store eroski logout` and log in again")
)

type savedCookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Host     string    `json:"host"`
	Path     string    `json:"path"`
	Secure   bool      `json:"secure"`
	HTTPOnly bool      `json:"httpOnly"`
	Expires  time.Time `json:"expires,omitzero"`
}

type savedSession struct {
	Version int           `json:"version"`
	SavedAt time.Time     `json:"savedAt"`
	Cookies []savedCookie `json:"cookies"`
}

func defaultSessionPath() string {
	dir := os.Getenv("GROCERY_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".grocery")
	}
	return filepath.Join(dir, sessionFileName)
}

// cookieJar is the in-memory form of the session.
type cookieJar struct {
	now     func() time.Time
	cookies []savedCookie
	changed bool
}

// live drops expired cookies and reports how many remain for the shop host.
func (j *cookieJar) live() int {
	now := j.now()
	kept := j.cookies[:0]
	shop := 0
	for _, c := range j.cookies {
		if !c.Expires.IsZero() && !c.Expires.After(now) {
			j.changed = true
			continue
		}
		kept = append(kept, c)
		if c.Host == host {
			shop++
		}
	}
	j.cookies = kept
	return shop
}

// attach adds the cookies for req's host and path. Nothing is sent over plain
// HTTP or to a host outside the session.
func (j *cookieJar) attach(req *http.Request) {
	if req.URL.Scheme != "https" || !sessionHosts[req.URL.Hostname()] {
		return
	}
	j.live()
	for _, c := range j.cookies {
		if c.Host == req.URL.Hostname() && pathMatch(req.URL.Path, c.Path) {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
}

// take records the cookies an answer from u set, replacing by name and path,
// and deletes the ones it expires.
func (j *cookieJar) take(u *url.URL, set []*http.Cookie) {
	h := u.Hostname()
	if u.Scheme != "https" || !sessionHosts[h] {
		return
	}
	now := j.now()
	for _, sc := range set {
		if sc.Name == "" {
			continue
		}
		p := sc.Path
		if p == "" || p[0] != '/' {
			p = defaultPath(u.Path)
		}
		nc := savedCookie{Name: sc.Name, Value: sc.Value, Host: h, Path: p, Secure: true, HTTPOnly: sc.HttpOnly}
		switch {
		case sc.MaxAge < 0:
			nc.Expires = now
		case sc.MaxAge > 0:
			nc.Expires = now.Add(time.Duration(sc.MaxAge) * time.Second)
		case !sc.Expires.IsZero():
			nc.Expires = sc.Expires.UTC()
		}
		j.put(nc)
	}
	j.live()
}

func (j *cookieJar) put(nc savedCookie) {
	for i, c := range j.cookies {
		if c.Host == nc.Host && c.Name == nc.Name && c.Path == nc.Path {
			if c != nc {
				j.cookies[i] = nc
				j.changed = true
			}
			return
		}
	}
	j.cookies = append(j.cookies, nc)
	j.changed = true
}

// pathMatch is the RFC 6265 path-match.
func pathMatch(reqPath, cookiePath string) bool {
	if reqPath == "" {
		reqPath = "/"
	}
	if reqPath == cookiePath {
		return true
	}
	return strings.HasPrefix(reqPath, cookiePath) &&
		(strings.HasSuffix(cookiePath, "/") || reqPath[len(cookiePath)] == '/')
}

// defaultPath is the RFC 6265 default-path of a request path.
func defaultPath(p string) string {
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}
	return p[:i]
}

// loadSession reads the session file. A missing file is ErrNotLoggedIn; a
// file other users can read, or one that is not a regular file, is refused.
func (c *Client) loadSession() (*cookieJar, error) {
	if c.sessionPath == "" {
		return nil, errors.New("eroski: no home directory for the session file; set GROCERY_CONFIG_DIR")
	}
	info, err := os.Lstat(c.sessionPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotLoggedIn
	}
	if err != nil {
		return nil, fmt.Errorf("eroski: session file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("eroski: session file %s is not a regular file; remove it and log in again", c.sessionPath)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("eroski: session file %s is accessible to other users (mode %v); run `grocery --store eroski logout` and log in again", c.sessionPath, info.Mode().Perm())
	}
	b, err := os.ReadFile(c.sessionPath)
	if err != nil {
		return nil, fmt.Errorf("eroski: session file: %w", err)
	}
	var s savedSession
	// The decode error is not shown: it can quote part of a cookie value.
	if json.Unmarshal(b, &s) != nil || s.Version != sessionVersion {
		return nil, fmt.Errorf("eroski: session file %s is not readable by this version; run `grocery --store eroski logout` and log in again", c.sessionPath)
	}
	jar := &cookieJar{now: time.Now}
	for _, ck := range s.Cookies {
		if sessionHosts[ck.Host] && ck.Name != "" && strings.HasPrefix(ck.Path, "/") {
			jar.cookies = append(jar.cookies, ck)
		}
	}
	return jar, nil
}

// saveSession writes the jar atomically: a new 0600 file in the same
// directory, flushed, then renamed over the old one.
func (c *Client) saveSession(jar *cookieJar) error {
	if c.sessionPath == "" {
		return errors.New("eroski: no home directory for the session file; set GROCERY_CONFIG_DIR")
	}
	dir := filepath.Dir(c.sessionPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("eroski: session directory: %w", err)
	}
	b, err := json.MarshalIndent(savedSession{Version: sessionVersion, SavedAt: jar.now().UTC(), Cookies: jar.cookies}, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".eroski-session-*.tmp")
	if err != nil {
		return fmt.Errorf("eroski: session file: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op after a successful rename
	if err := f.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		f.Close()
		return fmt.Errorf("eroski: session file: %w", err)
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return fmt.Errorf("eroski: session file: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("eroski: session file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("eroski: session file: %w", err)
	}
	if err := os.Rename(tmp, c.sessionPath); err != nil {
		return fmt.Errorf("eroski: session file: %w", err)
	}
	jar.changed = false
	return nil
}

// LoggedIn reports whether a local session file exists. It says nothing about
// whether Eroski still accepts it: only a cart read with the logout link on the
// page confirms that.
func (c *Client) LoggedIn() bool {
	if c.sessionPath == "" {
		return false
	}
	_, err := os.Lstat(c.sessionPath)
	return err == nil
}

// Logout removes the local session file. It sends nothing to Eroski: the web
// logout was never observed, so the server-side session ends on its own or
// from the browser. removed is false when there was no file.
func (c *Client) Logout() (removed bool, err error) {
	if c.sessionPath == "" {
		return false, nil
	}
	err = os.Remove(c.sessionPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("eroski: removing the session file: %w", err)
	}
	return true, nil
}

// ErrLoginUnavailable explains why login does not exist yet.
var ErrLoginUnavailable = errors.New("eroski: login is not implemented yet. " +
	"The captures reviewed so far only hold an already signed-in SSO redirect chain, " +
	"not the login form or the request that sends the credentials, so the CLI " +
	"cannot log in without guessing a protocol. No password was read")

// LoginReady reports whether login can run. The CLI checks it before it reads
// any credential.
func (c *Client) LoginReady() error { return ErrLoginUnavailable }
