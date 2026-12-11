package modeladapter

import (
	"math"
	"testing"
)

func TestPricingCost(t *testing.T) {
	p := Pricing{InputPerMillionUSD: 3.0, OutputPerMillionUSD: 15.0}
	// 1000 input + 500 output: 1000*3/1e6 + 500*15/1e6 = 0.003 + 0.0075 = 0.0105
	got := p.Cost(1000, 500)
	if math.Abs(got-0.0105) > 1e-9 {
		t.Errorf("cost = %v, want 0.0105", got)
	}
	if !p.Priced() {
		t.Error("Priced should be true")
	}
	if (Pricing{}).Priced() {
		t.Error("zero pricing should not be Priced")
	}
	if (Pricing{}).Cost(1000, 1000) != 0 {
		t.Error("unpriced cost should be 0")
	}
}
