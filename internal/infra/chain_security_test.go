package infra

import (
	"testing"

	"dogwallet/internal/model"
)

func TestSaveChainRejectsNetworkOverwrite(t *testing.T) {
	c, err := NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.db.Close()
	if c.SaveChain(model.ChainConfig{ChainID: 1, Name: "another"}) == nil {
		t.Fatal("overwrote existing network")
	}
	networks, err := c.LoadAllChains()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range networks {
		if n.ChainID == 1 && n.IsBuiltin {
			return
		}
	}
	t.Fatal("missing original mainnet")
}
