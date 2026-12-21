package eroski

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Login, step 3 onwards, as Brais observed it in his browser after typing the
// SMS code (structure only):
//
//  3. POST https://areacliente.eroski.es/areacliente/es/nlr/checkDobleVerificacion
//     (form-encoded) answers 200 JSON {codigo: 0, hayError: false,
//     redireccion: null}.
//  4. POST .../areacliente/es/nlr/login with the same fields answers 200 JSON
//     {codigo: null, hayError: false, redireccion: null}.
//  5. POST .../areacliente/es/volverAwebExterna answers 302 to
//     https://supermercado.eroski.es/es/sso/logincallback/ (with opaque SSO
//     parameters), which answers 301 to /es/login/delivery/, which answers
//     302 to /, which answers 200 with the signed-in header.
//
// Steps 3 and 4 cannot be built from what was observed, so nothing here sends
// them (see smsPostBlockers). What is here classifies their answers and
// follows the GET chain of step 5, so each transition is pinned by tests for
// when the blockers are resolved.

const (
	dvCheckURL     = "https://" + ssoHost + "/areacliente/es/nlr/checkDobleVerificacion"
	dvLoginURL     = "https://" + ssoHost + "/areacliente/es/nlr/login"
	backToShopURL  = "https://" + ssoHost + "/areacliente/es/volverAwebExterna"
	ssoCallbackURL = "https://" + host + "/es/sso/logincallback/"
	deliveryURL    = "https://" + host + "/es/login/delivery/"
	shopHomeURL    = "https://" + host + "/"
)

// smsPostBlockers are the fields of the step 3 and 4 POSTs that cannot be
// filled legitimately from what was observed. The flow refuses to start while
// any is unresolved, so no password or SMS is sent for a login that cannot
// finish.
var smsPostBlockers = []string{
	"password: the page derives it from clave1 with its own private transform",
	"ip: the page fills it from a third-party service",
	"fromPagina (volverAwebExterna): source not characterised",
}

var (
	// errLoginBlockedByEvidence: steps 3 and 4 cannot be built; see
	// smsPostBlockers.
	errLoginBlockedByEvidence = errors.New("eroski login: the SMS confirmation cannot be completed with what was observed; nothing was sent")
	// errSMSRejected: Eroski reported an error for the code. There is no
	// retry and no new code is requested.
	errSMSRejected = errors.New("eroski login: Eroski did not accept the SMS step; start again from the browser or the beginning")
	// errLoginReturn: the way back to the shop did not follow the observed
	// chain. The target is not reported.
	errLoginReturn = errors.New("eroski login: the return to the shop did not follow the observed steps")
)

type dvStep int

const (
	dvCheck dvStep = iota // checkDobleVerificacion: codigo 0
	dvLogin               // nlr/login: codigo null
)

// dvAnswer mirrors the JSON of steps 3 and 4. Fields are raw so that absent,
// null and typed values can be told apart; nothing from it is ever printed.
type dvAnswer struct {
	Codigo      json.RawMessage `json:"codigo"`
	HayError    json.RawMessage `json:"hayError"`
	Redireccion json.RawMessage `json:"redireccion"`
}

// parseDVAnswer accepts only the observed success for step: hayError false,
// redireccion null and codigo 0 (step 3) or null (step 4). hayError true is
// errSMSRejected; anything else is errLoginAnswer.
func parseDVAnswer(status int, body []byte, step dvStep) error {
	if status != http.StatusOK {
		return errLoginAnswer
	}
	var a dvAnswer
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&a); err != nil || dec.More() {
		return errLoginAnswer
	}
	switch string(a.HayError) {
	case "true":
		return errSMSRejected
	case "false":
	default:
		return errLoginAnswer
	}
	if string(a.Redireccion) != "null" {
		return errLoginAnswer
	}
	switch step {
	case dvCheck:
		if string(a.Codigo) != "0" && string(a.Codigo) != `"0"` {
			return errLoginAnswer
		}
	case dvLogin:
		if string(a.Codigo) != "null" {
			return errLoginAnswer
		}
	}
	return nil
}

// sameTarget reports whether u is want, with no query or fragment unless
// opaqueQuery allows a query (the SSO callback's parameters).
func sameTarget(u *url.URL, want string, opaqueQuery bool) bool {
	w, _ := url.Parse(want)
	return u != nil && u.Scheme == w.Scheme && u.Host == w.Host && u.Path == w.Path &&
		u.Fragment == "" && u.User == nil && (opaqueQuery || u.RawQuery == "")
}

// followShopReturn takes the answer to volverAwebExterna and follows the
// observed GET chain back to the shop: callback (301) → delivery (302) →
// home (200 with the signed-in header). Each hop is gated and checked before
// the next; the callback's parameters go back to the server untouched and are
// never printed or kept.
func (c *Client) followShopReturn(s *memSession, back *hopResult) error {
	if back.Status != http.StatusFound || !sameTarget(back.Location, ssoCallbackURL, true) {
		return errLoginReturn
	}
	chain := []struct {
		status int
		next   string
	}{
		{http.StatusMovedPermanently, deliveryURL},
		{http.StatusFound, shopHomeURL},
	}
	next := back.Location
	for _, step := range chain {
		req, err := http.NewRequest(http.MethodGet, next.String(), nil)
		if err != nil {
			return errLoginReturn
		}
		res, err := c.hop(s, req)
		if err != nil {
			return err
		}
		if res.Status != step.status || !sameTarget(res.Location, step.next, false) {
			return errLoginReturn
		}
		next = res.Location
	}
	req, err := http.NewRequest(http.MethodGet, next.String(), nil)
	if err != nil {
		return errLoginReturn
	}
	home, err := c.hop(s, req)
	if err != nil {
		return err
	}
	if home.Status != http.StatusOK {
		return errLoginReturn
	}
	doc, err := xhtml.Parse(bytes.NewReader(home.Body))
	if err != nil {
		return errLoginReturn
	}
	ok, err := signedIn(doc)
	if err != nil {
		return err
	}
	if !ok {
		return errSessionUnconfirmed
	}
	return nil
}

// confirmSMS is where steps 3 to 5 will go. It refuses while any blocker is
// unresolved, before sending anything.
func (c *Client) confirmSMS(s *memSession, ch *smsChallenge, code string) error {
	return fmt.Errorf("%w: %s", errLoginBlockedByEvidence, strings.Join(smsPostBlockers, "; "))
}
