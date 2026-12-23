package wc

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const defaultRelayURL = "wss://relay.walletconnect.com"

type SessionMeta struct {
	Topic        string `json:"topic"`
	PairingTopic string `json:"pairing_topic"`

	PeerName      string   `json:"peer_name"`
	PeerURL       string   `json:"peer_url"`
	PeerIcon      string   `json:"peer_icon"`
	ApprovedAccts []string `json:"approved_accts"`
	Expiry        int64    `json:"expiry"`
}

type ProposalEvent struct {
	ID             int64
	PairingTopic   string
	ProposerName   string
	ProposerURL    string
	ProposerPub    string
	RequiredChains []string
}

type SignRequestEvent struct {
	ExpiresAt    time.Time
	RequestID    int64
	SessionTopic string
	PeerName     string
	ChainID      uint64
	Method       string
	RawParams    json.RawMessage
	Summary      string
}

type Client struct {
	mu            sync.Mutex
	projectID     string
	relayURL      string
	conn          *websocket.Conn
	clientEdPriv  ed25519.PrivateKey
	clientEdPub   ed25519.PublicKey
	topicKeys     map[string][]byte
	sessions      map[string]*SessionMeta
	pendingID     int64
	onProposal    func(ev ProposalEvent)
	onSignRequest func(ev SignRequestEvent)
}

// NewClient creates a WalletConnect client using the default relay URL.
func NewClient(projectID string, onProposal func(ProposalEvent), onSignRequest func(SignRequestEvent)) (*Client, error) {
	return NewClientWithRelay(projectID, defaultRelayURL, onProposal, onSignRequest)
}

// NewClientWithRelay creates a WalletConnect client with a custom relay WebSocket URL.
func NewClientWithRelay(projectID, relayURL string, onProposal func(ProposalEvent), onSignRequest func(SignRequestEvent)) (*Client, error) {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(projectID) == "dogwallet-default-project-id" {
		return nil, errors.New("请配置有效的 WalletConnect ProjectID")
	}
	relay := strings.TrimRight(strings.TrimSpace(relayURL), "/")
	if relay == "" {
		relay = defaultRelayURL
	}
	u, err := url.Parse(relay)
	if err != nil || u.Scheme != "wss" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("WalletConnect 中继必须使用无凭据的 WSS 地址")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Client{
		projectID:     projectID,
		relayURL:      relay,
		clientEdPriv:  priv,
		clientEdPub:   pub,
		topicKeys:     make(map[string][]byte),
		sessions:      make(map[string]*SessionMeta),
		onProposal:    onProposal,
		onSignRequest: onSignRequest,
	}, nil
}

func (c *Client) Connect(ctx context.Context) error {
	jwtToken, err := c.signRelayJWT()
	if err != nil {
		return err
	}
	wsURL := fmt.Sprintf("%s/?auth=%s&projectId=%s", c.relayURL, url.QueryEscape(jwtToken), url.QueryEscape(c.projectID))
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return err
	}
	c.mu.Lock()
	conn.SetReadLimit(256 << 10)
	c.conn = conn
	c.mu.Unlock()
	go c.readLoop()
	return nil
}

func (c *Client) Pair(wcURI string) error {
	u, err := url.Parse(strings.TrimSpace(wcURI))
	if err != nil || u.Scheme != "wc" {
		return errors.New("无效的 WalletConnect URI 格式")
	}
	parts := strings.Split(u.Opaque, "@")
	if len(parts) != 2 || parts[1] != "2" {
		return errors.New("仅支持 WalletConnect v2 (@2)")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["symKey"]) != 1 || len(parts[0]) != 64 || u.Fragment != "" {
		return errors.New("无效的配对参数")
	}
	if _, err := hex.DecodeString(parts[0]); err != nil {
		return errors.New("无效的配对主题")
	}
	symKey, err := hex.DecodeString(q.Get("symKey"))
	if err != nil || len(symKey) != 32 {
		return errors.New("URI symKey 无效")
	}
	c.mu.Lock()
	if _, ok := c.topicKeys[parts[0]]; ok {
		c.mu.Unlock()
		clear(symKey)
		return errors.New("该配对已存在")
	}
	c.topicKeys[parts[0]] = symKey
	c.mu.Unlock()
	if err = c.relaySubscribe(parts[0]); err != nil {
		c.mu.Lock()
		delete(c.topicKeys, parts[0])
		clear(symKey)
		c.mu.Unlock()
		return err
	}
	return nil
}

func (c *Client) ApproveSession(prop ProposalEvent, ethAddress string, chainIDs []uint64) (*SessionMeta, error) {
	walletX25519, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	proposerPubBytes, err := hex.DecodeString(prop.ProposerPub)
	if err != nil {
		return nil, err
	}
	peerPub, err := ecdh.X25519().NewPublicKey(proposerPubBytes)
	if err != nil {
		return nil, err
	}
	shared, err := walletX25519.ECDH(peerPub)
	if err != nil {
		return nil, err
	}
	defer clear(shared)

	sessionKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, nil, nil), sessionKey); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(sessionKey)
	sessionTopic := hex.EncodeToString(sum[:])
	walletPubHex := hex.EncodeToString(walletX25519.PublicKey().Bytes())

	proposeResp := map[string]any{
		"id":      prop.ID,
		"jsonrpc": "2.0",
		"result":  map[string]any{"relay": map[string]string{"protocol": "irn"}, "responderPublicKey": walletPubHex},
	}
	if err := c.publishEncrypted(prop.PairingTopic, proposeResp, 1, walletX25519.PublicKey().Bytes()); err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.topicKeys[sessionTopic] = sessionKey
	c.mu.Unlock()
	if err := c.relaySubscribe(sessionTopic); err != nil {
		return nil, err
	}

	var caipChains, caipAccounts []string
	for _, cid := range chainIDs {
		cs := fmt.Sprintf("eip155:%d", cid)
		caipChains = append(caipChains, cs)
		caipAccounts = append(caipAccounts, fmt.Sprintf("%s:%s", cs, ethAddress))
	}
	expiry := time.Now().Add(7 * 24 * time.Hour).Unix()
	settleReq := map[string]any{
		"id": c.nextID(), "jsonrpc": "2.0", "method": "wc_sessionSettle",
		"params": map[string]any{
			"relay":      map[string]string{"protocol": "irn"},
			"controller": map[string]any{"publicKey": walletPubHex, "metadata": map[string]any{"name": "DogWallet Native", "url": "https://dogwallet.local"}},
			"namespaces": map[string]any{"eip155": map[string]any{"chains": caipChains, "accounts": caipAccounts, "methods": []string{"personal_sign", "eth_signTypedData_v4"}, "events": []string{"chainChanged", "accountsChanged"}}},
			"expiry":     expiry,
		},
	}
	if err := c.publishEncrypted(sessionTopic, settleReq, 0, nil); err != nil {
		return nil, err
	}

	meta := &SessionMeta{
		Topic: sessionTopic, PairingTopic: prop.PairingTopic,
		PeerName: prop.ProposerName, PeerURL: prop.ProposerURL, ApprovedAccts: caipAccounts, Expiry: expiry,
	}
	c.mu.Lock()
	c.sessions[sessionTopic] = meta
	c.mu.Unlock()
	return meta, nil
}

func (c *Client) DisconnectSession(sessionTopic string) error {
	_ = c.publishEncrypted(sessionTopic, map[string]any{"id": c.nextID(), "jsonrpc": "2.0", "method": "wc_sessionDelete", "params": map[string]any{"code": 6000, "message": "User disconnected"}}, 0, nil)
	c.mu.Lock()
	delete(c.sessions, sessionTopic)
	if k, ok := c.topicKeys[sessionTopic]; ok {
		clear(k)
		delete(c.topicKeys, sessionTopic)
	}
	c.mu.Unlock()
	return nil
}

func (c *Client) ListActiveSessions() []SessionMeta {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().Unix()
	var out []SessionMeta
	for _, s := range c.sessions {
		if s.Expiry > now {
			out = append(out, *s)
		}
	}
	return out
}

func (c *Client) HandlePersonalSign(req SignRequestEvent, privHex string) (string, error) {
	privBytes, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return "", err
	}
	defer clear(privBytes)
	ecdsaKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return "", err
	}
	owner := crypto.PubkeyToAddress(ecdsaKey.PublicKey).Hex()
	_, message, err := c.Review(req, owner)
	if err != nil || req.Method != "personal_sign" {
		return "", errors.New("无法验证消息签名请求")
	}
	msgBytes := []byte(message)
	digest := crypto.Keccak256Hash([]byte(fmt.Sprintf("\x19Ethereum Signed Message:\n%d", len(msgBytes))), msgBytes)
	sig, err := crypto.Sign(digest.Bytes(), ecdsaKey)
	if err != nil {
		return "", err
	}
	sig[64] += 27
	sigHex := hexutil.Encode(sig)
	return sigHex, c.RespondSessionRequest(req.SessionTopic, req.RequestID, sigHex)
}

type DAppTxParams struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Value string `json:"value"`
	Data  string `json:"data"`
}

func ParseSendTxParams(rawParams json.RawMessage) (*DAppTxParams, *big.Int, []byte, error) {
	var arr []DAppTxParams
	if err := json.Unmarshal(rawParams, &arr); err != nil || len(arr) == 0 {
		return nil, nil, nil, errors.New("eth_sendTransaction 参数无效")
	}
	p := arr[0]
	valWei := big.NewInt(0)
	if p.Value != "" && p.Value != "0x" {
		if v, ok := new(big.Int).SetString(strings.TrimPrefix(p.Value, "0x"), 16); ok {
			valWei = v
		}
	}
	var data []byte
	if p.Data != "" && p.Data != "0x" {
		data, _ = hex.DecodeString(strings.TrimPrefix(p.Data, "0x"))
	}
	return &p, valWei, data, nil
}

func (c *Client) RespondSessionRequest(sessionTopic string, requestID int64, result any) error {
	return c.publishEncrypted(sessionTopic, map[string]any{"id": requestID, "jsonrpc": "2.0", "result": result}, 0, nil)
}

func (c *Client) RejectSessionRequest(sessionTopic string, requestID int64, reason string) error {
	return c.publishEncrypted(sessionTopic, map[string]any{"id": requestID, "jsonrpc": "2.0", "error": map[string]any{"code": 4001, "message": reason}}, 0, nil)
}

func (c *Client) readLoop() {
	for {
		c.mu.Lock()
		conn := c.conn
		c.mu.Unlock()
		if conn == nil {
			return
		}
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var env struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
			Params struct {
				Data struct {
					Topic   string `json:"topic"`
					Message string `json:"message"`
				} `json:"data"`
			} `json:"params"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Method == "irn_subscription" {
			_ = c.sendJSON(map[string]any{"id": env.ID, "jsonrpc": "2.0", "result": true})
			c.handleIncomingEnvelope(env.Params.Data.Topic, env.Params.Data.Message)
		}
	}
}

func (c *Client) handleIncomingEnvelope(topic, b64Envelope string) {
	c.mu.Lock()
	symKey, ok := c.topicKeys[topic]
	symKey = append([]byte(nil), symKey...)
	defer clear(symKey)
	sess := c.sessions[topic]
	c.mu.Unlock()
	if !ok {
		return
	}
	plainJSON, err := decryptEnvelope(symKey, b64Envelope)
	if err != nil {
		return
	}
	var rpcMsg struct {
		ID     int64           `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(plainJSON, &rpcMsg) != nil {
		return
	}
	switch rpcMsg.Method {
	case "wc_sessionDelete":
		if sess != nil {
			c.mu.Lock()
			delete(c.sessions, topic)
			clear(c.topicKeys[topic])
			delete(c.topicKeys, topic)
			c.mu.Unlock()
		}
	case "wc_sessionPropose":
		if sess != nil {
			return
		}
		var p struct {
			Required map[string]struct {
				Chains  []string `json:"chains"`
				Methods []string `json:"methods"`
			} `json:"requiredNamespaces"`
			Proposer struct {
				PublicKey string `json:"publicKey"`
				Metadata  struct {
					Name string `json:"name"`
					URL  string `json:"url"`
				} `json:"metadata"`
			} `json:"proposer"`
		}
		if json.Unmarshal(rpcMsg.Params, &p) == nil && c.onProposal != nil {
			var chains []string
			for ns, required := range p.Required {
				if ns != "eip155" {
					chains = append(chains, ns)
				}
				chains = append(chains, required.Chains...)
				for _, method := range required.Methods {
					if method != "personal_sign" && method != "eth_signTypedData_v4" {
						chains = append(chains, "unsupported")
					}
				}
			}
			c.onProposal(ProposalEvent{RequiredChains: chains, ID: rpcMsg.ID, PairingTopic: topic, ProposerName: p.Proposer.Metadata.Name, ProposerURL: p.Proposer.Metadata.URL, ProposerPub: p.Proposer.PublicKey})
		}
	case "wc_sessionRequest":
		if sess == nil || sess.Expiry <= time.Now().Unix() {
			return
		}
		var req struct {
			ChainID string `json:"chainId"`
			Request struct {
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			} `json:"request"`
		}
		if json.Unmarshal(rpcMsg.Params, &req) == nil && c.onSignRequest != nil {
			cid := chainNumber(req.ChainID)
			peer := "Unknown DApp"
			if sess != nil {
				peer = sess.PeerName
			}
			c.onSignRequest(SignRequestEvent{
				ExpiresAt: time.Now().Add(2 * time.Minute), RequestID: rpcMsg.ID, SessionTopic: topic, PeerName: peer, ChainID: cid,
				Method: req.Request.Method, RawParams: req.Request.Params,
				Summary: fmt.Sprintf("%s 请求执行 %s (ChainID=%d)", peer, req.Request.Method, cid),
			})
		}
	}
}

func (c *Client) publishEncrypted(topic string, payload any, envType byte, senderPub []byte) error {
	c.mu.Lock()
	symKey, ok := c.topicKeys[topic]
	symKey = append([]byte(nil), symKey...)
	defer clear(symKey)
	c.mu.Unlock()
	if !ok {
		return errors.New("未找到会话密钥")
	}
	plain, _ := json.Marshal(payload)
	sealed, err := encryptEnvelope(symKey, plain, envType, senderPub)
	if err != nil {
		return err
	}
	return c.sendJSON(map[string]any{"id": c.nextID(), "jsonrpc": "2.0", "method": "irn_publish", "params": map[string]any{"topic": topic, "message": sealed, "ttl": 300, "tag": 1100}})
}

func (c *Client) relaySubscribe(topic string) error {
	return c.sendJSON(map[string]any{"id": c.nextID(), "jsonrpc": "2.0", "method": "irn_subscribe", "params": map[string]string{"topic": topic}})
}

func (c *Client) sendJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return errors.New("Relay 未连接")
	}
	if err := c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return c.conn.WriteJSON(v)
}

func (c *Client) nextID() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pendingID++
	return time.Now().UnixMicro() + c.pendingID
}

func encryptEnvelope(symKey, plaintext []byte, envType byte, senderPub []byte) (string, error) {
	aead, err := chacha20poly1305.New(symKey)
	if err != nil {
		return "", err
	}
	iv := make([]byte, chacha20poly1305.NonceSize)
	_, _ = io.ReadFull(rand.Reader, iv)
	sealed := aead.Seal(nil, iv, plaintext, nil)
	var pkt []byte
	if envType == 1 && len(senderPub) == 32 {
		pkt = append(append([]byte{0x01}, senderPub...), iv...)
	} else {
		pkt = append([]byte{0x00}, iv...)
	}
	pkt = append(pkt, sealed...)
	return base64.StdEncoding.EncodeToString(pkt), nil
}

func decryptEnvelope(symKey []byte, b64Envelope string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(b64Envelope)
	if err != nil || len(raw) < 1+chacha20poly1305.NonceSize+chacha20poly1305.Overhead {
		return nil, errors.New("信封长度不足")
	}
	offset := 1
	if raw[0] == 0x01 {
		offset += 32
	} else if raw[0] != 0 {
		return nil, errors.New("信封类型无效")
	}
	if len(raw) < offset+chacha20poly1305.NonceSize+chacha20poly1305.Overhead {
		return nil, errors.New("信封长度不足")
	}
	aead, err := chacha20poly1305.New(symKey)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, raw[offset:offset+chacha20poly1305.NonceSize], raw[offset+chacha20poly1305.NonceSize:], nil)
}

func (c *Client) signRelayJWT() (string, error) {
	prefixed := append([]byte{0xed, 0x01}, c.clientEdPub...)
	iss := "did:key:z" + hex.EncodeToString(prefixed)
	now := time.Now().Unix()
	hB64 := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"EdDSA","typ":"JWT"}`))
	pBytes, _ := json.Marshal(map[string]any{"iss": iss, "sub": hex.EncodeToString(c.clientEdPub), "aud": c.relayURL, "iat": now, "exp": now + 3600})
	input := hB64 + "." + base64.RawURLEncoding.EncodeToString(pBytes)
	sig := ed25519.Sign(c.clientEdPriv, []byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

var _ = common.Address{}
