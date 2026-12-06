// Package trumf is the client for trumf.no, the web site of Trumf, the
// member programme of NorgesGruppen (KIWI, MENY, SPAR, Joker).
//
// trumf.no has no public receipt API. The login is an Auth.js session
// cookie, and the receipts are rendered on Trumf's server into the React
// Server Components payload of the receipt pages. The client asks for that
// payload and reads the objects out of it. See reference/README.md.
package trumf

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/langtind/ctlkit"
	"github.com/langtind/ctlkit/httpx"
	"github.com/langtind/ctlkit/session"
)

const (
	service = "Trumf"
	// Host is the web site whose cookies hold the login.
	Host = "www.trumf.no"

	// cookiePrefix names the Auth.js session cookie. Auth.js splits a long
	// one into chunks named with a suffix, .0, .1 and so on.
	cookiePrefix = "__Secure-authjs.session-token"

	// ReceiptsPath is the page that lists the purchases of the last twelve
	// months. The page of one purchase is under it, by its id.
	ReceiptsPath = "/trumf-profil/kvitteringer"

	// notFoundText is what a receipt page says for an id it does not know.
	notFoundText = "Kunne ikke finne transaksjonsdetaljer"

	// emptyText is what the receipt list says when there are no purchases.
	// A page without it and without purchases is one trumfctl cannot read.
	emptyText = "Vi fant ingen historikk"
)

type Client struct {
	HTTP      *http.Client
	SiteURL   string
	UserAgent string
	// Cookie is the Cookie header that carries the login, as the session
	// keeps it in RefreshToken.
	Cookie string
}

func NewClient() *Client {
	return &Client{HTTP: httpx.NewClient(), SiteURL: "https://" + Host}
}

// SessionCookie builds the Cookie header from the session cookies a browser
// or an answer holds, in chunk order. It is empty when there are none.
func SessionCookie(cookies map[string]string) string {
	type chunk struct {
		order int
		name  string
		value string
	}
	var chunks []chunk
	for name, value := range cookies {
		if value == "" {
			continue
		}
		switch {
		case name == cookiePrefix:
			chunks = append(chunks, chunk{-1, name, value})
		case strings.HasPrefix(name, cookiePrefix+"."):
			order, err := strconv.Atoi(strings.TrimPrefix(name, cookiePrefix+"."))
			if err != nil {
				continue
			}
			chunks = append(chunks, chunk{order, name, value})
		}
	}
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].order < chunks[j].order })
	parts := make([]string, len(chunks))
	for i, c := range chunks {
		parts[i] = c.name + "=" + c.value
	}
	return strings.Join(parts, "; ")
}

// CookieFromBrowser reads the login out of the storage state a browser
// saved after the user logged in, as "playwright-cli state-save" writes it.
func CookieFromBrowser(state []byte) (string, error) {
	cookies, err := httpx.BrowserCookies(state, Host)
	if err != nil {
		return "", err
	}
	cookie := SessionCookie(cookies)
	if cookie == "" {
		return "", ctlkit.Authf("the browser state has no Trumf login for %s", Host).
			WithHint("log in at https://%s in that browser first, and save the state while the page is open.", Host)
	}
	return cookie, nil
}

// authSession is what GET /api/auth/session answers. A login that is gone
// answers null.
type authSession struct {
	Expires            time.Time `json:"expires"`
	AccessToken        string    `json:"accessToken"`
	AccessTokenExpired bool      `json:"accessTokenExpired"`
}

// Session asks trumf.no for the session behind cookie. Every such request
// moves the end of the login a year ahead and hands out the session cookie
// anew, which is how the login renews itself. The access token in the
// answer lasts an hour.
func (c *Client) Session(ctx context.Context, cookie string) (session.Session, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.SiteURL+"/api/auth/session", nil)
	if err != nil {
		return session.Session{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cookie", cookie)

	caught := httpx.CookieCatcher{}
	client := *c.HTTP
	client.Jar = caught
	body, err := httpx.Do(&client, req, service, c.UserAgent)
	if err != nil {
		return session.Session{}, err
	}
	var answer *authSession
	if err := json.Unmarshal(body, &answer); err != nil {
		return session.Session{}, fmt.Errorf("%s: read the session: %w", service, err)
	}
	if answer == nil || answer.AccessToken == "" {
		return session.Session{}, ctlkit.Authf("%s no longer knows this login", service)
	}
	if answer.AccessTokenExpired {
		return session.Session{}, ctlkit.Authf("%s could not renew its own token for this login", service)
	}
	renewed := SessionCookie(caught)
	if renewed == "" {
		renewed = cookie
	}
	return session.Session{
		AccessToken:    answer.AccessToken,
		AccessExpires:  session.JWTExpiry(answer.AccessToken),
		RefreshToken:   renewed,
		RefreshExpires: answer.Expires,
	}, nil
}

// RenewSession renews a stored login. Only the session cookie is sent.
func (c *Client) RenewSession(ctx context.Context, stored session.Session) (session.Session, error) {
	return c.Session(ctx, stored.RefreshToken)
}

// page fetches the React Server Components payload of a page on trumf.no.
func (c *Client) page(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.SiteURL+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("RSC", "1")
	req.Header.Set("Cookie", c.Cookie)
	body, err := httpx.Do(c.HTTP, req, service, c.UserAgent)
	return string(body), err
}

// Purchases lists every purchase trumf.no shows, which is the last twelve
// months, newest first.
func (c *Client) Purchases(ctx context.Context) ([]Purchase, error) {
	payload, err := c.page(ctx, ReceiptsPath)
	if err != nil {
		return nil, err
	}
	var purchases []Purchase
	seen := map[string]bool{}
	for _, object := range objects(payload) {
		p, ok := purchaseFrom(object)
		if !ok || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		purchases = append(purchases, p)
	}
	if len(purchases) == 0 && !strings.Contains(payload, emptyText) {
		return nil, fmt.Errorf("%s: the receipt page holds no purchases that trumfctl can read, so the page may have changed", service)
	}
	sort.SliceStable(purchases, func(i, j int) bool { return purchases[i].Time > purchases[j].Time })
	return purchases, nil
}

// ReceiptRaw fetches the page of one purchase and returns the receipt
// object as trumf.no gave it.
func (c *Client) ReceiptRaw(ctx context.Context, id string) (map[string]any, error) {
	payload, err := c.page(ctx, ReceiptsPath+"/"+url.PathEscape(id))
	if err != nil {
		return nil, err
	}
	found := objects(payload)
	for _, object := range found {
		if details, ok := object["purchaseDetails"].(map[string]any); ok {
			return details, nil
		}
	}
	for _, object := range found {
		if _, ok := object["varelinjer"]; ok {
			return object, nil
		}
	}
	if strings.Contains(payload, notFoundText) {
		return nil, ctlkit.NotFoundf("%s has no receipt with the id %q", service, id)
	}
	return nil, fmt.Errorf("%s: the page of purchase %s holds no receipt that trumfctl can read", service, id)
}

// Receipt fetches one purchase with its lines.
func (c *Client) Receipt(ctx context.Context, id string) (*Receipt, error) {
	raw, err := c.ReceiptRaw(ctx, id)
	if err != nil {
		return nil, err
	}
	receipt := receiptFrom(raw)
	if receipt.ID == "" {
		receipt.ID = id
	}
	return &receipt, nil
}
