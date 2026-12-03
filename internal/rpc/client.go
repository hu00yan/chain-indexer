package rpc

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/pkg/errcode"
)

// Client is a multi-endpoint EVM JSON-RPC client with failover and adaptive getLogs windows.
type Client struct {
	profile   domain.EvmChainProfile
	endpoints []string
	http      *http.Client

	mu        sync.Mutex
	active    int
	logWindow uint64
	minWindow uint64
	maxWindow uint64
}

// New creates a failover RPC client.
func New(profile domain.EvmChainProfile, endpoints []string) *Client {
	eps := endpoints
	if len(eps) == 0 {
		eps = append([]string{}, profile.PublicRPCEndpoints...)
	}
	return &Client{
		profile:   profile,
		endpoints: eps,
		http: &http.Client{
			Timeout: 30 * time.Second,
		},
		logWindow: 50, // public Base RPCs typically cap eth_getLogs at ≤50–100 blocks
		minWindow: 1,
		maxWindow: 50,
	}
}

func (c *Client) Profile() domain.EvmChainProfile { return c.profile }

func (c *Client) Close() error { return nil }

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) call(ctx context.Context, method string, params []any, out any) error {
	var last error
	c.mu.Lock()
	start := c.active
	n := len(c.endpoints)
	c.mu.Unlock()
	if n == 0 {
		return errcode.Unavailable("no rpc endpoints", nil)
	}

	for attempt := 0; attempt < n*2; attempt++ {
		c.mu.Lock()
		idx := (start + attempt) % n
		ep := c.endpoints[idx]
		c.mu.Unlock()

		err := c.callOnce(ctx, ep, method, params, out)
		if err == nil {
			c.mu.Lock()
			c.active = idx
			c.mu.Unlock()
			return nil
		}
		last = err
		// Range-too-large must NOT failover — caller halves the window on this endpoint.
		if isRangeTooLarge(err) {
			return err
		}
		if isRateLimited(err) {
			backoff := time.Duration(1<<min(attempt, 5)) * 200 * time.Millisecond
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
			continue
		}
		// failover to next endpoint
	}
	return errcode.RPCFailover("all rpc endpoints failed", last)
}

func (c *Client) callOnce(ctx context.Context, endpoint, method string, params []any, out any) error {
	body, _ := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Google-Agent; +https://developers.google.com/crawling/docs/crawlers-fetchers/google-agent)")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return errcode.RateLimited("rpc 429")
	}
	if resp.StatusCode >= 500 {
		return errcode.Unavailable(fmt.Sprintf("rpc http %d", resp.StatusCode), nil)
	}
	var rr rpcResponse
	if err := json.Unmarshal(raw, &rr); err != nil {
		return fmt.Errorf("rpc decode: %w", err)
	}
	if rr.Error != nil {
		msg := strings.ToLower(rr.Error.Message)
		if strings.Contains(msg, "too many") || rr.Error.Code == 429 {
			return errcode.RateLimited(rr.Error.Message)
		}
		if strings.Contains(msg, "query returned more than") ||
			strings.Contains(msg, "block range") ||
			strings.Contains(msg, "blocks range") ||
			strings.Contains(msg, "response size") ||
			strings.Contains(msg, "limit exceeded") ||
			strings.Contains(msg, "limited to") {
			return errRangeTooLarge{msg: rr.Error.Message}
		}
		return fmt.Errorf("rpc %s: %s", method, rr.Error.Message)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rr.Result, out)
}

type errRangeTooLarge struct{ msg string }

func (e errRangeTooLarge) Error() string { return e.msg }

func isRateLimited(err error) bool {
	e, ok := errcode.As(err)
	return ok && e.Code == errcode.CodeRateLimited
}

func isRangeTooLarge(err error) bool {
	_, ok := err.(errRangeTooLarge)
	return ok
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (c *Client) BlockNumber(ctx context.Context) (uint64, error) {
	var hexNum string
	if err := c.call(ctx, "eth_blockNumber", []any{}, &hexNum); err != nil {
		return 0, err
	}
	return parseHexUint64(hexNum)
}

func (c *Client) HeaderByNumber(ctx context.Context, number uint64) (*domain.SyncBlock, error) {
	var hdr rpcHeader
	if err := c.call(ctx, "eth_getBlockByNumber", []any{toHexUint64(number), false}, &hdr); err != nil {
		return nil, err
	}
	return hdr.toSyncBlock(c.profile.ChainID)
}

type rpcHeader struct {
	Number     string `json:"number"`
	Hash       string `json:"hash"`
	ParentHash string `json:"parentHash"`
	Timestamp  string `json:"timestamp"`
}

func (h rpcHeader) toSyncBlock(chainID int64) (*domain.SyncBlock, error) {
	num, err := parseHexUint64(h.Number)
	if err != nil {
		return nil, err
	}
	ts, err := parseHexUint64(h.Timestamp)
	if err != nil {
		return nil, err
	}
	hash, err := domain.NormalizeTxHash(h.Hash)
	if err != nil {
		return nil, err
	}
	parent, err := domain.NormalizeTxHash(h.ParentHash)
	if err != nil {
		return nil, err
	}
	return &domain.SyncBlock{
		ChainID:     chainID,
		BlockNumber: num,
		BlockHash:   hash,
		ParentHash:  parent,
		BlockTime:   time.Unix(int64(ts), 0).UTC(),
	}, nil
}

type rpcLog struct {
	Address         string   `json:"address"`
	Topics          []string `json:"topics"`
	Data            string   `json:"data"`
	BlockNumber     string   `json:"blockNumber"`
	TransactionHash string   `json:"transactionHash"`
	LogIndex        string   `json:"logIndex"`
	BlockHash       string   `json:"blockHash"`
	Removed         bool     `json:"removed"`
}

func (c *Client) GetLogs(ctx context.Context, from, to uint64, addresses []string, topics [][]string) ([]domain.RawLog, error) {
	if to < from {
		return nil, errcode.InvalidArgument("to < from")
	}
	var out []domain.RawLog
	cur := from
	for cur <= to {
		c.mu.Lock()
		win := c.logWindow
		c.mu.Unlock()
		end := cur + win - 1
		if end > to {
			end = to
		}
		logs, err := c.getLogsOnce(ctx, cur, end, addresses, topics)
		if err != nil {
			if isRangeTooLarge(err) {
				c.mu.Lock()
				if c.logWindow > c.minWindow {
					c.logWindow = maxU64(c.minWindow, c.logWindow/2)
				}
				c.mu.Unlock()
				continue
			}
			return nil, err
		}
		out = append(out, logs...)
		c.mu.Lock()
		if c.logWindow < c.maxWindow {
			c.logWindow = minU64(c.maxWindow, c.logWindow+c.logWindow/4+1)
		}
		c.mu.Unlock()
		cur = end + 1
	}
	return out, nil
}

func (c *Client) getLogsOnce(ctx context.Context, from, to uint64, addresses []string, topics [][]string) ([]domain.RawLog, error) {
	filter := map[string]any{
		"fromBlock": toHexUint64(from),
		"toBlock":   toHexUint64(to),
	}
	if len(addresses) > 0 {
		addrs := make([]string, len(addresses))
		for i, a := range addresses {
			n, err := domain.NormalizeAddress(a)
			if err != nil {
				return nil, err
			}
			addrs[i] = n
		}
		filter["address"] = addrs
	}
	if len(topics) > 0 {
		filter["topics"] = topics
	}
	var raw []rpcLog
	if err := c.call(ctx, "eth_getLogs", []any{filter}, &raw); err != nil {
		return nil, err
	}
	out := make([]domain.RawLog, 0, len(raw))
	for _, l := range raw {
		rl, err := c.mapLog(l)
		if err != nil {
			return nil, err
		}
		out = append(out, rl)
	}
	return out, nil
}

func (c *Client) mapLog(l rpcLog) (domain.RawLog, error) {
	addr, err := domain.NormalizeAddress(l.Address)
	if err != nil {
		return domain.RawLog{}, err
	}
	bn, err := parseHexUint64(l.BlockNumber)
	if err != nil {
		return domain.RawLog{}, err
	}
	li, err := parseHexUint64(l.LogIndex)
	if err != nil {
		return domain.RawLog{}, err
	}
	tx, err := domain.NormalizeTxHash(l.TransactionHash)
	if err != nil {
		return domain.RawLog{}, err
	}
	bh, err := domain.NormalizeTxHash(l.BlockHash)
	if err != nil {
		return domain.RawLog{}, err
	}
	rl := domain.RawLog{
		ChainID:     c.profile.ChainID,
		BlockNumber: bn,
		BlockHash:   bh,
		TxHash:      tx,
		LogIndex:    uint(li),
		Address:     addr,
		Data:        strings.ToLower(l.Data),
		Removed:     l.Removed,
	}
	if len(l.Topics) > 0 {
		rl.Topic0 = strings.ToLower(l.Topics[0])
	}
	if len(l.Topics) > 1 {
		rl.Topic1 = strings.ToLower(l.Topics[1])
	}
	if len(l.Topics) > 2 {
		rl.Topic2 = strings.ToLower(l.Topics[2])
	}
	if len(l.Topics) > 3 {
		rl.Topic3 = strings.ToLower(l.Topics[3])
	}
	return rl, nil
}

func (c *Client) Call(ctx context.Context, to string, data []byte, blockNumber *uint64) ([]byte, error) {
	toN, err := domain.NormalizeAddress(to)
	if err != nil {
		return nil, err
	}
	blockTag := "latest"
	if blockNumber != nil {
		blockTag = toHexUint64(*blockNumber)
	}
	var result string
	params := []any{
		map[string]string{
			"to":   toN,
			"data": "0x" + fmt.Sprintf("%x", data),
		},
		blockTag,
	}
	if err := c.call(ctx, "eth_call", params, &result); err != nil {
		return nil, err
	}
	b := strings.TrimPrefix(strings.ToLower(result), "0x")
	if len(b)%2 == 1 {
		b = "0" + b
	}
	out, err := hex.DecodeString(b)
	if err != nil {
		return nil, fmt.Errorf("eth_call hex: %w", err)
	}
	return out, nil
}

// LogWindow returns the current adaptive eth_getLogs window (for tests/metrics).
func (c *Client) LogWindow() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.logWindow
}

// SetLogWindow overrides the adaptive window bounds (tests).
func (c *Client) SetLogWindow(cur, minW, maxW uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.logWindow = cur
	c.minWindow = minW
	c.maxWindow = maxW
}

func parseHexUint64(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.ToLower(s), "0x")
	if s == "" {
		return 0, fmt.Errorf("empty hex")
	}
	v, err := strconv.ParseUint(s, 16, 64)
	if err != nil {
		return 0, err
	}
	return v, nil
}

func toHexUint64(v uint64) string {
	return fmt.Sprintf("0x%x", v)
}

func maxU64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

func minU64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

var _ domain.ChainSource = (*Client)(nil)
