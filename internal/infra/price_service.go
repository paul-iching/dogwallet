package infra

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type CoinPrice struct {
	Symbol       string  `json:"symbol"`
	USD          float64 `json:"usd"`
	HasChange    bool    `json:"has_change"`
	Change24hPct float64 `json:"change_24h_pct"`
}

type PriceChartPoint struct {
	TimestampMs int64   `json:"timestamp_ms"`
	PriceUSD    float64 `json:"price_usd"`
}

const (
	defaultCoinGeckoBaseURL = "https://api.coingecko.com/api/v3"
	defaultPriceTimeout     = 10 * time.Second
	defaultSpotCacheTTL     = 60 * time.Second
	defaultChartCacheTTL    = 300 * time.Second
)

// PriceServiceConfig configures endpoints, HTTP timeout, and cache TTLs for PriceService.
type PriceServiceConfig struct {
	BaseURL       string
	Timeout       time.Duration
	SpotCacheTTL  time.Duration
	ChartCacheTTL time.Duration
}

type PriceService struct {
	cache         *CacheDB
	httpClient    *http.Client
	baseURL       string
	spotCacheTTL  time.Duration
	chartCacheTTL time.Duration
}

func NewPriceService(cache *CacheDB) *PriceService {
	return NewPriceServiceWithConfig(cache, PriceServiceConfig{})
}

// NewPriceServiceWithConfig creates a PriceService using the provided configuration with safe defaults.
func NewPriceServiceWithConfig(cache *CacheDB, cfg PriceServiceConfig) *PriceService {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultCoinGeckoBaseURL
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultPriceTimeout
	}
	spotTTL := cfg.SpotPriceTTLOrDefault(cfg.SpotCacheTTL)
	chartTTL := cfg.ChartCacheTTL
	if chartTTL <= 0 {
		chartTTL = defaultChartCacheTTL
	}
	return &PriceService{
		cache:         cache,
		httpClient:    &http.Client{Timeout: timeout},
		baseURL:       baseURL,
		spotCacheTTL:  spotTTL,
		chartCacheTTL: chartTTL,
	}
}

func (c PriceServiceConfig) SpotPriceTTLOrDefault(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return defaultSpotCacheTTL
	}
	return ttl
}

var symbolToCoingeckoID = map[string]string{
	"ETH":  "ethereum",
	"BTC":  "bitcoin",
	"SOL":  "solana",
	"USDT": "tether",
	"USDC": "usd-coin",
}

func (p *PriceService) GetMultiplePrices(ctx context.Context, symbols []string) (map[string]CoinPrice, error) {
	result := make(map[string]CoinPrice, len(symbols))
	var missingSyms []string
	var missingIDs []string

	for _, sym := range symbols {
		upper := strings.ToUpper(strings.TrimSpace(sym))
		cacheKey := "price:spot:" + upper
		if raw, ok := p.cache.Get(cacheKey); ok {
			var cp CoinPrice
			if json.Unmarshal([]byte(raw), &cp) == nil {
				result[upper] = cp
				continue
			}
		}
		if cgID, exists := symbolToCoingeckoID[upper]; exists {
			missingSyms = append(missingSyms, upper)
			missingIDs = append(missingIDs, cgID)
		}
	}

	if len(missingIDs) == 0 {
		return result, nil
	}

	url := fmt.Sprintf(
		"%s/simple/price?ids=%s&vs_currencies=usd&include_24hr_change=true",
		p.baseURL,
		strings.Join(missingIDs, ","),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return result, err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("行情接口返回 HTTP %d", resp.StatusCode)
	}

	var payload map[string]struct {
		USD       float64  `json:"usd"`
		USDChange *float64 `json:"usd_24h_change"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return result, err
	}

	for _, sym := range missingSyms {
		cgID := symbolToCoingeckoID[sym]
		if item, ok := payload[cgID]; ok && item.USD > 0 {
			cp := CoinPrice{Symbol: sym, USD: item.USD, HasChange: item.USDChange != nil}
			if cp.HasChange {
				cp.Change24hPct = *item.USDChange
			}
			result[sym] = cp
			if encoded, err := json.Marshal(cp); err == nil {
				p.cache.Set("price:spot:"+sym, string(encoded), p.spotCacheTTL)
			}
		}
	}
	return result, nil
}

func (p *PriceService) Get7DayChart(ctx context.Context, symbol string) ([]PriceChartPoint, error) {
	upper := strings.ToUpper(strings.TrimSpace(symbol))
	cacheKey := "price:chart7d:" + upper
	if raw, ok := p.cache.Get(cacheKey); ok {
		var pts []PriceChartPoint
		if json.Unmarshal([]byte(raw), &pts) == nil {
			return pts, nil
		}
	}
	cgID, ok := symbolToCoingeckoID[upper]
	if !ok {
		return nil, fmt.Errorf("暂不支持该代币走势图: %s", upper)
	}
	url := fmt.Sprintf("%s/coins/%s/market_chart?vs_currency=usd&days=7", p.baseURL, cgID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("走势图接口异常 HTTP %d", resp.StatusCode)
	}
	var rawChart struct {
		Prices [][]float64 `json:"prices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rawChart); err != nil {
		return nil, err
	}
	points := make([]PriceChartPoint, 0, len(rawChart.Prices))
	for _, pair := range rawChart.Prices {
		if len(pair) >= 2 {
			points = append(points, PriceChartPoint{TimestampMs: int64(pair[0]), PriceUSD: pair[1]})
		}
	}
	if encoded, err := json.Marshal(points); err == nil {
		p.cache.Set(cacheKey, string(encoded), p.chartCacheTTL)
	}
	return points, nil
}
