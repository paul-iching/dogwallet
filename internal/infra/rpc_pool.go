package infra

import (
	"errors"
	"sort"
	"sync"
	"time"
)

type endpointHealth struct {
	URL          string
	AvgLatencyMs float64
	FailCount    int
	OpenUntil    int64
}

type RPCPool struct {
	mu        sync.Mutex
	endpoints map[string][]*endpointHealth
}

func NewRPCPool() *RPCPool {
	return &RPCPool{
		endpoints: make(map[string][]*endpointHealth),
	}
}

func (p *RPCPool) RegisterEndpoints(chainKey string, urls []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := make([]*endpointHealth, 0, len(urls))
	for _, u := range urls {
		if u != "" {
			list = append(list, &endpointHealth{URL: u, AvgLatencyMs: 100})
		}
	}
	p.endpoints[chainKey] = list
}

func (p *RPCPool) Execute(chainKey string, fn func(rpcURL string) error) error {
	p.mu.Lock()
	rawList := p.endpoints[chainKey]
	if len(rawList) == 0 {
		p.mu.Unlock()
		return errors.New("未配置可用的 RPC 节点: " + chainKey)
	}
	candidates := append([]*endpointHealth(nil), rawList...)
	now := time.Now().Unix()
	sort.SliceStable(candidates, func(i, j int) bool {
		iOpen := candidates[i].OpenUntil > now
		jOpen := candidates[j].OpenUntil > now
		if iOpen != jOpen {
			return !iOpen
		}
		return candidates[i].AvgLatencyMs < candidates[j].AvgLatencyMs
	})
	p.mu.Unlock()

	var lastErr error
	for _, ep := range candidates {
		start := time.Now()
		err := fn(ep.URL)
		elapsedMs := float64(time.Since(start).Milliseconds())
		if elapsedMs < 1 {
			elapsedMs = 1
		}

		p.mu.Lock()
		if err == nil {
			ep.FailCount = 0
			ep.OpenUntil = 0
			ep.AvgLatencyMs = ep.AvgLatencyMs*0.7 + elapsedMs*0.3
			p.mu.Unlock()
			return nil
		}
		ep.FailCount++
		if ep.FailCount >= 3 {
			ep.OpenUntil = time.Now().Add(30 * time.Second).Unix()
		}
		p.mu.Unlock()
		lastErr = err
	}
	return lastErr
}

// ReadPool isolates slower historical queries from live transaction endpoint health.
func (p *RPCPool) ReadPool() *RPCPool {
	p.mu.Lock()
	defer p.mu.Unlock()
	dst := NewRPCPool()
	for key, list := range p.endpoints {
		var urls []string
		for _, ep := range list {
			urls = append(urls, ep.URL)
		}
		dst.RegisterEndpoints(key, urls)
	}
	return dst
}
