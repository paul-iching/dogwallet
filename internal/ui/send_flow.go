package ui

import (
	"errors"
	"strings"
	"time"

	"dogwallet/internal/infra"
	"dogwallet/internal/model"
)

var (
	errEmptyTxHash     = errors.New("缺少真实交易哈希")
	errPlaceholderHash = errors.New("禁止使用占位交易哈希")
)

type SignedOutbound struct {
	Hash       string
	Chain      string
	ChainID    uint64
	From       string
	To         string
	Amount     string
	FeeDisplay string
	Nonce      uint64
	RawTxHex   string
	FirstInput string
	CanRBF     bool
	CreatedAt  int64
}

type CommitResult struct {
	Persisted   bool
	Broadcasted bool
}

func ValidateBroadcastHash(hash string) error {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return errEmptyTxHash
	}
	if strings.HasPrefix(hash, "pending-") {
		return errPlaceholderHash
	}
	return nil
}

func CommitSignedOutbound(
	persist func(SignedOutbound) error,
	broadcast func(SignedOutbound) error,
	track func(SignedOutbound),
	tx SignedOutbound,
) (CommitResult, error) {
	if err := ValidateBroadcastHash(tx.Hash); err != nil {
		return CommitResult{}, err
	}
	if tx.CreatedAt == 0 {
		tx.CreatedAt = time.Now().Unix()
	}
	if err := persist(tx); err != nil {
		return CommitResult{}, err
	}
	res := CommitResult{Persisted: true}
	if err := broadcast(tx); err != nil {
		return res, err
	}
	res.Broadcasted = true
	if track != nil {
		track(tx)
	}
	return res, nil
}

func PendingRecordFromSigned(acc model.AccountMeta, tx SignedOutbound) infra.TransactionRecord {
	from := tx.From
	if from == "" {
		from = SenderAddress(acc, tx.Chain)
	}
	created := tx.CreatedAt
	if created == 0 {
		created = time.Now().Unix()
	}
	return infra.TransactionRecord{
		Hash: tx.Hash, AccountID: acc.ID, Chain: tx.Chain, ChainID: tx.ChainID, Direction: "out",
		FromAddress: from, ToAddress: tx.To, AmountDisplay: tx.Amount, FeeDisplay: tx.FeeDisplay,
		Status: "pending", Nonce: tx.Nonce, RawTxHex: tx.RawTxHex, FirstInput: tx.FirstInput,
		CanRBF: tx.CanRBF, CreatedAt: created, UpdatedAt: created,
	}
}

func TrackedTxFromSigned(tx SignedOutbound) infra.TrackedTx {
	return infra.TrackedTx{
		Hash: tx.Hash, Chain: tx.Chain, ChainID: tx.ChainID,
		FromAddress: tx.From, Nonce: tx.Nonce, FirstInput: tx.FirstInput, CreatedAt: tx.CreatedAt,
	}
}
