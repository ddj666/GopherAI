package metrics

import (
	"GopherAI/config"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
)

// Quotes are frozen at submission. Integer rates are millionths per million
// tokens. Their products are trillionths of the configured currency.
type quote struct {
	currency, version string
	hit, miss, output int64
}
type Estimate struct {
	Currency  string  `json:"currency,omitempty"`
	Version   string  `json:"priceVersion,omitempty"`
	Estimated *string `json:"estimated"`
	Known     *string `json:"knownSubtotal,omitempty"`
	Complete  bool    `json:"complete"`
	Unpriced  int     `json:"unpriced"`
}

var ratePattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,6})?$`)
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
var versionPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

func rate(s string) (int64, bool) {
	if !ratePattern.MatchString(s) {
		return 0, false
	}
	n, f, _ := strings.Cut(s, ".")
	i, err := strconv.ParseInt(n+f+strings.Repeat("0", 6-len(f)), 10, 64)
	return i, err == nil
}
func price(p config.Pricing, name string) quote {
	if !p.Enabled || !currencyPattern.MatchString(p.Currency) {
		return quote{}
	}
	var q quote
	for _, v := range p.Models {
		if v.Name != name {
			continue
		}
		if q.version != "" || !versionPattern.MatchString(v.Version) {
			return quote{}
		}
		hit, a := rate(v.Hit)
		miss, b := rate(v.Miss)
		out, c := rate(v.Output)
		if !a || !b || !c {
			return quote{}
		}
		q = quote{p.Currency, v.Version, hit, miss, out}
	}
	return q
}

func (r ModelDetail) amount() *big.Int {
	q := r.price
	if q.version == "" || r.CacheInvalid || r.Input == nil || r.Output == nil || *r.Input < 0 || *r.Output < 0 {
		return nil
	}
	hit := int64(0)
	if r.Hit != nil {
		hit = *r.Hit
		if r.pricing.known && hit != r.pricing.hit {
			return nil
		}
	} else if r.pricing.known {
		hit = r.pricing.hit
	} else if q.hit != q.miss && *r.Input != 0 {
		return nil
	}
	if hit < 0 || hit > *r.Input {
		return nil
	}
	var total, tmp big.Int
	for _, pair := range [][2]int64{{hit, q.hit}, {*r.Input - hit, q.miss}, {*r.Output, q.output}} {
		total.Add(&total, tmp.Mul(big.NewInt(pair[0]), big.NewInt(pair[1])))
	}
	return &total
}
func estimate(rows []ModelDetail) Estimate {
	var e Estimate
	var total big.Int
	count := 0
	for _, r := range rows {
		if !r.Submitted {
			continue
		}
		count++
		if r.price.version != "" {
			if e.Version != "" && (r.price.currency != e.Currency || r.price.version != e.Version) {
				return Estimate{Unpriced: count}
			}
			e.Currency, e.Version = r.price.currency, r.price.version
		}
		if v := r.amount(); v != nil {
			total.Add(&total, v)
		} else {
			e.Unpriced++
		}
	}
	e.Complete = e.Unpriced == 0
	if e.Complete || count > e.Unpriced {
		s := amountText(&total)
		if e.Complete {
			e.Estimated = &s
		} else {
			e.Known = &s
		}
	}
	return e
}

// Rates already yield integer trillionths. Place the decimal point
// directly, without converting the same value to a rational and back.
func amountText(n *big.Int) string {
	if n.Sign() == 0 {
		return "0"
	}
	digits := n.String()
	if len(digits) <= 12 {
		digits = "0000000000000"[:13-len(digits)] + digits
	}
	cut := len(digits) - 12
	tail := strings.TrimRight(digits[cut:], "0")
	if tail == "" {
		return digits[:cut]
	}
	return digits[:cut] + "." + tail
}

// Only cache a single unambiguous immutable price, by value. A change in
// any setting forces validation again. Multi-row tables still check duplicates.
type quoteEntry struct {
	currency string
	model    config.ModelPrice
	value    quote
}

var lastQuote atomic.Pointer[quoteEntry]

func submissionPrice(p config.Pricing, name string) quote {
	if !p.Enabled || len(p.Models) != 1 || p.Models[0].Name != name {
		return price(p, name)
	}
	if q := lastQuote.Load(); q != nil && q.currency == p.Currency && q.model == p.Models[0] {
		return q.value
	}
	v := price(p, name)
	if v.version != "" {
		lastQuote.Store(&quoteEntry{p.Currency, p.Models[0], v})
	}
	return v
}

func (a *Attempt) Submit() {
	if a.meter != nil {
		a.row.price = submissionPrice(config.ModelPricing(), config.ChatModel)
	}
}
