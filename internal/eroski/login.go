package eroski

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Login from scratch (issue #6), as far as it has been observed. Brais
// reported this sequence from his own browser, as structure only:
//
//  1. GET https://supermercado.eroski.es/es/login/ answers 200 with a form
//     that POSTs to https://areacliente.eroski.es/areacliente/es/nlrAuth/form.
//     Its fields are email, password and the hidden fromApp, fromUrl, idFB,
//     idGL and flagRecuerdame.
//  2. That POST answers 200 with a second-factor screen: a visible smsCode
//     field and the hidden state fields returnToUrl, fromApp (twice),
//     forceTEC, wtEid, wtT, email, clave1, recuerdame, relogin and
//     tipoDobleVerificacion. Eroski sends the SMS at this point.
//  3. The SMS form is submitted by the page's script; login_return.go has
//     what was observed from there on and why it cannot be sent.
//
// Nothing here is reachable from the CLI or the MCP: steps 1 and 2 send the
// password and trigger an SMS, and there is no point in that while the login
// cannot be finished. The hidden values are kept in memory for the next step and never
// printed; the SMS screen echoes the email and a clave1 field.

const (
	loginPageURL = "https://" + host + "/es/login/"
	authFormURL  = "https://" + ssoHost + "/areacliente/es/nlrAuth/form"
)

// loginHidden and smsHidden are the hidden fields observed, with how many
// times each appears. The forms must hold exactly these named controls.
var (
	loginHidden = map[string]int{"fromApp": 1, "fromUrl": 1, "idFB": 1, "idGL": 1, "flagRecuerdame": 1}
	smsHidden   = map[string]int{
		"returnToUrl": 1, "fromApp": 2, "forceTEC": 1, "wtEid": 1, "wtT": 1, "email": 1,
		"clave1": 1, "recuerdame": 1, "relogin": 1, "tipoDobleVerificacion": 1,
	}
	// smsOptional are hidden fields the SMS page may carry for its script.
	smsOptional = map[string]bool{"ip": true, "honeypot": true, "idDispositivo": true, "toDobleVerificacion": true, "recuerdameDv": true}
)

var (
	errLoginPage        = errors.New("eroski login: the login page did not answer as observed")
	errLoginAnswer      = errors.New("eroski login: the answer to the credentials is neither the SMS screen nor anything recognised")
	errLoginCredentials = errors.New("eroski login: email and password are required")
)

func loginMarkup(format string, args ...any) error {
	return fmt.Errorf("eroski login: %w: %s", ErrMarkupChanged, fmt.Sprintf(format, args...))
}

// loginForm is the parsed login form. Its String never shows a value.
type loginForm struct {
	action *url.URL
	hidden url.Values
}

func (f *loginForm) String() string   { return "eroski login form (values hidden)" }
func (f *loginForm) GoString() string { return f.String() }

// smsChallenge is the state of the SMS screen, kept for the confirmation step.
// It holds the email and clave1, so its String never shows a value.
type smsChallenge struct {
	state url.Values
}

func (ch *smsChallenge) String() string   { return "eroski SMS challenge (values hidden)" }
func (ch *smsChallenge) GoString() string { return ch.String() }

// control is one named form control a browser would submit.
type control struct {
	name, typ, value string
	node             *xhtml.Node
}

// buttonTypes are input types that are buttons, not entries.
var buttonTypes = map[string]bool{"submit": true, "button": true, "reset": true, "image": true}

// formControls returns the named input, select and textarea controls under
// form that a browser would submit: buttons are not entries, and disabled
// controls (or those in a disabled fieldset) are not submitted. Templates are
// skipped.
func formControls(form *xhtml.Node) []control {
	var out []control
	for _, n := range find(form, func(n *xhtml.Node) bool {
		switch n.Data {
		case "input", "select", "textarea":
			return attr(n, "name") != ""
		}
		return false
	}) {
		typ := strings.ToLower(strings.TrimSpace(attr(n, "type")))
		if n.Data != "input" {
			typ = n.Data
		} else if typ == "" {
			typ = "text"
		}
		if buttonTypes[typ] || disabledControl(n, form) {
			continue
		}
		out = append(out, control{name: attr(n, "name"), typ: typ, value: attr(n, "value"), node: n})
	}
	return out
}

// disabledControl reports a disabled control or one inside a disabled
// fieldset below form.
func disabledControl(n, form *xhtml.Node) bool {
	for p := n; p != nil && p != form; p = p.Parent {
		if p == n && hasAttr(p, "disabled") {
			return true
		}
		if p != n && p.Data == "fieldset" && hasAttr(p, "disabled") {
			return true
		}
	}
	return false
}

// editable reports a control the user can type into: not read-only and not
// hidden or inert on its way to the root.
func editable(c control) bool {
	return !hasAttr(c.node, "readonly") && !concealedPath(c.node)
}

// parseLoginForm finds the one form on the login page that POSTs to the
// observed SSO action, with exactly the observed controls.
func parseLoginForm(body []byte, page *url.URL) (*loginForm, error) {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, loginMarkup("login page is not HTML")
	}
	var forms []*xhtml.Node
	var action *url.URL
	for _, f := range find(doc, func(n *xhtml.Node) bool { return n.Data == "form" }) {
		if !strings.EqualFold(strings.TrimSpace(attr(f, "method")), "post") {
			continue
		}
		u, err := page.Parse(strings.TrimSpace(attr(f, "action")))
		if err != nil || u.String() != authFormURL {
			continue
		}
		forms, action = append(forms, f), u
	}
	if len(forms) != 1 {
		return nil, loginMarkup("%d login forms posting to the observed action", len(forms))
	}
	form := forms[0]
	if enc := strings.TrimSpace(attr(form, "enctype")); enc != "" && !strings.EqualFold(enc, "application/x-www-form-urlencoded") {
		return nil, loginMarkup("login form has an unexpected encoding")
	}

	hidden := url.Values{}
	seen := map[string]int{}
	for _, c := range formControls(form) {
		seen[c.name]++
		switch {
		case c.name == "email" && (c.typ == "email" || c.typ == "text") && editable(c):
		case c.name == "password" && c.typ == "password" && editable(c):
		case loginHidden[c.name] > 0 && c.typ == "hidden":
			hidden.Add(c.name, c.value)
		default:
			return nil, loginMarkup("login form has an unexpected control")
		}
	}
	if seen["email"] != 1 || seen["password"] != 1 {
		return nil, loginMarkup("login form lacks a single email and password field")
	}
	for name, n := range loginHidden {
		if seen[name] != n {
			return nil, loginMarkup("login form hidden field %s appears %d times, expected %d", name, seen[name], n)
		}
	}
	return &loginForm{action: action, hidden: hidden}, nil
}

// request builds the POST the browser sends: the hidden fields as served plus
// email and password, form-encoded.
func (f *loginForm) request(email, password string) (*http.Request, error) {
	if strings.TrimSpace(email) == "" || password == "" {
		return nil, errLoginCredentials
	}
	v := url.Values{}
	for k, vs := range f.hidden {
		v[k] = append([]string(nil), vs...)
	}
	v.Set("email", email)
	v.Set("password", password)
	req, err := http.NewRequest(http.MethodPost, f.action.String(), strings.NewReader(v.Encode()))
	if err != nil {
		return nil, errHopTransport
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

// parseSMSChallenge recognises the second-factor screen: one form with a
// visible smsCode field and exactly the observed hidden state.
func parseSMSChallenge(body []byte) (*smsChallenge, error) {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, loginMarkup("SMS screen is not HTML")
	}
	var forms []*xhtml.Node
	for _, f := range find(doc, func(n *xhtml.Node) bool { return n.Data == "form" }) {
		for _, c := range formControls(f) {
			if c.name == "smsCode" {
				forms = append(forms, f)
				break
			}
		}
	}
	if len(forms) != 1 {
		return nil, loginMarkup("%d forms with an SMS code field", len(forms))
	}
	state := url.Values{}
	seen := map[string]int{}
	for _, c := range formControls(forms[0]) {
		seen[c.name]++
		switch {
		case c.name == "smsCode" && (c.typ == "text" || c.typ == "tel" || c.typ == "number" || c.typ == "password") && editable(c):
		case smsHidden[c.name] > 0 && c.typ == "hidden":
			state.Add(c.name, c.value)
		case smsOptional[c.name] && c.typ == "hidden":
			// Present in the page but filled by the page's own script or
			// derived from other fields; see smsPostBlockers.
		default:
			return nil, loginMarkup("SMS form has an unexpected or hidden control")
		}
	}
	if seen["smsCode"] != 1 {
		return nil, loginMarkup("SMS form lacks a single visible code field")
	}
	for name, n := range smsHidden {
		if seen[name] != n {
			return nil, loginMarkup("SMS form hidden field %s appears %d times, expected %d", name, seen[name], n)
		}
	}
	return &smsChallenge{state: state}, nil
}

// concealedPath reports whether n or an ancestor is hidden or inert.
func concealedPath(n *xhtml.Node) bool {
	for ; n != nil; n = n.Parent {
		if isHTMLElement(n) && concealed(n) {
			return true
		}
	}
	return false
}

// startLogin runs the observed steps 1 and 2 in s and returns the SMS screen
// state. It sends the password and makes Eroski send an SMS, so nothing calls
// it outside tests while the confirmation cannot be sent.
func (c *Client) startLogin(s *memSession, email, password string) (*smsChallenge, error) {
	if strings.TrimSpace(email) == "" || password == "" {
		return nil, errLoginCredentials
	}
	req, err := http.NewRequest(http.MethodGet, loginPageURL, nil)
	if err != nil {
		return nil, errHopTransport
	}
	page, err := c.hop(s, req)
	if err != nil {
		return nil, err
	}
	if page.Status != http.StatusOK {
		return nil, errLoginPage
	}
	form, err := parseLoginForm(page.Body, req.URL)
	if err != nil {
		return nil, err
	}
	post, err := form.request(email, password)
	if err != nil {
		return nil, err
	}
	ans, err := c.hop(s, post)
	if err != nil {
		return nil, err
	}
	if ans.Status != http.StatusOK {
		return nil, errLoginAnswer
	}
	ch, err := parseSMSChallenge(ans.Body)
	if err != nil {
		return nil, errLoginAnswer
	}
	return ch, nil
}
