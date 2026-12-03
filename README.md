# chain-indexer

跑在 **Base 主网**（`ChainID=8453`）上的 DEX 与 Token 实时索引及行情看板。

## 架构简述

- **存储**：PostgreSQL 16 + TimescaleDB — `raw_logs` 原始日志超表 + `dex_swaps` / `token_transfers` + 连续聚合 K 线（`candles_1m/5m/1h/1d`）
- **缓存与实时推送**：Redis 7 — 接口/K 线缓存、池热度打分（hotset）、Pub/Sub 推送至 WebSocket
- **索引器**：`cmd/indexer`（`fetcher → decoder → sink`），`pg_try_advisory_lock` 选主、reorg 回滚、自适应 `getLogs` 窗口
- **API**：`cmd/apiserver` — REST + WebSocket、`singleflight` + L1/L2 缓存 + 限流
- **前端**：`web/` — Next.js + TypeScript + `lightweight-charts` 单页看板
- **对账与辅助**：`cmd/reconciler`（链上不变量对账）、`cmd/sampler`、`cmd/discover`、`cmd/mockrpc`

详细设计与数据流见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

## 本地演示（Docker Compose）

需要先启动 Docker：

```bash
make docker-build WEB_API_BASE=http://127.0.0.1:8080 WEB_WS_BASE=ws://127.0.0.1:8080
docker compose up -d
# 启动前端看板：
docker compose --profile web up -d
```

- 前端看板：`http://127.0.0.1:3000`
- REST / WS API：`http://127.0.0.1:8080`

> 无本地数据库快速冒烟（仅拉最近 100 个 Base 区块到内存）：
> ```bash
> go run ./cmd/indexer --once-blocks 100 --allow-memory-fallback
> ```

## 配置说明

默认全部通过 `CHAIN_INDEXER_*` 环境变量配置；[configs/chain-indexer.example.yaml](configs/chain-indexer.example.yaml) 是可选的本地 YAML 模板，需要时可通过 `--config configs/chain-indexer.example.yaml` 传入。

## Kind / Helm 部署

需本机提前安装 `docker`、`kind`、`kubectl`、`helm`，并确保本机 `:30080` 与 `:30300` 端口未被其他集群占用：

```bash
make cluster-up deploy
```

- API：`http://127.0.0.1:30080` · Web：`http://127.0.0.1:30300`
- 单独校验 Chart：`make helm-lint`

## 测试与检查

```bash
go vet ./cmd/... ./internal/...
make test
cd web && npm run lint && npx tsc --noEmit
```

## License

[Apache-2.0](LICENSE)
