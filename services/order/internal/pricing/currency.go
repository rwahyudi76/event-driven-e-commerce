// Package pricing provides multi-currency conversion and regional tax
// calculation for the order service.
package pricing

import (
	"fmt"
	"math"
	"strings"
	"sync"
)

// SupportedCurrencies lists every currency code the platform handles.
var SupportedCurrencies = []string{"USD", "EUR", "GBP", "IDR", "JPY", "SGD"}

// exchangeRates holds the pivot rates relative to USD (1 USD = N units).
// In production, these are refreshed periodically from an FX API; for the
// MVP they are hardcoded and swappable at runtime via UpdateRates.
var (
	ratesMu = sync.RWMutex{}

	// Each value is "1 USD expressed in that currency".
	exchangeRates = map[string]float64{
		"USD": 1.0,
		"EUR": 0.92,
		"GBP": 0.79,
		"IDR": 16_250.0,
		"JPY": 151.50,
		"SGD": 1.34,
	}
)

// currencyMeta holds display metadata for formatting.
type currencyMeta struct {
	Symbol    string
	Precision int // decimal places for formatting
}

var currencyDisplay = map[string]currencyMeta{
	"USD": {Symbol: "$", Precision: 2},
	"EUR": {Symbol: "€", Precision: 2},
	"GBP": {Symbol: "£", Precision: 2},
	"IDR": {Symbol: "Rp", Precision: 0}, // IDR is typically shown without decimals
	"JPY": {Symbol: "¥", Precision: 0},  // JPY has no sub-unit in practice
	"SGD": {Symbol: "S$", Precision: 2},
}

// UpdateRates atomically replaces the exchange-rate table. Call this from a
// background goroutine that polls an FX API (e.g. openexchangerates.org).
// rates must be keyed by currency code and valued as "1 USD = N units".
func UpdateRates(rates map[string]float64) {
	ratesMu.Lock()
	defer ratesMu.Unlock()
	for k, v := range rates {
		exchangeRates[strings.ToUpper(k)] = v
	}
}

// Convert converts amount from currency from to currency to.
// It uses USD as the pivot currency:
//
//	amount_in_to = amount_in_from * (rate_to / rate_from)
//
// Returns an error when either currency code is unsupported or the amount
// is negative.
func Convert(amount float64, from, to string) (float64, error) {
	from = strings.ToUpper(from)
	to = strings.ToUpper(to)

	if amount < 0 {
		return 0, fmt.Errorf("pricing.Convert: amount must be non-negative, got %.4f", amount)
	}

	ratesMu.RLock()
	fromRate, fromOK := exchangeRates[from]
	toRate, toOK := exchangeRates[to]
	ratesMu.RUnlock()

	if !fromOK {
		return 0, fmt.Errorf("pricing.Convert: unsupported currency %q", from)
	}
	if !toOK {
		return 0, fmt.Errorf("pricing.Convert: unsupported currency %q", to)
	}
	if from == to {
		return roundTo(amount, currencyDisplay[to].Precision), nil
	}

	// Convert to USD pivot, then to target currency.
	amountUSD := amount / fromRate
	result := amountUSD * toRate
	return roundTo(result, currencyDisplay[to].Precision), nil
}

// FormatCurrency returns a human-readable string for amount in the given
// currency, e.g. "$12.50", "Rp 16,250", "¥1,520".
// Returns the amount formatted with the plain code if the currency is unknown.
func FormatCurrency(amount float64, currency string) string {
	currency = strings.ToUpper(currency)

	meta, ok := currencyDisplay[currency]
	if !ok {
		return fmt.Sprintf("%.2f %s", amount, currency)
	}

	rounded := roundTo(amount, meta.Precision)

	// Format number with thousands separator.
	formatted := formatNumber(rounded, meta.Precision)

	// For IDR we put a space between symbol and number; for others, no space.
	switch currency {
	case "IDR":
		return meta.Symbol + " " + formatted
	default:
		return meta.Symbol + formatted
	}
}

// GetRate returns the current exchange rate for currency relative to USD.
// Returns an error if the currency is unsupported.
func GetRate(currency string) (float64, error) {
	currency = strings.ToUpper(currency)
	ratesMu.RLock()
	rate, ok := exchangeRates[currency]
	ratesMu.RUnlock()
	if !ok {
		return 0, fmt.Errorf("pricing.GetRate: unsupported currency %q", currency)
	}
	return rate, nil
}

// IsSupportedCurrency returns true if the given code is in SupportedCurrencies.
func IsSupportedCurrency(code string) bool {
	code = strings.ToUpper(code)
	ratesMu.RLock()
	_, ok := exchangeRates[code]
	ratesMu.RUnlock()
	return ok
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// roundTo rounds f to n decimal places using standard rounding.
func roundTo(f float64, decimals int) float64 {
	if decimals < 0 {
		decimals = 0
	}
	pow := math.Pow10(decimals)
	return math.Round(f*pow) / pow
}

// formatNumber formats a float as a string with thousands separators and the
// given number of decimal places.
func formatNumber(f float64, decimals int) string {
	// Format with fixed decimals.
	raw := fmt.Sprintf("%.*f", decimals, f)

	// Split integer and fractional parts.
	parts := strings.SplitN(raw, ".", 2)
	intPart := parts[0]

	// Add thousands separators to the integer part.
	var sb strings.Builder
	start := 0
	if len(intPart) > 0 && intPart[0] == '-' {
		sb.WriteByte('-')
		start = 1
	}
	digits := intPart[start:]
	for i, ch := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			sb.WriteByte(',')
		}
		sb.WriteRune(ch)
	}

	if decimals > 0 && len(parts) == 2 {
		sb.WriteByte('.')
		sb.WriteString(parts[1])
	}
	return sb.String()
}
