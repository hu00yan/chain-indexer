# ChainScope

Cloud-native EVM token market & event analytics platform.

**Default chain:** Base Mainnet (`ChainID=8453`). Transparent adapters also cover Ethereum (`1`), Arbitrum (`42161`), and BSC (`56`).

## Stack

- **Storage:** PostgreSQL 16 + TimescaleDB (immutable `raw_logs` + derived hypertables + continuous aggregates)
- **Cache / realtime:** Redis 7 (metadata cache, Pub/Sub fan-out)
- **Indexer:** single `cmd/indexer` pipeline (`fetcher → decoder → sink`) with `pg_try_advisory_lock(chain_id)`
- **API:** REST + WebSocket (`cmd/apiserver`)
- **UI:** Next.js dark analytics dashboard (`web/`)
- **Deploy:** Kind + Helm (`deployments/`)

## Quick start

```bash
make build test
make cluster-up deploy
```

See `docs/ARCHITECTURE.md` after the full build lands on `feat/full-build`.

## License

MIT
