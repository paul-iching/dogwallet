package infra

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestPriceService_CacheAndFallback(t *testing.T) {
	dir := t.TempDir()
	db, err := NewCacheDB(dir)
	if err != nil {
		t.Fatalf("初始化 CacheDB 失败: %v", err)
	}

	var hitCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitCount.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	db.Set("price:spot:ETH", `{"symbol":"ETH","usd":3250.5,"change_24h_pct":4.12}`, 60*time.Second)
	db.Set("price:spot:BTC", `{"symbol":"BTC","usd":98500.0,"change_24h_pct":2.35}`, 60*time.Second)

	svc := NewPriceService(db)
	svc.httpClient = srv.Client()

	res, err := svc.GetMultiplePrices(context.Background(), []string{"ETH", "BTC"})
	if err != nil {
		t.Fatalf("读取缓存行情失败: %v", err)
	}
	if res["ETH"].USD != 3250.5 || res["BTC"].USD != 98500.0 {
		t.Fatalf("缓存行情数据不匹配: %+v", res)
	}
	if hitCount.Load() != 0 {
		t.Fatalf("缓存命中时不应发起网络请求，实际请求次数: %d", hitCount.Load())
	}
}
