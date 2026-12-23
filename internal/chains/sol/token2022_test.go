package sol

import (
	"encoding/binary"
	"testing"

	"github.com/gagliardetto/solana-go"
)

func TestParseToken2022MintTLVAndATA(t *testing.T) {
	buf := make([]byte, 166)
	buf[44] = 6
	buf[165] = 1

	extHdr := make([]byte, 4)
	binary.LittleEndian.PutUint16(extHdr[0:2], 1)
	binary.LittleEndian.PutUint16(extHdr[2:4], 108)
	buf = append(buf, extHdr...)

	body := make([]byte, 108)
	binary.LittleEndian.PutUint64(body[90:98], 100)
	binary.LittleEndian.PutUint64(body[98:106], 5_000_000)
	binary.LittleEndian.PutUint16(body[106:108], 150)
	buf = append(buf, body...)

	bps, maxFee, ok := parseToken2022Fee(buf)
	if !ok || bps != 150 || maxFee != 5_000_000 {
		t.Fatalf("TLV 解析失败: ok=%v bps=%d maxFee=%d", ok, bps, maxFee)
	}

	wallet := solana.MustPublicKeyFromBase58("9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin")
	mint := solana.MustPublicKeyFromBase58("EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v")
	classic, _, err := findAssociatedTokenAddressWithProgram(wallet, mint, solana.TokenProgramID)
	if err != nil {
		t.Fatal(err)
	}
	t2022, _, err := findAssociatedTokenAddressWithProgram(wallet, mint, Token2022ProgramID)
	if err != nil {
		t.Fatal(err)
	}
	if classic.Equals(t2022) {
		t.Fatal("SPL 与 Token-2022 ATA 必须区分")
	}
	std, _, err := solana.FindAssociatedTokenAddress(wallet, mint)
	if err != nil {
		t.Fatal(err)
	}
	if !classic.Equals(std) {
		t.Fatalf("classic ATA should match solana-go helper: %s vs %s", classic, std)
	}
}
