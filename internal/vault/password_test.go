package vault

import "testing"

func TestValidateNewPasswordCountsTrimmedRunes(t *testing.T) {
	if err := validateNewPassword("short"); err == nil {
		t.Fatal("expected short password to fail")
	}
	if err := validateNewPassword("  12345678901  "); err == nil {
		t.Fatal("11 digits with spaces should fail")
	}
	if err := validateNewPassword("  123456789012  "); err != nil {
		t.Fatalf("12 digits with surrounding spaces should pass: %v", err)
	}
}
