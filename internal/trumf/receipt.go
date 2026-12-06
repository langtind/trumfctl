package trumf

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Purchase is one purchase in the list on trumf.no.
type Purchase struct {
	ID         string  `json:"id"`
	Time       string  `json:"time"`
	Store      string  `json:"store"`
	Chain      string  `json:"chain"`
	Total      float64 `json:"total"`
	Bonus      float64 `json:"bonus"`
	HasReceipt bool    `json:"hasReceipt"`
}

// Line is one line of a receipt. Deposit and Discount say what kind of
// line it is, read from its text and its sign, since trumf.no gives them
// as lines of their own.
type Line struct {
	Name      string  `json:"name"`
	EAN       string  `json:"ean,omitempty"`
	Quantity  float64 `json:"quantity"`
	Unit      string  `json:"unit,omitempty"`
	UnitPrice float64 `json:"unitPrice,omitempty"`
	Amount    float64 `json:"amount"`
	Discount  float64 `json:"discount,omitempty"`
	Deposit   bool    `json:"deposit,omitempty"`
	Bonus     float64 `json:"bonus,omitempty"`
	VATRate   float64 `json:"vatRate,omitempty"`
}

// Receipt is one purchase with its lines.
type Receipt struct {
	ID    string  `json:"id"`
	Time  string  `json:"time"`
	Store string  `json:"store"`
	Chain string  `json:"chain"`
	Total float64 `json:"total"`
	Bonus float64 `json:"bonus"`
	Lines []Line  `json:"lines"`
}

// Chain names the chain from the store name that Trumf gives, such as
// "KIWI 123 Storgata". It is empty for a name it does not know.
func Chain(store string) string {
	upper := strings.ToUpper(store)
	for _, chain := range []string{"KIWI", "MENY", "SPAR", "JOKER", "NÆRBUTIKKEN", "GIGABOKS", "ODA"} {
		if strings.HasPrefix(upper, chain) || strings.Contains(upper, " "+chain+" ") {
			return chain
		}
	}
	return ""
}

func purchaseFrom(o map[string]any) (Purchase, bool) {
	id := text(o, "batchId", "batchid")
	if id == "" {
		return Purchase{}, false
	}
	if _, ok := o["belop"]; !ok {
		return Purchase{}, false
	}
	store := text(o, "beskrivelse", "butikkNavn")
	_, has := o["harKvittering"]
	return Purchase{
		ID:         id,
		Time:       text(o, "transaksjonsTidspunkt", "bonusberegningTidspunkt", "dato"),
		Store:      store,
		Chain:      Chain(store),
		Total:      number(o, "belop"),
		Bonus:      number(o, "bonus", "trumf", "trumftotal"),
		HasReceipt: !has || o["harKvittering"] == true,
	}, true
}

func receiptFrom(o map[string]any) Receipt {
	store := text(o, "butikkNavn", "beskrivelse", "butikk")
	r := Receipt{
		ID:    text(o, "batchId", "batchid"),
		Time:  text(o, "transaksjonsTidspunkt", "bonusberegningTidspunkt", "dato"),
		Store: store,
		Chain: Chain(store),
		Total: number(o, "belop", "totalBelop"),
		Bonus: number(o, "bonus", "trumf"),
		Lines: []Line{},
	}
	rows, _ := o["varelinjer"].([]any)
	for _, row := range rows {
		v, ok := row.(map[string]any)
		if !ok {
			continue
		}
		line := Line{
			Name:      text(v, "produktBeskrivelse", "vareTekst", "beskrivelse"),
			EAN:       text(v, "ean"),
			Quantity:  number(v, "antall"),
			Unit:      text(v, "enhetsType", "enhet"),
			UnitPrice: number(v, "enhetsPris", "stykkPris", "pris"),
			Amount:    number(v, "belop"),
			Discount:  number(v, "rabatt", "rabattBelop"),
			Bonus:     number(v, "bonus", "trumf"),
			VATRate:   number(v, "momsProsent"),
		}
		line.Deposit = strings.Contains(strings.ToUpper(line.Name), "PANT")
		if line.Discount == 0 && line.Amount < 0 && !line.Deposit {
			line.Discount = line.Amount
		}
		if line.UnitPrice == 0 && line.Quantity > 0 && line.Quantity == math.Trunc(line.Quantity) {
			line.UnitPrice = math.Round(line.Amount/line.Quantity*100) / 100
		}
		r.Lines = append(r.Lines, line)
	}
	return r
}

// text is the first of keys that holds a value, as a string. React Server
// Components write a missing value as "$undefined", a date as "$D" and the
// time, and a string that starts with "$" as "$$".
func text(o map[string]any, keys ...string) string {
	for _, key := range keys {
		switch v := o[key].(type) {
		case string:
			switch {
			case v == "$undefined" || v == "":
				continue
			case strings.HasPrefix(v, "$D"):
				return v[2:]
			case strings.HasPrefix(v, "$$"):
				return v[1:]
			}
			return v
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	return ""
}

// number is the first of keys that holds a number, also one written as a
// string with a decimal comma.
func number(o map[string]any, keys ...string) float64 {
	for _, key := range keys {
		switch v := o[key].(type) {
		case float64:
			return v
		case string:
			f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(v), ",", "."), 64)
			if err == nil {
				return f
			}
		}
	}
	return 0
}

// objects reads every JSON object out of a React Server Components payload.
// Each row is an id, a colon and a value. Rows that are not JSON, such as
// module references and text, are skipped.
func objects(payload string) []map[string]any {
	var found []map[string]any
	for _, row := range strings.Split(payload, "\n") {
		colon := strings.IndexByte(row, ':')
		if colon < 0 || colon > 8 {
			continue
		}
		value := row[colon+1:]
		if value == "" || (value[0] != '[' && value[0] != '{') {
			continue
		}
		var decoded any
		if json.Unmarshal([]byte(value), &decoded) != nil {
			continue
		}
		walk(decoded, &found)
	}
	return found
}

func walk(v any, found *[]map[string]any) {
	switch v := v.(type) {
	case map[string]any:
		*found = append(*found, v)
		for _, child := range v {
			walk(child, found)
		}
	case []any:
		for _, child := range v {
			walk(child, found)
		}
	}
}
