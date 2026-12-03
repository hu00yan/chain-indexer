#!/usr/bin/env bash
# Chaos: poison indexed facts, expect reconciler / status probes to FAIL, then restore.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PSQL=(docker exec -i chain-indexer-timescaledb psql -U chainscope -d chainscope -v ON_ERROR_STOP=1 -At)
RECON_ENV=(
  CHAIN_INDEXER_DATABASE_URL='postgres://chainscope:chainscope@127.0.0.1:5432/chainscope?sslmode=disable'
  CHAIN_INDEXER_REDIS_URL='redis://127.0.0.1:6379/0'
  CHAIN_INDEXER_CHAIN_ID=8453
  CHAIN_INDEXER_RPC_ENDPOINTS='https://base-rpc.publicnode.com,https://base.meowrpc.com,https://mainnet.base.org'
)
ANCHOR='0xd0b53d9277642d899df5c87a3966a349a798f224'

pass() { echo "PASS  $*"; }
fail() { echo "FAIL  $*"; exit 1; }

run_recon() {
  # reconciler exits 2 when any check fails — still emit JSON for chaos asserts
  env "${RECON_ENV[@]}" go run "$ROOT/cmd/reconciler" --window 50 --gecko "$@" 2>/dev/null || true
}

expect_check() {
  local name="$1" want_ok="$2" json="$3"
  local ok
  ok=$(python3 -c "
import json,sys
doc=json.load(sys.stdin)
rows=doc.get('results', doc if isinstance(doc,list) else [])
for r in rows:
  if r.get('name')=='$name':
    print('1' if r.get('ok') else '0'); sys.exit(0)
print('missing'); sys.exit(2)
" <<<"$json")
  if [[ "$ok" == "missing" ]]; then
    fail "check $name missing from reconciler output"
  fi
  if [[ "$ok" != "$want_ok" ]]; then
    echo "$json" | python3 -m json.tool | head -80
    fail "check $name expected ok=$want_ok got ok=$ok"
  fi
  pass "check $name ok=$ok (expected $want_ok)"
}

echo "=== baseline reconciler ==="
BASE=$(run_recon --samples 0)
echo "$BASE" | python3 -m json.tool | head -80
expect_check chainlink_eth_usd 1 "$BASE"
expect_check univ3_slot0 1 "$BASE"
expect_check candle_ohlcv 1 "$BASE"
# gecko may legitimately fail when indexed tip lags tip-of-chain (stale ours vs live gecko)
python3 -c "
import json,sys
doc=json.load(sys.stdin)
rows=doc.get('results',[])
for r in rows:
  if r.get('name')=='gecko_price' and not r.get('skipped'):
    tag='PASS' if not r.get('ok') else 'NOTE'
    print('%s  gecko_price ok=%s detail=%s (fail under lag is useful signal)' % (tag, r.get('ok'), r.get('detail')))
" <<<"$BASE"

echo
echo "=== chaos A: poison eth_usd_prices (expect chainlink_eth_usd FAIL) ==="
ORIG_ETH=$("${PSQL[@]}" -c "SELECT price_usd::text FROM eth_usd_prices WHERE chain_id=8453 ORDER BY block_time DESC LIMIT 1;")
[[ -n "$ORIG_ETH" ]] || fail "no eth_usd_prices row to poison"
"${PSQL[@]}" -c "UPDATE eth_usd_prices SET price_usd=1.23 WHERE ctid = (SELECT ctid FROM eth_usd_prices WHERE chain_id=8453 ORDER BY block_time DESC LIMIT 1);"
POISONED=$(run_recon --samples 0)
expect_check chainlink_eth_usd 0 "$POISONED"
"${PSQL[@]}" -c "UPDATE eth_usd_prices SET price_usd=${ORIG_ETH} WHERE ctid = (SELECT ctid FROM eth_usd_prices WHERE chain_id=8453 ORDER BY block_time DESC LIMIT 1);"
pass "restored eth_usd_prices=$ORIG_ETH"

echo
echo "=== chaos B: poison sqrt_price_x96 on latest anchor swap (expect univ3_slot0 FAIL) ==="
ORIG_SQRT=$("${PSQL[@]}" -c "SELECT sqrt_price_x96::text FROM dex_swaps WHERE chain_id=8453 AND pool='${ANCHOR}' AND NOT is_reorged AND style<>'sample' AND sqrt_price_x96 IS NOT NULL ORDER BY block_number DESC, log_index DESC LIMIT 1;")
[[ -n "$ORIG_SQRT" ]] || fail "no anchor swap with sqrt to poison"
"${PSQL[@]}" -c "UPDATE dex_swaps SET sqrt_price_x96=1 WHERE ctid = (SELECT ctid FROM dex_swaps WHERE chain_id=8453 AND pool='${ANCHOR}' AND NOT is_reorged AND style<>'sample' AND sqrt_price_x96 IS NOT NULL ORDER BY block_number DESC, log_index DESC LIMIT 1);"
POISONED=$(run_recon --samples 0)
expect_check univ3_slot0 0 "$POISONED"
"${PSQL[@]}" -c "UPDATE dex_swaps SET sqrt_price_x96=${ORIG_SQRT} WHERE ctid = (SELECT ctid FROM dex_swaps WHERE chain_id=8453 AND pool='${ANCHOR}' AND NOT is_reorged AND style<>'sample' ORDER BY block_number DESC, log_index DESC LIMIT 1);"
pass "restored sqrt_price_x96"

echo
echo "=== chaos C: poison anchor price_usd_token0 (expect gecko_price FAIL if gecko up) ==="
ORIG_PX=$("${PSQL[@]}" -c "SELECT price_usd_token0::text FROM dex_swaps WHERE chain_id=8453 AND pool='${ANCHOR}' AND NOT is_reorged AND style<>'sample' AND price_usd_token0>0 ORDER BY block_time DESC LIMIT 1;")
if [[ -n "$ORIG_PX" ]]; then
  "${PSQL[@]}" -c "UPDATE dex_swaps SET price_usd_token0=1.0 WHERE ctid = (SELECT ctid FROM dex_swaps WHERE chain_id=8453 AND pool='${ANCHOR}' AND NOT is_reorged AND style<>'sample' AND price_usd_token0>0 ORDER BY block_time DESC LIMIT 1);"
  POISONED=$(run_recon --samples 0)
  # gecko may skip on HTTP; only assert when check ran
  gecko_state=$(python3 -c "
import json,sys
doc=json.load(sys.stdin)
rows=doc.get('results',[])
for r in rows:
  if r.get('name')=='gecko_price':
    if r.get('skipped'): print('skip'); sys.exit(0)
    print('1' if r.get('ok') else '0'); sys.exit(0)
print('missing')
" <<<"$POISONED")
  if [[ "$gecko_state" == "0" ]]; then
    pass "check gecko_price ok=0 (expected 0)"
  elif [[ "$gecko_state" == "skip" ]]; then
    pass "gecko skipped (external); poison still applied — chainlink/slot0 paths cover detection"
  else
    echo "$POISONED" | python3 -m json.tool | head -40
    fail "gecko_price did not fail after poison (state=$gecko_state)"
  fi
  "${PSQL[@]}" -c "UPDATE dex_swaps SET price_usd_token0=${ORIG_PX} WHERE ctid = (SELECT ctid FROM dex_swaps WHERE chain_id=8453 AND pool='${ANCHOR}' AND NOT is_reorged AND style<>'sample' ORDER BY block_time DESC LIMIT 1);"
  pass "restored price_usd_token0=$ORIG_PX"
else
  pass "skip chaos C (no priced anchor swap)"
fi

echo
echo "=== restore baseline ==="
FINAL=$(run_recon --samples 0)
expect_check chainlink_eth_usd 1 "$FINAL"
expect_check univ3_slot0 1 "$FINAL"
expect_check candle_ohlcv 1 "$FINAL"

echo
echo "=== API status probe (Chainlink live) ==="
st=$(curl -sS 'http://127.0.0.1:8080/api/v1/status')
echo "$st" | python3 -c 'import sys,json;d=json.load(sys.stdin);assert d.get("eth_usd_source")=="chainlink" and float(d.get("eth_usd",0))>100,d;print("PASS  status eth_usd",d["eth_usd"],"source",d["eth_usd_source"])'

echo
echo "ALL CHAOS CHECKS PASSED"
