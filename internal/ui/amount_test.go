package ui

import (
	"strings"
	"testing"
)

func TestDecimalToBaseUnits(t *testing.T) {
	n, err := DecimalToBaseUnits("12.5", 6)
	if err != nil {
		t.Fatal(err)
	}
	if n.String() != "12500000" {
		t.Fatalf("got %s", n.String())
	}
	if _, err := DecimalToBaseUnits("12.1234567", 6); err == nil {
		t.Fatal("over-precision should fail")
	}
	if _, err := DecimalToBaseUnits("0", 18); err == nil {
		t.Fatal("zero should fail")
	}
	if _, err := DecimalToBaseUnits("-1", 18); err == nil {
		t.Fatal("negative should fail")
	}
	if _, err := DecimalToBaseUnits(strings.Repeat("9", 78), 0); err == nil {
		t.Fatal("bitlen overflow should fail")
	}
}
