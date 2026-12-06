package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/langtind/trumfctl/internal/trumf"
)

// Output is Markdown, which reads well both in a terminal and when an agent
// relays it into a chat. What the service returned is printed on one line,
// so that a line break in a name cannot pass for structure.

func renderPurchases(w io.Writer, list purchaseList) {
	fmt.Fprintf(w, "# Purchases %04d-%02d\n", list.Year, list.Month)
	if len(list.Purchases) == 0 {
		fmt.Fprintln(w, "\nNo purchases.")
		return
	}
	fmt.Fprintf(w, "\nTotal: %s kr\n\n", money(list.Total))
	for _, p := range list.Purchases {
		fmt.Fprintf(w, "- %s %s: %s kr\n", p.Time, oneLine(p.Store), money(p.Total))
		field(w, "Chain", p.Chain)
		if p.Bonus != 0 {
			field(w, "Bonus", money(p.Bonus)+" kr")
		}
		if !p.HasReceipt {
			field(w, "Receipt", "none")
		}
		field(w, "id", p.ID)
	}
	if list.Truncated {
		fmt.Fprintln(w, "\nThere are more. Raise --limit to see them.")
	}
}

func renderReceipt(w io.Writer, r *trumf.Receipt) {
	fmt.Fprintf(w, "# %s\n\n", oneLine(r.Store))
	fmt.Fprintf(w, "id: %s\n", r.ID)
	if r.Time != "" {
		fmt.Fprintf(w, "Time: %s\n", r.Time)
	}
	if r.Chain != "" {
		fmt.Fprintf(w, "Chain: %s\n", r.Chain)
	}
	fmt.Fprintf(w, "Total: %s kr\n", money(r.Total))
	if r.Bonus != 0 {
		fmt.Fprintf(w, "Bonus: %s kr\n", money(r.Bonus))
	}
	fmt.Fprintln(w)
	if len(r.Lines) == 0 {
		fmt.Fprintln(w, "No lines.")
		return
	}
	for _, l := range r.Lines {
		fmt.Fprintf(w, "- %s: %s kr\n", oneLine(l.Name), money(l.Amount))
		qty := strconv.FormatFloat(l.Quantity, 'f', -1, 64)
		if l.Unit != "" {
			qty += " " + l.Unit
		}
		field(w, "Quantity", qty)
		if l.UnitPrice != 0 {
			field(w, "Unit price", money(l.UnitPrice)+" kr")
		}
		if l.Discount != 0 {
			field(w, "Discount", money(l.Discount)+" kr")
		}
		if l.Deposit {
			field(w, "Deposit", "yes")
		}
		field(w, "EAN", l.EAN)
	}
}

func (a *App) renderStatus(w io.Writer, status loginStatus) {
	switch {
	case !status.LoggedIn && status.RenewableUntil == "":
		fmt.Fprintf(w, "Not logged in. Run \"%s login\".\n", Name)
	case !status.LoggedIn:
		fmt.Fprintf(w, "The login ran out at %s. Run \"%s login\" again.\n", a.local(status.RenewableUntil), Name)
	default:
		fmt.Fprintln(w, "Logged in.")
		if status.AccessExpires != "" {
			fmt.Fprintf(w, "Access token until: %s\n", a.local(status.AccessExpires))
		}
		if status.RenewableUntil != "" {
			fmt.Fprintf(w, "Renews itself until: %s\n", a.local(status.RenewableUntil))
			fmt.Fprintln(w, "Every use moves that date, so the login lasts as long as it is used now and then.")
		}
	}
}

// local shows a time in the user's zone, still as RFC 3339. A value that is
// not a time is shown as it is.
func (a *App) local(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return stamp
	}
	return t.In(a.Zone).Format(time.RFC3339)
}

// field writes one indented line under a list item, and nothing for an
// empty value.
func field(w io.Writer, label, value string) {
	if value != "" {
		fmt.Fprintf(w, "  %s: %s\n", label, oneLine(value))
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
