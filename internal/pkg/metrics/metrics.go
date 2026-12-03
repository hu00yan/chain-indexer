package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry wraps a Prometheus registry with chain-indexer process metrics.
type Registry struct {
	reg *prometheus.Registry

	RPCRequests      *prometheus.CounterVec
	RPCErrors        *prometheus.CounterVec
	RPCLatency       *prometheus.HistogramVec
	BlocksIndexed    *prometheus.CounterVec
	ReorgsTotal      *prometheus.CounterVec
	SwapsIndexed     *prometheus.CounterVec
	TransfersIndexed *prometheus.CounterVec
	IndexedHeight    *prometheus.GaugeVec
	ChainTipHeight   *prometheus.GaugeVec
	HTTPRequests     *prometheus.CounterVec
	WSConnections    prometheus.Gauge
}

// New creates a registry with process collectors and chain-indexer metrics.
func New(service string) *Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	constNs := "chain_indexer"
	labels := prometheus.Labels{"service": service}

	r := &Registry{reg: reg}
	r.RPCRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace:   constNs,
		Name:        "rpc_requests_total",
		Help:        "EVM JSON-RPC requests",
		ConstLabels: labels,
	}, []string{"method", "endpoint"})
	r.RPCErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace:   constNs,
		Name:        "rpc_errors_total",
		Help:        "EVM JSON-RPC errors",
		ConstLabels: labels,
	}, []string{"method", "endpoint", "kind"})
	r.RPCLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace:   constNs,
		Name:        "rpc_latency_seconds",
		Help:        "EVM JSON-RPC latency",
		ConstLabels: labels,
		Buckets:     prometheus.DefBuckets,
	}, []string{"method"})
	r.BlocksIndexed = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace:   constNs,
		Name:        "blocks_indexed_total",
		Help:        "Blocks successfully indexed",
		ConstLabels: labels,
	}, []string{"chain_id"})
	r.ReorgsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace:   constNs,
		Name:        "reorgs_total",
		Help:        "Detected chain reorganizations",
		ConstLabels: labels,
	}, []string{"chain_id"})
	r.SwapsIndexed = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace:   constNs,
		Name:        "swaps_indexed_total",
		Help:        "DEX swaps indexed",
		ConstLabels: labels,
	}, []string{"chain_id"})
	r.TransfersIndexed = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace:   constNs,
		Name:        "transfers_indexed_total",
		Help:        "Token transfers indexed",
		ConstLabels: labels,
	}, []string{"chain_id"})
	r.IndexedHeight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace:   constNs,
		Name:        "indexed_height",
		Help:        "Last indexed block height",
		ConstLabels: labels,
	}, []string{"chain_id"})
	r.ChainTipHeight = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace:   constNs,
		Name:        "chain_tip_height",
		Help:        "Observed chain tip height",
		ConstLabels: labels,
	}, []string{"chain_id"})
	r.HTTPRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace:   constNs,
		Name:        "http_requests_total",
		Help:        "HTTP API requests",
		ConstLabels: labels,
	}, []string{"method", "path", "status"})
	r.WSConnections = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace:   constNs,
		Name:        "ws_connections",
		Help:        "Active WebSocket connections",
		ConstLabels: labels,
	})

	reg.MustRegister(
		r.RPCRequests, r.RPCErrors, r.RPCLatency,
		r.BlocksIndexed, r.ReorgsTotal, r.SwapsIndexed, r.TransfersIndexed,
		r.IndexedHeight, r.ChainTipHeight, r.HTTPRequests, r.WSConnections,
	)
	return r
}

// Handler exposes Prometheus scrape endpoint.
func (r *Registry) Handler() http.Handler {
	return promhttp.HandlerFor(r.reg, promhttp.HandlerOpts{Registry: r.reg})
}

// Gatherer returns the underlying gatherer for tests.
func (r *Registry) Gatherer() prometheus.Gatherer { return r.reg }
