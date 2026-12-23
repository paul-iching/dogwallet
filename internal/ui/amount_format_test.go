package ui

import (
	"math/big"
	"testing"
)

func TestFormatUnitsNoRounding(t *testing.T) {
	n, ok := new(big.Int).SetString("1234500", 10)
	if !ok {
		t.Fatal("parse")
	}
	if got := FormatUnits(n, 6); got != "1.2345" {
		t.Fatalf("got %s", got)
	}
	if got := FormatUnits(big.NewInt(1), 0); got != "1" {
		t.Fatalf("got %s", got)
	}
}
