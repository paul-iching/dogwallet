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

// ExecutePrepared runs prepare against failover endpoints until it succeeds once,
// then reuses that prepared state for action retries. This keeps a signed
// transaction stable when RPC nodes are switched.
func (p *RPCPool) ExecutePrepared(chainKey string, prepare func(rpcURL string) error, action func(rpcURL string) error) error {
	prepared := false
	return p.Execute(chainKey, func(rpcURL string) error {
		if !prepared {
			if err := prepare(rpcURL); err != nil {
				return err
			}
			prepared = true
		}
		return action(rpcURL)
	})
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
	sort.Slice(candidates, func(i, j int) bool {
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
