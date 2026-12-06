package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/langtind/ctlkit"
	"github.com/langtind/ctlkit/session"

	"github.com/langtind/trumfctl/internal/trumf"
)

const (
	defaultLimit = 50
	maxLimit     = 500
	// pause is the wait between two receipts in an export, to be polite.
	pause = 300 * time.Millisecond
)

var (
	yearFlag  = ctlkit.Flag{Name: "year", Kind: ctlkit.Int, Value: "year", Help: "the year, default this year"}
	monthFlag = ctlkit.Flag{Name: "month", Kind: ctlkit.Int, Value: "1-12", Help: "the month, default this month"}
)

// commands is the command table, the single description of the command
// line. Add a command or a flag here and nowhere else.
func (a *App) commands() []ctlkit.Command {
	return []ctlkit.Command{
		{
			Name:    "login",
			Summary: "Log in on trumf.no in a browser and store the login",
			Long:    loginSteps,
			Flags: []ctlkit.Flag{
				{Name: "state-stdin", Kind: ctlkit.Bool, Help: "read a browser's storage state from stdin, for a login made in a browser driven by an agent"},
			},
			Run: a.login,
		},
		session.MoveCommand(a.Session, Name),
		session.ReceiveCommand(a.Session, Name),
		{
			Name:    "logout",
			Summary: "Remove the stored login",
			Run:     a.logout,
		},
		{
			Name:    "status",
			Summary: "Show whether a login is stored and how long it lasts, without calling Trumf",
			Flags:   []ctlkit.Flag{ctlkit.JSONFlag},
			Run:     a.status,
		},
		{
			Name:    "refresh",
			Summary: "Renew the stored login now",
			Flags:   []ctlkit.Flag{ctlkit.JSONFlag},
			Run:     a.refresh,
		},
		{
			Name:    "purchases",
			Summary: "List the purchases of a month, newest first",
			Long:    "Lists the purchases Trumf registered in KIWI, MENY, SPAR, Joker and the other NorgesGruppen stores: time, store, chain, total and Trumf bonus. trumf.no shows the last twelve months only. The id of each purchase is what receipt takes.",
			Flags:   []ctlkit.Flag{yearFlag, monthFlag, ctlkit.LimitFlag(defaultLimit, maxLimit), ctlkit.JSONFlag, ctlkit.FieldsFlag},
			Run:     a.purchases,
		},
		{
			Name:    "receipt",
			Summary: "Show one receipt with every line",
			Long:    "Every line has its text, EAN, quantity, unit price and amount. A deposit (pant) and a discount are lines of their own on a Trumf receipt; trumfctl marks a deposit line with deposit and gives a negative line its amount as discount. --raw prints the receipt object exactly as trumf.no gave it, to check what trumfctl reads from it.",
			Args:    []ctlkit.Arg{{Name: "purchase-id", Required: true, ID: true, Help: "the id, as purchases prints it"}},
			Flags:   []ctlkit.Flag{{Name: "raw", Kind: ctlkit.Bool, Help: "print the receipt object as trumf.no gave it"}, ctlkit.JSONFlag, ctlkit.FieldsFlag},
			Run:     a.receipt,
		},
		{
			Name:    "export",
			Summary: "Print every receipt of a year, with its lines, as one JSON document",
			Long:    "Fetches the list once and then each receipt, one request at a time. trumf.no shows the last twelve months only, so an older year comes out empty or partial. Give --month to export one month.",
			Flags:   []ctlkit.Flag{yearFlag, monthFlag},
			Run:     a.export,
		},
	}
}

const loginSteps = `Trumf logs in on id.trumf.no with a phone number, a password and a code sent by SMS. The password and the code never pass through ` + Name + `.

In a terminal: "` + Name + ` login" opens a browser on trumf.no with playwright-cli. Log in there, come back and press Enter. ` + Name + ` keeps the login cookie and closes the browser.

For an agent driving a browser: open https://www.trumf.no/trumf-profil with "playwright-cli open <url> --headed", let the user log in, run "playwright-cli state-save state.json", then "` + Name + ` login --state-stdin < state.json", and delete state.json.

The login is the trumf.no web login, not the Trumf app's, so the app stays logged in. It lasts a year and every use moves that a year ahead. It is kept in the system keyring, or in an encrypted file on a server (see the README). Move it to a server with "` + Name + ` login move".`

func (a *App) login(ctx context.Context, c *ctlkit.Call) error {
	var state []byte
	var err error
	if c.Bool("state-stdin") {
		state, err = c.ReadAll()
		if err != nil {
			return fmt.Errorf("read the browser state: %w", err)
		}
	} else if state, err = a.browserLogin(c); err != nil {
		return err
	}
	cookie, err := trumf.CookieFromBrowser(state)
	if err != nil {
		return err
	}
	// Check the cookie with Trumf before it is stored.
	login, err := a.Client.Session(ctx, cookie)
	if err != nil {
		return err
	}
	if err := a.Session.Save(login); err != nil {
		return fmt.Errorf("store the login: %w", err)
	}
	fmt.Fprintln(c.Stdout, "Logged in.")
	if !login.RefreshExpires.IsZero() {
		fmt.Fprintf(c.Stdout, "It renews itself, and lasts until %s if %s is not used before then.\n", login.RefreshExpires.In(a.Zone).Format("2006-01-02"), Name)
	}
	return nil
}

// browserLogin opens trumf.no in a browser with playwright-cli, waits for
// the user to log in, and returns the browser's storage state.
func (a *App) browserLogin(c *ctlkit.Call) ([]byte, error) {
	if !c.Interactive() {
		return nil, ctlkit.Usagef("a login without a terminal needs --state-stdin").
			WithHint(`run "%s help login" for the steps.`, Name)
	}
	pw, err := exec.LookPath("playwright-cli")
	if err != nil {
		return nil, ctlkit.Usagef("playwright-cli is not installed, and %s opens the browser with it", Name).
			WithHint(`install it with "npm install -g @playwright/cli", or log in another way, see "%s help login".`, Name)
	}
	browser := "-s=" + Name
	open := exec.Command(pw, browser, "open", "https://"+trumf.Host+"/trumf-profil", "--headed")
	if out, err := open.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("open the browser: %w: %s", err, strings.TrimSpace(string(out)))
	}
	// Leave the browser to close in the background. playwright-cli close
	// has been seen to hang.
	defer func() { _ = exec.Command(pw, browser, "close").Start() }()

	fmt.Fprintln(c.Stderr, "Log in on trumf.no in the browser that opened, with your phone number, password and the SMS code.")
	fmt.Fprint(c.Stderr, "Press Enter here when the page shows you logged in: ")
	if _, err := c.ReadLine(); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", Name+"-login-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "state.json")
	if out, err := exec.Command(pw, browser, "state-save", path).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("save the browser state: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return os.ReadFile(path)
}

func (a *App) logout(ctx context.Context, c *ctlkit.Call) error {
	if err := a.Session.Clear(); err != nil {
		return fmt.Errorf("remove the login: %w", err)
	}
	fmt.Fprintln(c.Stdout, "Removed the stored login. trumf.no and the Trumf app stay logged in.")
	return nil
}

// loginStatus is what status and refresh print.
type loginStatus struct {
	LoggedIn bool `json:"loggedIn"`
	// AccessExpires is when the access token runs out. It is renewed
	// before then, as long as RenewableUntil has not passed.
	AccessExpires string `json:"accessExpires,omitempty"`
	// RenewableUntil is when the user has to log in again unless the login
	// is used first. Every use moves it.
	RenewableUntil string `json:"renewableUntil,omitempty"`
}

func (a *App) loginStatus() (loginStatus, error) {
	login, err := a.Session.Load()
	if errors.Is(err, session.ErrNotLoggedIn) {
		return loginStatus{}, nil
	}
	if err != nil {
		return loginStatus{}, err
	}
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	status := loginStatus{AccessExpires: stamp(login.AccessExpires), RenewableUntil: stamp(login.RefreshExpires)}
	status.LoggedIn = login.RefreshToken != "" && (login.RefreshExpires.IsZero() || a.Now().Before(login.RefreshExpires))
	return status, nil
}

func (a *App) status(ctx context.Context, c *ctlkit.Call) error {
	status, err := a.loginStatus()
	if err != nil {
		return err
	}
	return c.Print(status, func(w io.Writer) { a.renderStatus(w, status) })
}

func (a *App) refresh(ctx context.Context, c *ctlkit.Call) error {
	login, err := a.Session.Load()
	if err != nil {
		return loginError(err)
	}
	if _, err := a.Session.Refresh(ctx, login.AccessToken); err != nil {
		return loginError(err)
	}
	return a.status(ctx, c)
}

// yearMonth reads --year and --month, with this month as the default.
func (a *App) yearMonth(c *ctlkit.Call) (int, int, error) {
	now := a.Now().In(a.Zone)
	year, month := now.Year(), int(now.Month())
	if c.Given("year") {
		year = c.Int("year")
		if !c.Given("month") {
			month = 12
			if year == now.Year() {
				month = int(now.Month())
			}
		}
	}
	if c.Given("month") {
		month = c.Int("month")
	}
	if year < 2000 || year > 2100 {
		return 0, 0, ctlkit.Usagef("--year takes a year such as %d, not %d", now.Year(), year)
	}
	if month < 1 || month > 12 {
		return 0, 0, ctlkit.Usagef("--month takes 1 to 12, not %d", month)
	}
	return year, month, nil
}

// purchaseList is what purchases prints.
type purchaseList struct {
	Year      int              `json:"year"`
	Month     int              `json:"month"`
	Total     float64          `json:"total"`
	Purchases []trumf.Purchase `json:"items"`
	Truncated bool             `json:"truncated"`
}

// inMonth keeps the purchases of one month. A purchase time is written
// as trumf.no gives it and starts with the date.
func inMonth(purchases []trumf.Purchase, year, month int) []trumf.Purchase {
	prefix := fmt.Sprintf("%04d-%02d", year, month)
	kept := []trumf.Purchase{}
	for _, p := range purchases {
		if strings.HasPrefix(p.Time, prefix) {
			kept = append(kept, p)
		}
	}
	return kept
}

func (a *App) purchases(ctx context.Context, c *ctlkit.Call) error {
	year, month, err := a.yearMonth(c)
	if err != nil {
		return err
	}
	limit := c.Int("limit")
	if limit < 1 || limit > maxLimit {
		return ctlkit.Usagef("--limit takes 1 to %d, not %d", maxLimit, limit)
	}
	if err := a.authorize(ctx); err != nil {
		return err
	}
	all, err := a.Client.Purchases(ctx)
	if err != nil {
		return err
	}
	list := purchaseList{Year: year, Month: month, Purchases: inMonth(all, year, month)}
	for _, p := range list.Purchases {
		list.Total += p.Total
	}
	list.Total = round(list.Total)
	if len(list.Purchases) > limit {
		list.Purchases, list.Truncated = list.Purchases[:limit], true
	}
	return c.Print(list, func(w io.Writer) { renderPurchases(w, list) })
}

func (a *App) receipt(ctx context.Context, c *ctlkit.Call) error {
	if err := a.authorize(ctx); err != nil {
		return err
	}
	if c.Bool("raw") {
		raw, err := a.Client.ReceiptRaw(ctx, c.Arg(0))
		if err != nil {
			return withIDHint(err)
		}
		return c.PrintJSON(raw)
	}
	r, err := a.Client.Receipt(ctx, c.Arg(0))
	if err != nil {
		return withIDHint(err)
	}
	return c.Print(r, func(w io.Writer) { renderReceipt(w, r) })
}

// exported is what export prints.
type exported struct {
	Year     int              `json:"year"`
	Months   []int            `json:"months"`
	Receipts []*trumf.Receipt `json:"receipts"`
}

func (a *App) export(ctx context.Context, c *ctlkit.Call) error {
	year, month, err := a.yearMonth(c)
	if err != nil {
		return err
	}
	months := []int{month}
	if !c.Given("month") {
		months = months[:0]
		for m := 1; m <= month; m++ {
			months = append(months, m)
		}
	}
	if err := a.authorize(ctx); err != nil {
		return err
	}
	all, err := a.Client.Purchases(ctx)
	if err != nil {
		return err
	}
	out := exported{Year: year, Months: months, Receipts: []*trumf.Receipt{}}
	for _, m := range months {
		purchases := inMonth(all, year, m)
		c.Note("%d-%02d: %d purchases", year, m, len(purchases))
		for _, p := range purchases {
			if !p.HasReceipt {
				continue
			}
			time.Sleep(pause)
			r, err := a.Client.Receipt(ctx, p.ID)
			if err != nil {
				return fmt.Errorf("receipt %s: %w", p.ID, err)
			}
			fillFrom(r, p)
			out.Receipts = append(out.Receipts, r)
		}
	}
	return c.PrintJSON(out)
}

// fillFrom takes what a receipt page left out from the purchase in the list.
func fillFrom(r *trumf.Receipt, p trumf.Purchase) {
	if r.Time == "" {
		r.Time = p.Time
	}
	if r.Store == "" {
		r.Store, r.Chain = p.Store, p.Chain
	}
	if r.Total == 0 {
		r.Total = p.Total
	}
	if r.Bonus == 0 {
		r.Bonus = p.Bonus
	}
}

// withIDHint tells where the ids come from when Trumf does not know one.
func withIDHint(err error) error {
	if ctlkit.KindOf(err) != ctlkit.KindNotFound {
		return err
	}
	return ctlkit.NotFoundf("%w", err).WithHint(`run "%s purchases" to see the ids.`, Name)
}

func round(f float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'f', 2, 64), 64)
	return v
}

// money writes an amount the Norwegian way, with a comma.
func money(f float64) string {
	return strings.Replace(strconv.FormatFloat(f, 'f', 2, 64), ".", ",", 1)
}
