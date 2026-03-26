package pricing_test

import (
	"math"
	"testing"

	"gitlab.com/w11ga/event-driven-ecommerce/order/internal/pricing"
)

// tolerance used for floating-point comparisons.
const eps = 0.01

func floatClose(a, b float64) bool {
	return math.Abs(a-b) <= eps
}

// ---------------------------------------------------------------------------
// Currency conversion tests
// ---------------------------------------------------------------------------

func TestConvert_SameCurrency(t *testing.T) {
	result, err := pricing.Convert(100.0, "USD", "USD")
	if err != nil {
		t.Fatalf("Convert same currency: %v", err)
	}
	if !floatClose(result, 100.0) {
		t.Errorf("expected 100.00, got %.4f", result)
	}
}

func TestConvert_USDToEUR(t *testing.T) {
	// 1 USD = 0.92 EUR → 100 USD = 92 EUR
	result, err := pricing.Convert(100.0, "USD", "EUR")
	if err != nil {
		t.Fatalf("Convert USD→EUR: %v", err)
	}
	if !floatClose(result, 92.0) {
		t.Errorf("expected ~92.00 EUR, got %.4f", result)
	}
}

func TestConvert_USDToIDR(t *testing.T) {
	// 1 USD = 16,250 IDR → 10 USD = 162,500 IDR
	result, err := pricing.Convert(10.0, "USD", "IDR")
	if err != nil {
		t.Fatalf("Convert USD→IDR: %v", err)
	}
	if !floatClose(result, 162_500.0) {
		t.Errorf("expected ~162500 IDR, got %.2f", result)
	}
}

func TestConvert_EURToGBP(t *testing.T) {
	// EUR→USD→GBP: 100 EUR / 0.92 * 0.79 = ~85.87 GBP
	result, err := pricing.Convert(100.0, "EUR", "GBP")
	if err != nil {
		t.Fatalf("Convert EUR→GBP: %v", err)
	}
	expected := 100.0 / 0.92 * 0.79
	if !floatClose(result, expected) {
		t.Errorf("expected ~%.2f GBP, got %.4f", expected, result)
	}
}

func TestConvert_JPYToSGD(t *testing.T) {
	result, err := pricing.Convert(15150.0, "JPY", "SGD")
	if err != nil {
		t.Fatalf("Convert JPY→SGD: %v", err)
	}
	// 15150 JPY / 151.50 = 100 USD * 1.34 = 134 SGD
	if !floatClose(result, 134.0) {
		t.Errorf("expected ~134.00 SGD, got %.4f", result)
	}
}

func TestConvert_ZeroAmount(t *testing.T) {
	result, err := pricing.Convert(0, "USD", "EUR")
	if err != nil {
		t.Fatalf("Convert zero: %v", err)
	}
	if result != 0 {
		t.Errorf("expected 0, got %.4f", result)
	}
}

func TestConvert_NegativeAmount_Error(t *testing.T) {
	_, err := pricing.Convert(-1.0, "USD", "EUR")
	if err == nil {
		t.Fatal("expected error for negative amount, got nil")
	}
}

func TestConvert_UnknownFromCurrency_Error(t *testing.T) {
	_, err := pricing.Convert(100.0, "XYZ", "USD")
	if err == nil {
		t.Fatal("expected error for unknown currency XYZ, got nil")
	}
}

func TestConvert_UnknownToCurrency_Error(t *testing.T) {
	_, err := pricing.Convert(100.0, "USD", "ABC")
	if err == nil {
		t.Fatal("expected error for unknown currency ABC, got nil")
	}
}

func TestIsSupportedCurrency(t *testing.T) {
	for _, code := range pricing.SupportedCurrencies {
		if !pricing.IsSupportedCurrency(code) {
			t.Errorf("IsSupportedCurrency(%q) = false, want true", code)
		}
	}
	if pricing.IsSupportedCurrency("XYZ") {
		t.Error("IsSupportedCurrency(XYZ) = true, want false")
	}
}

func TestFormatCurrency_USD(t *testing.T) {
	got := pricing.FormatCurrency(1234.56, "USD")
	if got != "$1,234.56" {
		t.Errorf("FormatCurrency USD: expected '$1,234.56', got %q", got)
	}
}

func TestFormatCurrency_EUR(t *testing.T) {
	got := pricing.FormatCurrency(1000.0, "EUR")
	if got != "€1,000.00" {
		t.Errorf("FormatCurrency EUR: expected '€1,000.00', got %q", got)
	}
}

func TestFormatCurrency_IDR(t *testing.T) {
	got := pricing.FormatCurrency(16250.0, "IDR")
	if got != "Rp 16,250" {
		t.Errorf("FormatCurrency IDR: expected 'Rp 16,250', got %q", got)
	}
}

func TestFormatCurrency_JPY(t *testing.T) {
	got := pricing.FormatCurrency(1520.0, "JPY")
	if got != "¥1,520" {
		t.Errorf("FormatCurrency JPY: expected '¥1,520', got %q", got)
	}
}

func TestFormatCurrency_UnknownCode(t *testing.T) {
	got := pricing.FormatCurrency(50.0, "XYZ")
	if got == "" {
		t.Error("FormatCurrency with unknown code should return non-empty string")
	}
}

func TestUpdateRates_Refreshes(t *testing.T) {
	// Temporarily set EUR rate to a non-standard value.
	pricing.UpdateRates(map[string]float64{"EUR": 1.0})
	result, _ := pricing.Convert(100.0, "USD", "EUR")
	if !floatClose(result, 100.0) {
		t.Errorf("after UpdateRates EUR=1.0: expected 100.00, got %.4f", result)
	}
	// Restore.
	pricing.UpdateRates(map[string]float64{"EUR": 0.92})
}

// ---------------------------------------------------------------------------
// Tax calculation tests
// ---------------------------------------------------------------------------

func TestCalculateTax_Indonesia(t *testing.T) {
	// PPN 11%: 100 → tax 11 → total 111
	res, err := pricing.CalculateTax(100.0, "ID", "")
	if err != nil {
		t.Fatalf("CalculateTax ID: %v", err)
	}
	if !floatClose(res.TaxRate, 0.11) {
		t.Errorf("ID tax rate: expected 0.11, got %.4f", res.TaxRate)
	}
	if !floatClose(res.TaxAmount, 11.0) {
		t.Errorf("ID tax amount: expected 11.00, got %.4f", res.TaxAmount)
	}
	if !floatClose(res.Total, 111.0) {
		t.Errorf("ID total: expected 111.00, got %.4f", res.Total)
	}
	if res.Subtotal != 100.0 {
		t.Errorf("ID subtotal: expected 100.00, got %.4f", res.Subtotal)
	}
}

func TestCalculateTax_Singapore(t *testing.T) {
	// GST 9%: 200 → tax 18 → total 218
	res, err := pricing.CalculateTax(200.0, "SG", "")
	if err != nil {
		t.Fatalf("CalculateTax SG: %v", err)
	}
	if !floatClose(res.TaxRate, 0.09) {
		t.Errorf("SG tax rate: expected 0.09, got %.4f", res.TaxRate)
	}
	if !floatClose(res.TaxAmount, 18.0) {
		t.Errorf("SG tax amount: expected 18.00, got %.4f", res.TaxAmount)
	}
	if !floatClose(res.Total, 218.0) {
		t.Errorf("SG total: expected 218.00, got %.4f", res.Total)
	}
}

func TestCalculateTax_Japan(t *testing.T) {
	// Consumption Tax 10%: 500 → tax 50 → total 550
	res, err := pricing.CalculateTax(500.0, "JP", "")
	if err != nil {
		t.Fatalf("CalculateTax JP: %v", err)
	}
	if !floatClose(res.TaxRate, 0.10) {
		t.Errorf("JP tax rate: expected 0.10, got %.4f", res.TaxRate)
	}
	if !floatClose(res.TaxAmount, 50.0) {
		t.Errorf("JP tax amount: expected 50.00, got %.4f", res.TaxAmount)
	}
}

func TestCalculateTax_EU_Germany(t *testing.T) {
	// VAT 19%: 100 → tax 19 → total 119
	res, err := pricing.CalculateTax(100.0, "DE", "")
	if err != nil {
		t.Fatalf("CalculateTax DE: %v", err)
	}
	if !floatClose(res.TaxRate, 0.19) {
		t.Errorf("DE VAT rate: expected 0.19, got %.4f", res.TaxRate)
	}
}

func TestCalculateTax_EU_Hungary(t *testing.T) {
	// Hungary has EU's highest VAT at 27%
	res, err := pricing.CalculateTax(100.0, "HU", "")
	if err != nil {
		t.Fatalf("CalculateTax HU: %v", err)
	}
	if !floatClose(res.TaxRate, 0.27) {
		t.Errorf("HU VAT rate: expected 0.27, got %.4f", res.TaxRate)
	}
}

func TestCalculateTax_US_California(t *testing.T) {
	// CA state sales tax 7.25%: 100 → tax 7.25 → total 107.25
	res, err := pricing.CalculateTax(100.0, "US", "CA")
	if err != nil {
		t.Fatalf("CalculateTax US/CA: %v", err)
	}
	if !floatClose(res.TaxRate, 0.0725) {
		t.Errorf("CA tax rate: expected 0.0725, got %.6f", res.TaxRate)
	}
	if !floatClose(res.TaxAmount, 7.25) {
		t.Errorf("CA tax amount: expected 7.25, got %.4f", res.TaxAmount)
	}
}

func TestCalculateTax_US_Oregon_NoTax(t *testing.T) {
	// Oregon has no state sales tax.
	res, err := pricing.CalculateTax(100.0, "US", "OR")
	if err != nil {
		t.Fatalf("CalculateTax US/OR: %v", err)
	}
	if res.TaxRate != 0 {
		t.Errorf("OR tax rate: expected 0, got %.4f", res.TaxRate)
	}
	if res.TaxAmount != 0 {
		t.Errorf("OR tax amount: expected 0, got %.4f", res.TaxAmount)
	}
	if !floatClose(res.Total, 100.0) {
		t.Errorf("OR total: expected 100.00, got %.4f", res.Total)
	}
}

func TestCalculateTax_US_UnknownState(t *testing.T) {
	// Unknown state → zero tax (no hard error).
	res, err := pricing.CalculateTax(100.0, "US", "XX")
	if err != nil {
		t.Fatalf("CalculateTax US/XX: %v", err)
	}
	if res.TaxAmount != 0 {
		t.Errorf("unknown state: expected 0 tax, got %.4f", res.TaxAmount)
	}
}

func TestCalculateTax_ZeroAmount(t *testing.T) {
	res, err := pricing.CalculateTax(0.0, "SG", "")
	if err != nil {
		t.Fatalf("CalculateTax zero: %v", err)
	}
	if res.TaxAmount != 0 {
		t.Errorf("zero amount: expected 0 tax, got %.4f", res.TaxAmount)
	}
	if res.Total != 0 {
		t.Errorf("zero amount: expected total 0, got %.4f", res.Total)
	}
}

func TestCalculateTax_NegativeAmount_Error(t *testing.T) {
	_, err := pricing.CalculateTax(-10.0, "ID", "")
	if err == nil {
		t.Fatal("expected error for negative amount, got nil")
	}
}

func TestCalculateTax_UnknownCountry_ZeroTax(t *testing.T) {
	// Unknown country must not error; instead return zero-tax result.
	res, err := pricing.CalculateTax(100.0, "ZZ", "")
	if err != nil {
		t.Fatalf("CalculateTax unknown country: %v", err)
	}
	if res.TaxAmount != 0 {
		t.Errorf("unknown country: expected 0 tax, got %.4f", res.TaxAmount)
	}
	if !floatClose(res.Total, 100.0) {
		t.Errorf("unknown country: total should equal subtotal, got %.4f", res.Total)
	}
}

func TestCalculateTax_BreakdownPresent(t *testing.T) {
	res, _ := pricing.CalculateTax(100.0, "FR", "")
	if len(res.Breakdown) == 0 {
		t.Error("expected at least one breakdown entry")
	}
	var sum float64
	for _, b := range res.Breakdown {
		sum += b.Amount
	}
	if !floatClose(sum, res.TaxAmount) {
		t.Errorf("breakdown sum %.4f != TaxAmount %.4f", sum, res.TaxAmount)
	}
}

func TestTaxRateFor(t *testing.T) {
	tests := []struct {
		country string
		state   string
		want    float64
	}{
		{"ID", "", 0.11},
		{"SG", "", 0.09},
		{"JP", "", 0.10},
		{"DE", "", 0.19},
		{"US", "CA", 0.0725},
		{"US", "OR", 0.0},
		{"ZZ", "", 0.0},
	}
	for _, tt := range tests {
		got := pricing.TaxRateFor(tt.country, tt.state)
		if !floatClose(got, tt.want) {
			t.Errorf("TaxRateFor(%q, %q): expected %.4f, got %.4f",
				tt.country, tt.state, tt.want, got)
		}
	}
}
