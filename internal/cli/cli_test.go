package cli

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/langtind/ctlkit"
	"github.com/langtind/ctlkit/ctltest"
	"github.com/langtind/ctlkit/keystore"
	"github.com/langtind/ctlkit/session"

	"github.com/langtind/trumfctl/internal/trumf"
)

// harness runs trumfctl against a fake trumf.no, with the login in memory.
type harness struct {
	t        *testing.T
	fake     *ctltest.Fake
	tokens   *keystore.Memory
	lockDir  string
	renewals int
}

var (
	testZone = time.FixedZone("CET", 60*60)
	testTime = time.Date(2026, 12, 6, 22, 0, 0, 0, testZone)
)

// jwt makes a token that is not signed, with the expiry exp.
func jwt(exp time.Time, id int) string {
	part := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	return part(`{"alg":"none"}`) + "." + part(fmt.Sprintf(`{"exp":%d,"jti":"%d"}`, exp.Unix(), id)) + ".sig"
}

// The receipt list and a receipt as React Server Components rows, with
// made-up stores and members.
const (
	listPayload = `0:{"P":null,"b":"build"}
1:I[123,["static/chunks/a.js"],"default"]
2:["$","div",null,{"children":["$","$L1",null,{"transactions":[{"batchId":"9001","belop":"412.50","beskrivelse":"KIWI 101 Testveien","bonusberegningTidspunkt":"$D2026-12-05T16:20:00.000Z","bonus":4.12,"harKvittering":true},{"batchId":"9000","belop":99,"beskrivelse":"MENY Eksempel","bonusberegningTidspunkt":"$D2026-12-01T09:00:00.000Z","bonus":0.99,"harKvittering":false},{"batchId":"8999","belop":10,"beskrivelse":"SPAR Prøve","bonusberegningTidspunkt":"$D2026-11-30T09:00:00.000Z","harKvittering":true}]}]}]
3:T12,not json at all
`
	receiptPayload = `0:{"P":null}
5:["$","$L4",null,{"purchaseDetails":{"batchId":"9001","transaksjonsTidspunkt":"$D2026-12-05T16:20:00.000Z","varelinjer":[{"produktBeskrivelse":"Melk 1l","ean":"7038010000000","antall":"2","enhetsType":"stk","belop":"45.80","bonus":0.46,"momsProsent":15},{"produktBeskrivelse":"Pant flaske","ean":"$undefined","antall":1,"belop":3},{"produktBeskrivelse":"Rabatt melk","ean":"$undefined","antall":1,"belop":-10}]}}]
`
	notFoundPayload = `0:{"P":null}
6:["$","$Lab",null,{"type":"info","show":true,"children":"Kunne ikke finne transaksjonsdetaljer for kvitteringen."}]
`
)

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, fake: ctltest.NewFake(t), tokens: &keystore.Memory{}, lockDir: t.TempDir()}
	h.fake.Check = func(t *testing.T, c ctltest.Call) {
		if got := c.Header.Get("User-Agent"); got != Name+"/1.2.3 (+https://github.com/langtind/"+Name+")" {
			t.Errorf("User-Agent = %q", got)
		}
	}
	// Every session request hands the cookie out anew and moves the end
	// of the login, as trumf.no does. The access token stays until it
	// has run out.
	h.fake.Handle("GET /api/auth/session", func(c ctltest.Call) ctltest.Answer {
		if c.Cookies["__Secure-authjs.session-token.0"] == "" {
			return ctltest.Answer{Body: "null"}
		}
		h.renewals++
		header := http.Header{}
		header.Add("Set-Cookie", fmt.Sprintf("__Secure-authjs.session-token.0=c0-%d; Path=/; Secure; HttpOnly", h.renewals))
		header.Add("Set-Cookie", fmt.Sprintf("__Secure-authjs.session-token.1=c1-%d; Path=/; Secure; HttpOnly", h.renewals))
		expires := testTime.Add(365*24*time.Hour + time.Duration(h.renewals)*time.Second).UTC().Format(time.RFC3339)
		return ctltest.Answer{Header: header, Body: fmt.Sprintf(`{"user":{},"expires":%q,"accessToken":%q,"accessTokenExpired":false}`, expires, jwt(testTime.Add(time.Hour), 1))}
	})
	h.fake.On("GET "+trumf.ReceiptsPath, http.StatusOK, listPayload)
	h.fake.On("GET "+trumf.ReceiptsPath+"/9001", http.StatusOK, receiptPayload)
	h.fake.On("GET "+trumf.ReceiptsPath+"/1", http.StatusOK, notFoundPayload)
	return h
}

// login stores a session. left is how long the access token has to live.
func (h *harness) login(left time.Duration) {
	h.t.Helper()
	m := session.Manager{Store: h.tokens}
	err := m.Save(session.Session{
		AccessToken:    jwt(testTime.Add(left), 0),
		AccessExpires:  testTime.Add(left),
		RefreshToken:   "__Secure-authjs.session-token.0=old0; __Secure-authjs.session-token.1=old1",
		RefreshExpires: testTime.Add(300 * 24 * time.Hour),
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) stored() session.Session {
	h.t.Helper()
	m := session.Manager{Store: h.tokens}
	s, _ := m.Load()
	return s
}

// program returns trumfctl wired to the fake service.
func (h *harness) program() *ctlkit.Program {
	app := &App{
		Client:  &trumf.Client{HTTP: h.fake.Client(), SiteURL: h.fake.URL()},
		Session: &session.Manager{Store: h.tokens, LockPath: filepath.Join(h.lockDir, "renew.lock")},
		Getenv:  func(string) string { return "" },
		Now:     func() time.Time { return testTime },
		Zone:    testZone,
	}
	return app.program(ctlkit.Build{Version: "1.2.3"}, os.DirFS("../../skills/"+Name))
}

func (h *harness) run(stdin string, args ...string) (code int, stdout, stderr string) {
	h.t.Helper()
	h.fake.Reset()
	return ctltest.Run(h.program(), stdin, args...)
}

func TestContract(t *testing.T) {
	ctltest.Contract(t, newHarness(t).program, "../../skills/"+Name+"/SKILL.md", "../../README.md")
}

// trumf.no keeps the access token for its hour and renews the cookie and
// the end of the login on every request. So refresh is checked by the
// cookie and by renewableUntil, which move every time, and not by the
// access token as ctltest.RefreshRenewsEveryTime does.
func TestRefreshRenewsTheCookieEveryTime(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	before := h.stored()
	for run := 1; run <= 2; run++ {
		code, _, stderr := h.run("", "refresh", "--json")
		after := h.stored()
		if code != 0 || after.RefreshToken == before.RefreshToken || !after.RefreshExpires.After(before.RefreshExpires) {
			t.Fatalf("run %d: exit = %d, stderr = %q, cookie moved = %v, end moved = %v", run, code, stderr, after.RefreshToken != before.RefreshToken, after.RefreshExpires.After(before.RefreshExpires))
		}
		if want := fmt.Sprintf("__Secure-authjs.session-token.0=c0-%[1]d; __Secure-authjs.session-token.1=c1-%[1]d", run); after.RefreshToken != want {
			t.Errorf("run %d: cookie = %q", run, after.RefreshToken)
		}
		before = after
	}
}

func TestLoginTakesTheCookieFromTheBrowser(t *testing.T) {
	h := newHarness(t)
	state := `{"cookies":[
		{"name":"__Secure-authjs.session-token.1","value":"b1","domain":"www.trumf.no"},
		{"name":"__Secure-authjs.session-token.0","value":"b0","domain":"www.trumf.no"},
		{"name":"idsrv","value":"other","domain":"id.trumf.no"}]}`
	code, stdout, stderr := h.run(state, "login", "--state-stdin")
	if code != 0 || !strings.HasPrefix(stdout, "Logged in.\nIt renews itself, and lasts until 2027-12-06") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	call := h.fake.Calls[0]
	if call.Cookies["__Secure-authjs.session-token.0"] != "b0" || call.Cookies["__Secure-authjs.session-token.1"] != "b1" || call.Cookies["idsrv"] != "" {
		t.Errorf("sent cookies = %v", call.Cookies)
	}
	if got := h.stored(); got.RefreshToken != "__Secure-authjs.session-token.0=c0-1; __Secure-authjs.session-token.1=c1-1" || got.AccessToken == "" {
		t.Errorf("stored = %+v", got)
	}
}

func TestLoginRefusesAStateWithoutTheCookie(t *testing.T) {
	h := newHarness(t)
	code, _, stderr := h.run(`{"cookies":[]}`, "login", "--state-stdin")
	if code != 4 || len(h.fake.Calls) != 0 || !strings.Contains(stderr, "no Trumf login") {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
}

func TestAGoneLoginSaysToLogIn(t *testing.T) {
	h := newHarness(t)
	code, _, stderr := h.run(`{"cookies":[{"name":"__Secure-authjs.session-token","value":"x","domain":"www.trumf.no"}]}`, "login", "--state-stdin")
	if code != 4 || !strings.Contains(stderr, "no longer knows this login") {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
}

func TestWithoutALoginNothingIsSent(t *testing.T) {
	h := newHarness(t)
	code, _, stderr := h.run("", "purchases")
	if code != 4 || stderr != "Error: not logged in\nHint: run \"trumfctl login\".\n" || len(h.fake.Calls) != 0 {
		t.Errorf("exit = %d, stderr = %q, calls = %+v", code, stderr, h.fake.Calls)
	}
}

func TestPurchasesOfAMonth(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	code, stdout, stderr := h.run("", "purchases")
	want := "# Purchases 2026-12\n\nTotal: 511,50 kr\n\n" +
		"- 2026-12-05T16:20:00.000Z KIWI 101 Testveien: 412,50 kr\n  Chain: KIWI\n  Bonus: 4,12 kr\n  id: 9001\n" +
		"- 2026-12-01T09:00:00.000Z MENY Eksempel: 99,00 kr\n  Chain: MENY\n  Bonus: 0,99 kr\n  Receipt: none\n  id: 9000\n"
	if code != 0 || stdout != want {
		t.Errorf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if got := h.fake.Sent(); got != "GET "+trumf.ReceiptsPath {
		t.Errorf("sent = %s", got)
	}
	if c := h.fake.Calls[0]; c.Header.Get("RSC") != "1" || c.Cookies["__Secure-authjs.session-token.0"] != "old0" {
		t.Errorf("RSC = %q, cookies = %v", c.Header.Get("RSC"), c.Cookies)
	}
}

func TestAPageWithoutPurchasesOrTheEmptyTextIsAnError(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	h.fake.On("GET "+trumf.ReceiptsPath, http.StatusOK, "0:{\"P\":null}\n")
	if code, _, stderr := h.run("", "purchases"); code != 1 || !strings.Contains(stderr, "may have changed") {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
	h.fake.On("GET "+trumf.ReceiptsPath, http.StatusOK, "0:[\"Vi fant ingen historikk i denne perioden\"]\n")
	if code, stdout, _ := h.run("", "purchases"); code != 0 || !strings.Contains(stdout, "No purchases.") {
		t.Errorf("exit = %d, stdout = %q", code, stdout)
	}
}

func TestPurchasesSaysWhenTheListIsCutOff(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	code, stdout, _ := h.run("", "purchases", "--limit", "1", "--json", "--fields", "id")
	var list struct {
		Purchases []map[string]any `json:"items"`
		Truncated bool             `json:"truncated"`
	}
	ctltest.OneJSON(t, stdout, &list)
	if code != 0 || !list.Truncated || len(list.Purchases) != 1 || list.Purchases[0]["id"] != "9001" {
		t.Errorf("exit = %d, list = %+v", code, list)
	}
}

func TestPurchasesOfAnotherMonth(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	_, stdout, _ := h.run("", "purchases", "--month", "11", "--json")
	var list purchaseList
	ctltest.OneJSON(t, stdout, &list)
	if list.Month != 11 || len(list.Purchases) != 1 || list.Purchases[0].Store != "SPAR Prøve" || list.Purchases[0].Chain != "SPAR" {
		t.Errorf("list = %+v", list)
	}
}

func TestAnExpiredAccessTokenRenewsFirst(t *testing.T) {
	h := newHarness(t)
	h.login(-time.Minute)
	if code, _, stderr := h.run("", "purchases"); code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if got := h.fake.Sent(); got != "GET /api/auth/session, GET "+trumf.ReceiptsPath {
		t.Errorf("sent = %s", got)
	}
	if c := h.fake.Calls[1]; c.Cookies["__Secure-authjs.session-token.0"] != "c0-1" {
		t.Errorf("the page got the old cookie: %v", c.Cookies)
	}
}

func TestReceiptWithLines(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	code, stdout, stderr := h.run("", "receipt", "9001", "--json")
	var r trumf.Receipt
	ctltest.OneJSON(t, stdout, &r)
	if code != 0 || r.ID != "9001" || r.Time != "2026-12-05T16:20:00.000Z" || len(r.Lines) != 3 {
		t.Fatalf("exit = %d, receipt = %+v, stderr = %q", code, r, stderr)
	}
	milk, deposit, discount := r.Lines[0], r.Lines[1], r.Lines[2]
	if milk.Name != "Melk 1l" || milk.EAN != "7038010000000" || milk.Quantity != 2 || milk.UnitPrice != 22.9 || milk.Amount != 45.8 || milk.VATRate != 15 {
		t.Errorf("milk = %+v", milk)
	}
	if !deposit.Deposit || deposit.EAN != "" || deposit.Discount != 0 {
		t.Errorf("deposit = %+v", deposit)
	}
	if discount.Discount != -10 || discount.Deposit {
		t.Errorf("discount = %+v", discount)
	}

	_, stdout, _ = h.run("", "receipt", "9001")
	if !strings.Contains(stdout, "- Melk 1l: 45,80 kr\n  Quantity: 2 stk\n  Unit price: 22,90 kr\n  EAN: 7038010000000\n") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestReceiptRawIsTheObjectAsGiven(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	_, stdout, _ := h.run("", "receipt", "9001", "--raw")
	var raw map[string]any
	ctltest.OneJSON(t, stdout, &raw)
	if raw["batchId"] != "9001" || raw["varelinjer"] == nil {
		t.Errorf("raw = %v", raw)
	}
}

func TestAnUnknownReceiptIsNotFound(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	code, stdout, _ := h.run("", "receipt", "1", "--json")
	var doc ctltest.ErrorDocument
	ctltest.OneJSON(t, stdout, &doc)
	if code != 3 || doc.Error.Kind != "not_found" || doc.Error.Hint != `run "trumfctl purchases" to see the ids.` {
		t.Errorf("exit = %d, error = %+v", code, doc.Error)
	}
}

func TestExportSkipsPurchasesWithoutAReceipt(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	code, stdout, stderr := h.run("", "export", "--month", "12")
	var out exported
	ctltest.OneJSON(t, stdout, &out)
	if code != 0 || len(out.Receipts) != 1 || out.Receipts[0].Store != "KIWI 101 Testveien" || out.Receipts[0].Total != 412.5 {
		t.Errorf("exit = %d, out = %+v, stderr = %q", code, out, stderr)
	}
	if got := h.fake.Sent(); got != "GET "+trumf.ReceiptsPath+", GET "+trumf.ReceiptsPath+"/9001" {
		t.Errorf("sent = %s", got)
	}
}

func TestStatusWithoutCallingTrumf(t *testing.T) {
	h := newHarness(t)
	code, stdout, _ := h.run("", "status")
	if code != 0 || stdout != "Not logged in. Run \"trumfctl login\".\n" {
		t.Errorf("exit = %d, stdout = %q", code, stdout)
	}
	h.login(30 * time.Minute)
	_, stdout, _ = h.run("", "status", "--json")
	var status loginStatus
	ctltest.OneJSON(t, stdout, &status)
	if !status.LoggedIn || status.RenewableUntil == "" || len(h.fake.Calls) != 0 {
		t.Errorf("status = %+v, calls = %v", status, h.fake.Calls)
	}
}

func TestLogoutRemovesTheLogin(t *testing.T) {
	h := newHarness(t)
	h.login(30 * time.Minute)
	if code, _, _ := h.run("", "logout"); code != 0 || h.stored().RefreshToken != "" {
		t.Errorf("exit = %d, stored = %+v", code, h.stored())
	}
}

func TestLoginMovesToAnotherMachine(t *testing.T) {
	from := newHarness(t)
	from.login(30 * time.Minute)
	code, line, stderr := from.run("", "login", "move")
	if code != 0 || from.stored().RefreshToken != "" {
		t.Fatalf("move: exit = %d, stderr = %q", code, stderr)
	}
	to := newHarness(t)
	if code, _, stderr := to.run(line, "login", "receive"); code != 0 || !strings.Contains(to.stored().RefreshToken, "old0") {
		t.Errorf("receive: exit = %d, stderr = %q", code, stderr)
	}
}
