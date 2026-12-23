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
	binary.LittleEndian.PutUint64(body[80:88], 1_000_000)
	binary.LittleEndian.PutUint16(body[88:90], 50)
	binary.LittleEndian.PutUint64(body[90:98], 100)
	binary.LittleEndian.PutUint64(body[98:106], 5_000_000)
	binary.LittleEndian.PutUint16(body[106:108], 150)
	buf = append(buf, body...)

	bps, maxFee, ok := parseToken2022Fee(buf)
	if !ok || bps != 150 || maxFee != 5_000_000 {
		t.Fatalf("TLV 解析失败: ok=%v bps=%d maxFee=%d", ok, bps, maxFee)
	}

	if bps, maxFee, ok := parseToken2022FeeAtEpoch(buf, 99); !ok || bps != 50 || maxFee != 1_000_000 {
		t.Fatal("older epoch fee mismatch")
	}
	if bps, maxFee, ok := parseToken2022FeeAtEpoch(buf, 100); !ok || bps != 150 || maxFee != 5_000_000 {
		t.Fatal("new epoch fee mismatch")
	}

	wallet := solana.MustPublicKeyFromBase58("9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin")
	mint := solana.MustPublicKeyFromBase58("EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v")
	classic, _, _ := findAssociatedTokenAddress(wallet, mint, solana.TokenProgramID)
	t2022, _, _ := findAssociatedTokenAddress(wallet, mint, Token2022ProgramID)
	if classic.Equals(t2022) {
		t.Fatal("SPL 与 Token-2022 ATA 必须区分")
	}
}
