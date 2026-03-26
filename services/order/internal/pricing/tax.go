package pricing

import (
	"fmt"
	"strings"
)

// TaxResult holds the full tax breakdown for a transaction.
type TaxResult struct {
	Subtotal  float64          `json:"subtotal"`
	TaxRate   float64          `json:"tax_rate"`   // as a decimal, e.g. 0.11 for 11%
	TaxAmount float64          `json:"tax_amount"`
	Total     float64          `json:"total"`
	Breakdown []TaxBreakdown   `json:"breakdown"` // each component (base + local)
	Currency  string           `json:"currency"`
}

// TaxBreakdown is one line item in the tax calculation (e.g. "VAT", "GST",
// "State Sales Tax").
type TaxBreakdown struct {
	Name   string  `json:"name"`
	Rate   float64 `json:"rate"`   // decimal
	Amount float64 `json:"amount"` // computed amount
}

// taxRule describes the tax regime for a country.
type taxRule struct {
	// baseName is the primary tax label (e.g. "VAT", "GST", "PPN").
	baseName string
	// baseRate is the national rate as a decimal.
	baseRate float64
	// stateTax maps US state codes to their additional sales-tax rates.
	// Empty for non-US jurisdictions.
	stateTax map[string]float64
	// currency is the native currency for this jurisdiction (informational).
	currency string
}

// taxRules maps ISO 3166-1 alpha-2 country codes to their tax rule.
//
// US: no federal sales tax — each state levies its own rate (0–10%).
// EU member states: VAT ranging from 17% (LU) to 27% (HU).
// ID (Indonesia): PPN (Pajak Pertambahan Nilai) 11%.
// SG (Singapore): GST 9% (raised from 8% on 2024-01-01).
// JP (Japan): Consumption Tax 10% (reduced 8% for food not included here).
var taxRules = map[string]taxRule{
	// ---- United States (state-level sales tax, no federal) ----
	"US": {
		baseName: "Sales Tax",
		baseRate: 0.0, // federal: none
		currency: "USD",
		stateTax: map[string]float64{
			// Source: Tax Foundation state rates 2024 (average local+state combined)
			"AL": 0.04, "AZ": 0.056, "AR": 0.065, "CA": 0.0725,
			"CO": 0.029, "CT": 0.0635, "DE": 0.0, "FL": 0.06,
			"GA": 0.04, "HI": 0.04, "ID": 0.06, "IL": 0.0625,
			"IN": 0.07, "IA": 0.06, "KS": 0.065, "KY": 0.06,
			"LA": 0.0445, "ME": 0.055, "MD": 0.06, "MA": 0.0625,
			"MI": 0.06, "MN": 0.0688, "MS": 0.07, "MO": 0.04225,
			"MT": 0.0, "NE": 0.055, "NV": 0.0685, "NH": 0.0,
			"NJ": 0.06625, "NM": 0.05125, "NY": 0.04, "NC": 0.0475,
			"ND": 0.05, "OH": 0.0575, "OK": 0.045, "OR": 0.0,
			"PA": 0.06, "RI": 0.07, "SC": 0.06, "SD": 0.045,
			"TN": 0.07, "TX": 0.0625, "UT": 0.0485, "VT": 0.06,
			"VA": 0.053, "WA": 0.065, "WV": 0.06, "WI": 0.05,
			"WY": 0.04, "DC": 0.06,
		},
	},

	// ---- European Union — VAT rates by member state ----
	"DE": {baseName: "VAT", baseRate: 0.19, currency: "EUR"},
	"FR": {baseName: "VAT", baseRate: 0.20, currency: "EUR"},
	"IT": {baseName: "VAT", baseRate: 0.22, currency: "EUR"},
	"ES": {baseName: "VAT", baseRate: 0.21, currency: "EUR"},
	"NL": {baseName: "VAT", baseRate: 0.21, currency: "EUR"},
	"BE": {baseName: "VAT", baseRate: 0.21, currency: "EUR"},
	"PL": {baseName: "VAT", baseRate: 0.23, currency: "EUR"},
	"SE": {baseName: "VAT", baseRate: 0.25, currency: "EUR"},
	"AT": {baseName: "VAT", baseRate: 0.20, currency: "EUR"},
	"PT": {baseName: "VAT", baseRate: 0.23, currency: "EUR"},
	"HU": {baseName: "VAT", baseRate: 0.27, currency: "EUR"}, // highest in EU
	"RO": {baseName: "VAT", baseRate: 0.19, currency: "EUR"},
	"CZ": {baseName: "VAT", baseRate: 0.21, currency: "EUR"},
	"GR": {baseName: "VAT", baseRate: 0.24, currency: "EUR"},
	"LU": {baseName: "VAT", baseRate: 0.17, currency: "EUR"}, // lowest standard rate in EU
	"FI": {baseName: "VAT", baseRate: 0.255, currency: "EUR"},
	"DK": {baseName: "VAT", baseRate: 0.25, currency: "EUR"},
	"IE": {baseName: "VAT", baseRate: 0.23, currency: "EUR"},

	// ---- United Kingdom (post-Brexit) ----
	"GB": {baseName: "VAT", baseRate: 0.20, currency: "GBP"},

	// ---- Indonesia ----
	"ID": {baseName: "PPN", baseRate: 0.11, currency: "IDR"},

	// ---- Singapore ----
	"SG": {baseName: "GST", baseRate: 0.09, currency: "SGD"},

	// ---- Japan ----
	"JP": {baseName: "Consumption Tax", baseRate: 0.10, currency: "JPY"},

	// ---- Zero-tax jurisdictions ----
	"AE": {baseName: "VAT", baseRate: 0.05, currency: "USD"}, // UAE VAT 5%
	"BH": {baseName: "VAT", baseRate: 0.10, currency: "USD"}, // Bahrain 10%
}

// CalculateTax computes tax for amount in the given country and, for US
// transactions, the two-letter state code (e.g. "CA").
// Returns a fully populated TaxResult.
//
// If country is unrecognised, a zero-tax result is returned so orders are
// never hard-blocked by a missing tax rule.
func CalculateTax(amount float64, country, state string) (TaxResult, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	state = strings.ToUpper(strings.TrimSpace(state))

	if amount < 0 {
		return TaxResult{}, fmt.Errorf("pricing.CalculateTax: amount must be non-negative, got %.4f", amount)
	}

	rule, ok := taxRules[country]
	if !ok {
		// Unknown jurisdiction — return zero tax so the order can proceed.
		return TaxResult{
			Subtotal:  amount,
			TaxRate:   0,
			TaxAmount: 0,
			Total:     amount,
			Breakdown: []TaxBreakdown{{Name: "Tax", Rate: 0, Amount: 0}},
		}, nil
	}

	var breakdown []TaxBreakdown
	totalRate := rule.baseRate

	if country == "US" {
		// US: tax = state rate only (no federal sales tax).
		stateRate := rule.stateTax[state] // zero if state not found
		breakdown = append(breakdown, TaxBreakdown{
			Name:   fmt.Sprintf("%s State Sales Tax", state),
			Rate:   stateRate,
			Amount: roundTo(amount*stateRate, 2),
		})
		totalRate = stateRate
	} else {
		// Non-US: single national rate.
		breakdown = append(breakdown, TaxBreakdown{
			Name:   rule.baseName,
			Rate:   rule.baseRate,
			Amount: roundTo(amount*rule.baseRate, 2),
		})
	}

	taxAmount := roundTo(amount*totalRate, 2)
	total := roundTo(amount+taxAmount, 2)

	return TaxResult{
		Subtotal:  amount,
		TaxRate:   totalRate,
		TaxAmount: taxAmount,
		Total:     total,
		Breakdown: breakdown,
	}, nil
}

// TaxRateFor returns just the effective tax rate (0–1) for a country/state
// combination without computing amounts. Useful for UI display.
func TaxRateFor(country, state string) float64 {
	country = strings.ToUpper(strings.TrimSpace(country))
	state = strings.ToUpper(strings.TrimSpace(state))

	rule, ok := taxRules[country]
	if !ok {
		return 0
	}
	if country == "US" {
		return rule.stateTax[state]
	}
	return rule.baseRate
}

// SupportedCountries returns all country codes for which a tax rule exists.
func SupportedCountries() []string {
	out := make([]string, 0, len(taxRules))
	for k := range taxRules {
		out = append(out, k)
	}
	return out
}
