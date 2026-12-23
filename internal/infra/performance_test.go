package infra

import "testing"

func TestComputeYieldCurveMatchesSpecExample(t *testing.T) {
	marks := []PortfolioMark{
		{ETHQty: 1, ETHUSD: 100, CreatedAt: 1},
		{ETHQty: 3, ETHUSD: 100, CreatedAt: 2},
		{ETHQty: 3, ETHUSD: 110, CreatedAt: 3},
		{ETHQty: 1, ETHUSD: 110, CreatedAt: 4},
		{ETHQty: 1, ETHUSD: 105, CreatedAt: 5},
	}
	pts := ComputeYieldCurve(marks)
	if len(pts) != 5 {
		t.Fatalf("len=%d", len(pts))
	}
	if pts[0].YieldUSD != 0 || pts[1].YieldUSD != 0 {
		t.Fatalf("transfers should not create yield, got %+v", pts)
	}
	if pts[2].YieldUSD != 30 {
		t.Fatalf("expected 30 after price rise, got %v", pts[2].YieldUSD)
	}
	if pts[3].YieldUSD != 30 {
		t.Fatalf("expected 30 after outflow, got %v", pts[3].YieldUSD)
	}
	if pts[4].YieldUSD != 25 {
		t.Fatalf("expected 25 after drop, got %v", pts[4].YieldUSD)
	}
}
