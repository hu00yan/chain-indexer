package decoder

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

func word(v *big.Int) []byte {
	b := make([]byte, 32)
	raw := v.Bytes()
	if v.Sign() < 0 {
		// two's complement 256-bit
		mod := new(big.Int).Lsh(big.NewInt(1), 256)
		pos := new(big.Int).Add(v, mod)
		raw = pos.Bytes()
	}
	copy(b[32-len(raw):], raw)
	return b
}

func topicAddr(addr string) string {
	a := domain.MustNormalizeAddress(addr)
	b := make([]byte, 32)
	raw, _ := hex.DecodeString(strings.TrimPrefix(a, "0x"))
	copy(b[12:], raw)
	return "0x" + hex.EncodeToString(b)
}

func metaBase(ethUSD string) domain.DecodeMeta {
	tokens := map[string]domain.Token{}
	for _, t := range domain.BaseMainnetTokens() {
		tokens[t.Address] = t
	}
	pools := map[string]domain.Pool{}
	for _, p := range domain.BaseMainnetPools() {
		pools[p.Address] = p
	}
	return domain.DecodeMeta{
		Tokens: tokens,
		Pools:  pools,
		EthUSD: decimal.RequireFromString(ethUSD),
	}
}

func TestTransferMintBurnDecimals(t *testing.T) {
	t.Parallel()
	meta := metaBase("3000")
	usdc := domain.MustNormalizeAddress("0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913")
	dec := TransferDecoder{}

	// Mint 1 USDC (6 decimals)
	raw := new(big.Int).SetInt64(1_000_000)
	log := domain.RawLog{
		ChainID: domain.ChainBase, BlockNumber: 1, BlockTime: time.Now().UTC(),
		TxHash:  domain.MustNormalizeTxHash("0x1111111111111111111111111111111111111111111111111111111111111111"),
		Address: usdc, Topic0: TopicTransfer,
		Topic1: topicAddr(domain.ZeroAddress),
		Topic2: topicAddr("0x4200000000000000000000000000000000000006"),
		Data:   "0x" + hex.EncodeToString(word(raw)),
	}
	ev, err := dec.Decode(log, meta)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Transfer.Kind != domain.TransferKindMint {
		t.Fatalf("kind %s", ev.Transfer.Kind)
	}
	if !ev.Transfer.Amount.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("amount %s", ev.Transfer.Amount)
	}
	if !ev.Transfer.USDValue.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("usd %s", ev.Transfer.USDValue)
	}

	// Burn 1 cbBTC (8 decimals)
	cbbtc := domain.MustNormalizeAddress("0xcbB7C0000aB88B473b1f5aFd9ef808440eed33Bf")
	raw8 := new(big.Int).SetInt64(100_000_000)
	log.Address = cbbtc
	log.Topic1 = topicAddr("0x4200000000000000000000000000000000000006")
	log.Topic2 = topicAddr(domain.ZeroAddress)
	log.Data = "0x" + hex.EncodeToString(word(raw8))
	ev, err = dec.Decode(log, meta)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Transfer.Kind != domain.TransferKindBurn {
		t.Fatalf("kind %s", ev.Transfer.Kind)
	}
	if !ev.Transfer.Amount.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("cbbtc amount %s", ev.Transfer.Amount)
	}
}

func TestWETHDepositWithdrawal(t *testing.T) {
	t.Parallel()
	meta := metaBase("2500")
	weth := domain.MustNormalizeAddress("0x4200000000000000000000000000000000000006")
	wad := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil) // 1 WETH
	log := domain.RawLog{
		ChainID: domain.ChainBase, BlockNumber: 2, BlockTime: time.Now().UTC(),
		TxHash:  domain.MustNormalizeTxHash("0x2222222222222222222222222222222222222222222222222222222222222222"),
		Address: weth, Topic0: TopicDeposit,
		Topic1: topicAddr("0x1111111111111111111111111111111111111111"),
		Data:   "0x" + hex.EncodeToString(word(wad)),
	}
	ev, err := (DepositDecoder{}).Decode(log, meta)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Transfer.Kind != domain.TransferKindDeposit {
		t.Fatal(ev.Transfer.Kind)
	}
	if !ev.Transfer.USDValue.Equal(decimal.RequireFromString("2500")) {
		t.Fatalf("usd %s", ev.Transfer.USDValue)
	}
	// 2500 < 10000 — should NOT be whale
	if ev.Transfer.IsWhale {
		t.Fatal("unexpected whale")
	}

	log.Topic0 = TopicWithdrawal
	ev, err = (WithdrawalDecoder{}).Decode(log, meta)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Transfer.Kind != domain.TransferKindWithdrawal {
		t.Fatal(ev.Transfer.Kind)
	}
}

func TestUniV3SwapSignedAndSqrt(t *testing.T) {
	t.Parallel()
	meta := metaBase("3000")
	pool := domain.MustNormalizeAddress("0xd0b53d9277642d899DF5c87A3966A349A798F224")
	// amount0 = +1e18 (pool received WETH), amount1 = -3000e6 (pool sent USDC)
	a0 := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
	a1 := big.NewInt(-3_000_000_000)                                   // -3000 USDC
	sqrt, _ := new(big.Int).SetString("3961408125713216879677197", 10) // ~2500
	liq := big.NewInt(1_000_000)
	tick := big.NewInt(200000)

	var data []byte
	data = append(data, word(a0)...)
	data = append(data, word(a1)...)
	data = append(data, word(sqrt)...)
	data = append(data, word(liq)...)
	data = append(data, word(tick)...)

	log := domain.RawLog{
		ChainID: domain.ChainBase, BlockNumber: 3, BlockTime: time.Now().UTC(),
		TxHash:  domain.MustNormalizeTxHash("0x3333333333333333333333333333333333333333333333333333333333333333"),
		Address: pool, Topic0: TopicUniV3Swap,
		Topic1: topicAddr("0x1111111111111111111111111111111111111111"),
		Topic2: topicAddr("0x2222222222222222222222222222222222222222"),
		Data:   "0x" + hex.EncodeToString(data),
	}
	ev, err := (UniV3SwapDecoder{}).Decode(log, meta)
	if err != nil {
		t.Fatal(err)
	}
	sw := ev.Swap
	if sw.Amount0.Sign() <= 0 || sw.Amount1.Sign() >= 0 {
		t.Fatalf("signed direction amount0=%s amount1=%s", sw.Amount0, sw.Amount1)
	}
	if sw.PriceUSDToken0.IsZero() {
		t.Fatal("expected usd price")
	}
	if sw.VolumeUSD.IsZero() {
		t.Fatal("expected volume")
	}
	if sw.SqrtPriceX96.Cmp(sqrt) != 0 {
		t.Fatal("sqrt mismatch")
	}
}

func TestUniV2SwapAndSync(t *testing.T) {
	t.Parallel()
	meta := metaBase("3000")
	// Use a synthetic univ2 pool entry
	pool := domain.MustNormalizeAddress("0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	weth := domain.MustNormalizeAddress("0x4200000000000000000000000000000000000006")
	usdc := domain.MustNormalizeAddress("0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913")
	meta.Pools[pool] = domain.Pool{
		ChainID: domain.ChainBase, Address: pool, Style: domain.PoolStyleUniV2,
		Token0: weth, Token1: usdc, FeeBps: 30,
	}

	a0In := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
	a1In := big.NewInt(0)
	a0Out := big.NewInt(0)
	a1Out := big.NewInt(2_900_000_000) // 2900 USDC out
	var data []byte
	data = append(data, word(a0In)...)
	data = append(data, word(a1In)...)
	data = append(data, word(a0Out)...)
	data = append(data, word(a1Out)...)

	log := domain.RawLog{
		ChainID: domain.ChainBase, BlockNumber: 4, BlockTime: time.Now().UTC(),
		TxHash:  domain.MustNormalizeTxHash("0x4444444444444444444444444444444444444444444444444444444444444444"),
		Address: pool, Topic0: TopicUniV2Swap,
		Topic1: topicAddr("0x1111111111111111111111111111111111111111"),
		Topic2: topicAddr("0x2222222222222222222222222222222222222222"),
		Data:   "0x" + hex.EncodeToString(data),
	}
	ev, err := (UniV2SwapDecoder{}).Decode(log, meta)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Swap.Style != domain.PoolStyleUniV2 {
		t.Fatal(ev.Swap.Style)
	}
	if ev.Swap.VolumeUSD.IsZero() {
		t.Fatal("volume")
	}

	r0 := new(big.Int).Exp(big.NewInt(10), big.NewInt(20), nil)
	r1 := big.NewInt(300_000_000_000)
	syncData := append(word(r0), word(r1)...)
	slog := log
	slog.Topic0 = TopicUniV2Sync
	slog.Topic1, slog.Topic2 = "", ""
	slog.Data = "0x" + hex.EncodeToString(syncData)
	sev, err := (UniV2SyncDecoder{}).Decode(slog, meta)
	if err != nil {
		t.Fatal(err)
	}
	price, err := PriceFromReserves(sev.Sync.Reserve0, sev.Sync.Reserve1, 18, 6)
	if err != nil {
		t.Fatal(err)
	}
	if price.LessThan(decimal.NewFromInt(1)) {
		t.Fatalf("price %s", price)
	}
}

func TestRegistryAndEthUSDAnchor(t *testing.T) {
	t.Parallel()
	r := DefaultRegistry(decimal.RequireFromString("10000"))
	meta := metaBase("0")
	weth := meta.Tokens[domain.MustNormalizeAddress("0x4200000000000000000000000000000000000006")]
	usdc := meta.Tokens[domain.MustNormalizeAddress("0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913")]
	price := decimal.RequireFromString("3200.5")
	eth, err := EthUSDFromAnchor(weth, usdc, price)
	if err != nil {
		t.Fatal(err)
	}
	if !eth.Equal(price) {
		t.Fatalf("eth usd %s", eth)
	}

	log := domain.RawLog{Topic0: TopicTransfer}
	_, ok, err := r.Decode(log, meta)
	if err == nil && ok {
		// missing topics should error
		t.Fatal("expected decode error for empty topics")
	}
	_, ok, err = r.Decode(domain.RawLog{Topic0: "0xdead"}, meta)
	if err != nil || ok {
		t.Fatal("unknown topic should be miss")
	}
}

func TestWhaleThreshold(t *testing.T) {
	t.Parallel()
	meta := metaBase("3000")
	weth := domain.MustNormalizeAddress("0x4200000000000000000000000000000000000006")
	wad := new(big.Int).Mul(big.NewInt(4), new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)) // 4 ETH = $12k
	log := domain.RawLog{
		ChainID: domain.ChainBase, BlockNumber: 5, BlockTime: time.Now().UTC(),
		TxHash:  domain.MustNormalizeTxHash("0x5555555555555555555555555555555555555555555555555555555555555555"),
		Address: weth, Topic0: TopicDeposit,
		Topic1: topicAddr("0x1111111111111111111111111111111111111111"),
		Data:   "0x" + hex.EncodeToString(word(wad)),
	}
	ev, err := (DepositDecoder{}).Decode(log, meta)
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Transfer.IsWhale {
		t.Fatalf("expected whale usd=%s", ev.Transfer.USDValue)
	}
}
