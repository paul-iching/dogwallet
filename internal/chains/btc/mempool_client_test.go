package btc

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dogwallet/internal/infra"

	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/wire"
)

func TestAddressUTXOEndpointEscapesAndRejects(t *testing.T) {
	if _, err := addressUTXOEndpoint("https://mempool.space/api", "not-an-address"); err == nil {
		t.Fatal("期望拒绝无效地址")
	}
	if _, err := addressUTXOEndpoint("https://mempool.space/api", "../../evil"); err == nil {
		t.Fatal("期望拒绝路径注入")
	}
	got, err := addressUTXOEndpoint("https://mempool.space/api/", "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://mempool.space/api/address/bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4/utxo"
	if got != want {
		t.Fatalf("endpoint=%s want %s", got, want)
	}
}

func TestDecodeAddressSnapshotRequiresFields(t *testing.T) {
	if _, err := decodeAddressSnapshot(strings.NewReader(`[{"txid":"aa"}]`)); err == nil {
		t.Fatal("期望拒绝缺少字段的 UTXO")
	}
	tooBig := bytes.Repeat([]byte("a"), 16<<20+2)
	if _, err := decodeAddressSnapshot(bytes.NewReader(tooBig)); err == nil {
		t.Fatal("期望拒绝超大响应")
	}
}

func TestGetAddressUTXOsFiltersUnconfirmed(t *testing.T) {
	const addr = "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
	txid := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	txid2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, addr) {
			t.Errorf("path %s missing address", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"txid":"`+txid+`","vout":0,"value":10000,"status":{"confirmed":true}},{"txid":"`+txid2+`","vout":1,"value":20000,"status":{"confirmed":false}}]`)
	}))
	t.Cleanup(srv.Close)
	cli := NewMempoolClient(infra.NewRPCPool(), []string{srv.URL})
	all, err := cli.GetAddressUTXOs(context.Background(), addr, false)
	if err != nil || len(all) != 2 {
		t.Fatalf("all utxos=%v err=%v", all, err)
	}
	conf, err := cli.GetAddressUTXOs(context.Background(), addr, true)
	if err != nil || len(conf) != 1 || conf[0].TxID != txid {
		t.Fatalf("confirmed=%v err=%v", conf, err)
	}
}

func TestBroadcastTxMatchesTxID(t *testing.T) {
	tx := wire.NewMsgTx(2)
	hash, err := chainhash.NewHashFromStr("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	op := wire.OutPoint{Hash: *hash, Index: 0}
	tx.AddTxIn(wire.NewTxIn(&op, nil, nil))
	tx.AddTxOut(wire.NewTxOut(1000, []byte{0x6a}))
	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	rawHex := hex.EncodeToString(buf.Bytes())
	wantID := tx.TxHash().String()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.TrimSpace(string(body)) != rawHex {
			t.Errorf("unexpected body %s", body)
		}
		_, _ = io.WriteString(w, wantID)
	}))
	t.Cleanup(srv.Close)

	pool := infra.NewRPCPool()
	cli := NewMempoolClient(pool, []string{srv.URL})
	got, err := cli.BroadcastTx(context.Background(), rawHex)
	if err != nil || got != wantID {
		t.Fatalf("BroadcastTx=%s err=%v", got, err)
	}

	mismatch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	}))
	t.Cleanup(mismatch.Close)
	cli = NewMempoolClient(infra.NewRPCPool(), []string{mismatch.URL})
	if _, err := cli.BroadcastTx(context.Background(), rawHex); err == nil {
		t.Fatal("期望核对广播哈希")
	}
}
