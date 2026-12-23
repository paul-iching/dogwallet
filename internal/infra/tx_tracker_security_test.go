package infra

import (
	"context"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestReceiptMustMatchTrackedTransaction(t *testing.T) {
	h := common.HexToHash("0x01")
	r := &types.Receipt{TxHash: h, BlockHash: common.HexToHash("0x02"), Status: 1, BlockNumber: big.NewInt(12)}
	if !validReceipt(r, h) || validReceipt(r, r.BlockHash) {
		t.Fatal("receipt identity")
	}
	r.BlockNumber = nil
	if validReceipt(r, h) {
		t.Fatal("missing height")
	}
}

func TestBTCStatusBindsTransactionID(t *testing.T) {
	tracker := NewTxTracker(nil, "https://example.invalid", nil)
	tx := TrackedTx{Hash: strings.Repeat("1", 64)}
	for _, id := range []string{strings.Repeat("2", 64), tx.Hash} {
		tracker.httpClient.Transport = priceTransport(func(*http.Request) (*http.Response, error) {
			body := fmt.Sprintf(`{"txid":"%s","status":{"confirmed":true,"block_height":123}}`, id)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		status, _, changed := tracker.checkBTCTx(context.Background(), tx)
		if changed != (id == tx.Hash) || changed && status != StatusConfirmed {
			t.Fatal("incorrect confirmation")
		}
	}
}
