package evm

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	"github.com/ethereum/go-ethereum/ethclient/simulated"
)

type simTestEnv struct {
	backend    *simulated.Backend
	client     simulated.Client
	privHex    string
	senderAddr common.Address
	recipient  common.Address
	chainID    *big.Int
}

func newSimTestEnv(t *testing.T) *simTestEnv {
	t.Helper()
	privKey, _ := crypto.HexToECDSA("4c0883a69102937d6231471b5dbb6204fe5129617082792ae468d01a3f362318")
	senderAddr := crypto.PubkeyToAddress(privKey.PublicKey)
	recipientAddr := common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8")

	initialBalance := new(big.Int).Mul(big.NewInt(100), big.NewInt(1e18))
	backend := simulated.NewBackend(types.GenesisAlloc{senderAddr: {Balance: initialBalance}})
	t.Cleanup(func() { _ = backend.Close() })

	chainID, _ := backend.Client().ChainID(context.Background())

	return &simTestEnv{
		backend: backend, client: backend.Client(),
		privHex:    hex.EncodeToString(crypto.FromECDSA(privKey)),
		senderAddr: senderAddr, recipient: recipientAddr, chainID: chainID,
	}
}

func (e *simTestEnv) sendPendingETH(t *testing.T, nonce uint64, amountWei, tipCap, feeCap *big.Int) common.Hash {
	t.Helper()
	privBytes, _ := hex.DecodeString(e.privHex)
	ecdsaKey, _ := crypto.ToECDSA(privBytes)
	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID: e.chainID, Nonce: nonce, GasTipCap: tipCap, GasFeeCap: feeCap, Gas: 21000, To: &e.recipient, Value: amountWei,
	})
	signedTx, _ := types.SignTx(tx, types.LatestSignerForChainID(e.chainID), ecdsaKey)
	if err := e.client.SendTransaction(context.Background(), signedTx); err != nil {
		t.Fatalf("发送交易失败: %v", err)
	}
	return signedTx.Hash()
}

func TestSpeedUpAndCancel_Integration(t *testing.T) {
	env := newSimTestEnv(t)
	ctx := context.Background()

	// Geth may still be indexing genesis. Do not mistake that state for a missing receipt.
	env.backend.Commit()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, err := env.client.TransactionReceipt(ctx, common.Hash{})
		if errors.Is(err, ethereum.NotFound) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	origHash := env.sendPendingETH(t, 0, big.NewInt(1e18), big.NewInt(1e9), big.NewInt(20e9))
	id := env.chainID.Uint64()
	if _, err := PrepareReplacement(ctx, env.client, origHash.Hex(), env.senderAddr.Hex(), id+1, false); err == nil {
		t.Fatal("accepted wrong chain")
	}
	if _, err := PrepareReplacement(ctx, env.client, origHash.Hex(), env.recipient.Hex(), id, false); err == nil {
		t.Fatal("accepted wrong owner")
	}
	plan, err := PrepareReplacement(ctx, env.client, origHash.Hex(), env.senderAddr.Hex(), id, false)
	if err != nil {
		t.Fatal(err)
	}
	blocked := errors.New("record unavailable")
	if _, err = plan.Submit(ctx, env.client, env.privHex, func(string) error { return blocked }); !errors.Is(err, blocked) {
		t.Fatalf("expected persistence veto, got %v", err)
	}
	plan.expires = time.Now().Add(-time.Second)
	if _, err = plan.Submit(ctx, env.client, env.privHex, nil); err == nil {
		t.Fatal("accepted expired plan")
	}
	bumpRes, err := SpeedUpTransaction(ctx, env.client, env.privHex, origHash.Hex())
	if err != nil {
		t.Fatalf("SpeedUpTransaction 失败: %v", err)
	}
	if bumpRes.NewFeeCap.Cmp(big.NewInt(22e9)) != 0 || bumpRes.NewTipCap.Cmp(big.NewInt(3e9)) != 0 {
		t.Fatalf("费率抬升不符: %+v", bumpRes)
	}
	env.backend.Commit()

	if receipt, err := env.client.TransactionReceipt(ctx, common.HexToHash(bumpRes.NewTxHash)); err != nil || receipt.Status != 1 {
		t.Fatalf("加速交易未确认: %v", err)
	}

	origHash2 := env.sendPendingETH(t, 1, big.NewInt(5e18), big.NewInt(2e9), big.NewInt(30e9))
	cancelRes, err := CancelTransaction(ctx, env.client, env.privHex, origHash2.Hex())
	if err != nil {
		t.Fatalf("CancelTransaction 失败: %v", err)
	}
	env.backend.Commit()

	if _, err := SpeedUpTransaction(ctx, env.client, env.privHex, cancelRes.NewTxHash); err == nil || !strings.Contains(err.Error(), "已上链确认") {
		t.Fatalf("期望拦截已确认交易: %v", err)
	}
}
