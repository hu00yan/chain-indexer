# chain-indexer 架构

Base（默认 `chain_id=8453`）上的白名单 DEX 索引器：Go 流水线 + TimescaleDB + Redis Pub/Sub + Next.js 看板。  
同构 profile 已预留 Ethereum / Arbitrum / BSC，但种子数据、Gecko URL 与 Web 目前按 Base 运行。

## 1. 边界（做什么 / 不做什么）

| 做 | 不做 |
| :--- | :--- |
| 白名单池/代币的 `eth_getLogs` 增量索引 | 全链创世扫块 |
| UniV2/V3 Swap、ERC-20 Transfer、WETH Deposit/Withdrawal 解码 | 钱包连接 / Swap 撮合 |
| Timescale 连续聚合 K 线 + REST/WS 看板 | Kafka / Flink / ClickHouse（未引入） |
| `reconciler` 链上不变量 + 可选 Gecko 抽样 | DexScreener 对账（代码未接） |

**为何不做全链扫**：Base ~2s/块，全量日志噪声极大；白名单 + Topic0 过滤后稳态写入约数十 rows/s，单机 PG 足够。  
**为何不用消息队列**：事件直接进 `raw_logs` / `dex_swaps`；Redis 只做 **Pub/Sub 扇出与缓存**，不是持久化 MQ。

## 2. 运行时拓扑

```mermaid
flowchart LR
  RPC["EVM RPC<br/>getLogs / getBlock / eth_call"]
  IDX["indexer<br/>advisory lock"]
  API["apiserver<br/>REST + WS"]
  WEB["web<br/>Next.js"]
  DB[("TimescaleDB")]
  RDS[("Redis<br/>Pub/Sub + cache")]
  REC["reconciler CLI"]
  SMP["sampler / discover<br/>可选批处理"]

  RPC --> IDX --> DB
  IDX --> RDS
  DB --> API
  RDS --> API
  API --> WEB
  RPC --> API
  RPC --> REC
  DB --> REC
  RPC --> SMP --> DB
```

| 进程 | 职责 |
| :--- | :--- |
| **indexer** | `pg_try_advisory_lock(chain_id)` 选主；自适应 `eth_getLogs` 窗口；reorg；解码计价；写库后 PUBLISH |
| **apiserver** | `/api/v1/*` + WS；singleflight；可选 live Chainlink  enrich `/status`；池 warm 触发 |
| **web** | 三栏看板：池列表 / K 线 / 流水；顶栏 sync·lag·ETH/USD；中英·涨跌色·主题 |
| **reconciler** | CLI（Helm CronJob 可选）；默认窗口对齐 `indexed_height` |
| **discover** | 扫 UniV3 `PoolCreated`，扩展 `pools`/`tokens` |
| **sampler** | Multicall 定步长采样写入 `price_samples`，补稀疏 K 线历史 |
| **mockrpc** | 单测 / 分叉注入 |

本地：`docker-compose` 起 `timescaledb`、`redis`、`indexer`、`apiserver`、`web`。  
Helm chart 位于 `deployments/helm/chain-indexer`；监控默认关。

环境变量前缀 **`CHAIN_INDEXER_*`**：`CHAIN_ID`、`RPC_ENDPOINTS`、`DATABASE_URL`、`REDIS_URL`、`BACKFILL_BLOCKS`、`HTTP_ADDR`、`PROBE_ADDR`、`WHALE_USD_THRESHOLD`、`RATE_LIMIT_RPS` 等。

## 3. 数据流与冷热路径

1. **热路径（跟 tip）**  
   内存 watchlist（种子 ∪ DB）→ `eth_getLogs(address[], topics)` → reorg 检查 → decoder → 事务写入 → Redis `chain-indexer:swaps|transfers` → apiserver SUBSCRIBE → WS。

2. **冷池 warm**  
   Web/API `POST /api/v1/pools/{addr}/warm` → Redis `watchlist` → indexer `ReplaceWatchlist` + `BackfillPoolRecent`（默认 ~2 万块）。  
   **不推进** `sync_state.indexed_height`（避免 warm 把全局游标跳到 tip）。

3. **启动回填**  
   `BACKFILL_BLOCKS`（compose 常配 10 万；代码默认 5 千）从 tip 或上次 `indexed_height` 继续。

4. **Header 拉取**  
   只对「有命中日志的块 + 窗口端点」调 `eth_getBlockByNumber`，不是每块都拉。

```mermaid
sequenceDiagram
  participant W as web
  participant A as apiserver
  participant R as Redis
  participant I as indexer
  participant D as Timescale

  W->>A: warm pool
  A->>R: PUBLISH watchlist
  R->>I: SUBSCRIBE
  I->>D: getLogs 窗口写 swaps（不跳 tip）
  I->>R: PUBLISH swaps
  R->>A: fanout
  A->>W: WS
```

## 4. USD 锚定

优先级：

1. **Chainlink AggregatorV3 ETH/USD**（只读 `eth_call`，无部署无 gas）  
   Base 默认 feed：`0x71041dddad3595F9CEd3DcCFBe3D1F4b0a16Bb70`  
   Indexer 刷新 → `eth_usd_prices`（`source_pool=chainlink:…`）；`/status` 可再读 live 填 `eth_usd` / `eth_usd_source=chainlink`。
2. **pool_anchor**：Chainlink 不可用时，用锚定池（Base UniV3 WETH/USDC `0xd0b53d…`）Swap 隐含价。
3. **GeckoTerminal**：仅 K 线稀疏时的 **展示降级**，以及 reconciler `--gecko` 交叉校验；**不参与**索引器 USD 计价。

`Token/WETH` 成交：`P_token_usd ≈ P_token_weth × P_eth_usd`。

## 5. 领域与存储

- 金额：`math/big` + `shopspring/decimal`；库内 `NUMERIC`；禁止业务路径 `float64`。
- 地址/哈希：入库前 `domain.NormalizeAddress` / `NormalizeHash`（小写）。

| 对象 | 说明 |
| :--- | :--- |
| `sync_blocks` / `sync_state` | parent 链、indexed/tip、reorg 计数 |
| `tokens` / `pools` | 元数据与白名单；`is_usd_anchor` |
| `raw_logs` | 原始日志超表（重放原料） |
| `dex_swaps` / `token_transfers` | 业务超表；幂等键含 `(chain_id, block_time, block_number, tx_hash, log_index)`；`is_reorged` 软删 |
| `eth_usd_prices` | ETH/USD 快照 |
| `price_samples` | sampler 非成交价点（migration `004`） |
| `candles_1m/5m/1h/1d` | Continuous Aggregates；过滤 `NOT is_reorged` |

Migrations：`migrations/001`…`006`。Compose 与 Helm（`.Files.Glob "files/*.sql"`）均全量挂载。

### 解码要点（略）

- **UniV3**：`sqrtPriceX96` → \(P_{0\to1}=(s/2^{96})^2 \cdot 10^{d_0-d_1}\)；`amount0/1` 为有符号进出池。
- **UniV2**：`Swap` + 同交易 `Sync` 更新储备。
- **WETH**：`Deposit`/`Withdrawal` 无标准 Transfer，必须单独解码才守恒。
- **Whale**：`amount_usd >= WHALE_USD_THRESHOLD`（默认 $10k）。

### Reorg

新块 `parent_hash` ≠ 本地 tip → 沿高度下溯公共祖先 → 区间标记 `is_reorged` / orphan → 从祖先+1 重放。

## 6. 正确性不变量（`cmd/reconciler`）

默认对账窗口落在 **`indexed_height`**，避免 tip 滞后时空跑窗口。

| Name | 含义 |
| :--- | :--- |
| `balance_conservation` | 窗口内池子 ERC-20 `balanceOf` 差 ≡ 索引净流入（含 tax/rebase 启发式） |
| `univ3_slot0` | 锚定池最近 Swap 的 `sqrtPriceX96` ≡ 该块 `slot0` |
| `candle_ohlcv` | 单 bar 不等式 +（有数据时）1m→1h 层次一致 |
| `chainlink_eth_usd` | live Chainlink ↔ 最近 `eth_usd_prices`（&lt;1%） |
| `gecko_price` / `gecko_random_sample` | 可选；大 lag 时易红（陈旧索引价 vs 现货），属有效信号 |

混沌脚本：`scripts/chaos_invariants.sh`（投毒 `eth_usd_prices` / `sqrt_price_x96`，期望对应检查失败后再恢复）。

## 7. 故障与运维要点

| 场景 | 行为 |
| :--- | :--- |
| RPC 429 / 单点挂 | 多 endpoint failover + getLogs 窗口折半（AIMD） |
| 公共 RPC 配额耗尽 | tip 停更；`eth_call`（Chainlink）仍可能成功 → UI 显示 ETH/USD 但成交滞后。稳态约 **$0–50/月** 付费 RPC 即可（见运维笔记）；Free Alchemy 常限 getLogs 窗口 |
| 双 indexer | advisory lock；未获锁 standby |
| 热点读 | apiserver `singleflight` + L1 进程内预序列化 JSON 微缓存（2~5s）+ L2 Redis 缓存（全读接口覆盖；K 线按周期分级 TTL 60s~15m） |
| K 线历史回看 | 支持 `24h / 7d / 30d / 1y / 3y`；本地稀疏时降级 GeckoTerminal（日线最多拉 1000 根 ≈ 2.74 年） |
| 压测基线（Kind `500m/512Mi` 单 Pod） | 5k→100k RPS 阶梯冲击下，加 L1+L2 缓存后稳态成功吞吐从 `2,605 req/s` 提至 `3,652 req/s`（总完成 `4,279 req/s`），成功中位延迟从 `670 ms` 降至 `206 ms` |

## 8. 仓库地图

```
cmd/           indexer apiserver reconciler discover sampler mockrpc
internal/
  indexer/     Pipeline / reorg / tvl / hotset / warm backfill
  decoder/     ERC20 WETH UniV2/V3
  oracle/      Chainlink eth_call
  store/       postgres redis candle_cache
  api/         REST WS gecko candles warm
  reconcile/   不变量
  discovery/   UniV3 factory
  domain/      profile seeds models
  rpc/         failover client
  hotset/      池热度打分（已接入 indexer/apiserver/store）
  archive/     JSONL 归档实现（未接线）
web/           Next.js 看板
migrations/    001–004
deployments/   compose · helm/chain-indexer · kind
scripts/       chaos_invariants.sh
```

## 9. 演进（短）

1. **现在**：单链白名单 + Timescale + Redis Pub/Sub；付费 RPC 保 tip。  
2. **下一步**：多链种子/UI 去 Base 硬编码；按需接线 archive 冷存与 retention。  
3. **更后**：仅当写入与查询量级远超单机 Timescale 再评估湖仓拆分——当前数量级用不上。
