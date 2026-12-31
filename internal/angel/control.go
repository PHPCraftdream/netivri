package angel

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// NewToken returns 32 random bytes as hex: the local control secret.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// AccountInfo describes an account's configured provider and exit-country route.
type AccountInfo struct {
	Login          string        `json:"login"`
	Provider       string        `json:"provider"`
	ExitCountry    string        `json:"exit_country"`
	Exit           string        `json:"exit,omitempty"`
	AllowedClients string        `json:"allowed_clients"`
	Chain          *AccountChain `json:"chain,omitempty"`
	HopPools       []HopPoolInfo `json:"hop_pools,omitempty"`
}

// HopPoolInfo reports counts and safe identifiers for a multi-hop route role.
type HopPoolInfo struct {
	Role               string    `json:"role"`
	HopCount           int       `json:"hop_count"`
	ActiveCount        int       `json:"active_count"`
	QuarantinedCount   int       `json:"quarantined_count"`
	UnpersistableCount int       `json:"unpersistable_count,omitempty"`
	Hops               []HopInfo `json:"hops"`
}

// HopInfo reports one hop using only its short opaque key prefix.
type HopInfo struct {
	ID                 string `json:"id,omitempty"`
	State              string `json:"state"`
	Trips              int    `json:"trips"`
	NextRevivalSeconds *int64 `json:"next_revival_seconds,omitempty"`
}

// AccountChain is the effective, redacted SOCKS5 chain configuration for an account.
type AccountChain struct {
	PreSOCKS5        []string `json:"pre_socks5"`
	PreSOCKS5Source  string   `json:"pre_socks5_source"`
	PreSOCKS5Auth    bool     `json:"pre_socks5_auth"`
	PostSOCKS5       []string `json:"post_socks5"`
	PostSOCKS5Source string   `json:"post_socks5_source"`
	PostSOCKS5Auth   bool     `json:"post_socks5_auth"`
}

// NodeUse is the live traffic of one account through one node. Node is the
// node label ({PROVIDER}/{NODE_ID}, as in `node list` and `stats`), or "direct"
// or "node" for traffic that used no route node.
type NodeUse struct {
	Node          string `json:"node"`
	Name          string `json:"name,omitempty"` // display name from the subscription
	Provider      string `json:"provider,omitempty"`
	Country       string `json:"country,omitempty"`
	Connections   int    `json:"connections"`
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
}

// AccountActivity is what one account is doing now: whether it has open
// connections, how much traffic they carry, and through which nodes, providers
// and countries (the busiest first).
type AccountActivity struct {
	Login         string    `json:"login"`
	Active        bool      `json:"active"`
	Connections   int       `json:"connections"`
	UploadBytes   int64     `json:"upload_bytes"`
	DownloadBytes int64     `json:"download_bytes"`
	Providers     []string  `json:"providers"`
	Countries     []string  `json:"countries"`
	Nodes         []NodeUse `json:"nodes"`
}

// NodeHealth is the last probe result of one node proxy.
type NodeHealth struct {
	Name    string `json:"name"` // internal proxy name, never the provider name
	Alive   bool   `json:"alive"`
	DelayMS int64  `json:"delay_ms"` // 0 until a probe succeeded
	// Label is the node label ({PROVIDER}/{NODE_ID}); empty when the
	// instance runs without account routes.
	Label string `json:"label,omitempty"`
	// Down is the routing state of the node: true once its probes or dials
	// failed enough for new connections to skip it. A single failed probe
	// makes Alive false but not Down. nil when unknown.
	Down *bool `json:"down,omitempty"`
	// Provider, Country and NodeName describe the node behind the label the
	// way `stats` and `activity` do; empty when unknown.
	Provider string `json:"provider,omitempty"`
	Country  string `json:"country,omitempty"`
	NodeName string `json:"node_name,omitempty"`
}

// WarmInfo is the warm-up state of the running instance.
type WarmInfo struct {
	// Alive counts the nodes whose last probe succeeded; Total is the
	// number of nodes.
	Alive         int          `json:"alive"`
	Total         int          `json:"total"`
	Probes        uint64       `json:"probes"`
	ProbeFailures uint64       `json:"probe_failures"`
	PoolHits      uint64       `json:"pool_hits"`
	PoolMisses    uint64       `json:"pool_misses"`
	PoolDiscards  uint64       `json:"pool_discards"`
	Nodes         []NodeHealth `json:"nodes"`
}

// StatsInfo describes the node statistics store of the running instance.
type StatsInfo struct {
	Path    string `json:"path"`
	Dropped uint64 `json:"dropped"` // samples lost to a full write queue
}

// AffinityInfo counts the site-to-node bindings of the running instance and
// its hedged dials.
type AffinityInfo struct {
	Bindings  int    `json:"bindings"`
	Rebinds   uint64 `json:"rebinds"`
	Returns   uint64 `json:"returns"`    // bindings moved back to a better tier
	Hedges    uint64 `json:"hedges"`     // hedge attempts started
	HedgeWins uint64 `json:"hedge_wins"` // dials won by the hedge attempt
	// Restored is how many persisted bindings were loaded at the latest
	// start or reload of the core. SavedAt is the last successful write of
	// the bindings to the statistics store (RFC3339 UTC), omitted when
	// none.
	Restored int    `json:"restored"`
	SavedAt  string `json:"saved_at,omitempty"`
}

// RefreshInfo reports the automatic subscription refresh of the angel.
type RefreshInfo struct {
	IntervalSeconds int64  `json:"interval_seconds"` // 0 when the refresh is off
	OK              uint64 `json:"ok"`               // refreshes that stored a new snapshot
	Failed          uint64 `json:"failed"`           // refreshes that failed or were rejected
	LastAt          string `json:"last_at,omitempty"`
	LastError       string `json:"last_error,omitempty"` // code and message, never a URL
}

// ReloadInfo reports how the angel applied changed files to the running core.
type ReloadInfo struct {
	Count     uint64 `json:"count"` // restarts of the core caused by a changed configuration
	LastAt    string `json:"last_at,omitempty"`
	LastError string `json:"last_error,omitempty"` // why the newest files are not applied
}

// ServerInfo describes a running server endpoint without exposing secrets.
type ServerInfo struct {
	Name           string   `json:"name"`
	Protocol       string   `json:"protocol"`
	Listen         string   `json:"listen"`
	Accounts       []string `json:"accounts"`
	Connections    int      `json:"connections"`
	DroppedClients uint64   `json:"dropped_clients"`
	Members        []string `json:"members,omitempty"`
	Default        bool     `json:"default,omitempty"`
	Unclassified   uint64   `json:"unclassified,omitempty"`
	SlowFirstByte  uint64   `json:"slow_first_byte,omitempty"`
	Replayed       uint64   `json:"replayed,omitempty"`
	Ambiguous      uint64   `json:"ambiguous,omitempty"`
}

// MCPJackInfo describes the mcp-jack server of the running
// instance.
type MCPJackInfo struct {
	Listen string `json:"listen,omitempty"`
	Access string `json:"access"`
	Error  string `json:"error,omitempty"` // why it does not serve
}

// Status is the live answer of GET /v1/status.
type Status struct {
	Angel      string   `json:"angel"`
	Foreground bool     `json:"foreground"`
	PID        int      `json:"pid"`
	Listen     string   `json:"listen"`
	Core       string   `json:"core,omitempty"`
	Protocols  []string `json:"protocols"`
	Auth       string   `json:"auth"`
	Route      string   `json:"route"`
	// AllowedClients is the effective listen.allowed_clients value ("*" when unset).
	AllowedClients string        `json:"allowed_clients"`
	StartedAt      string        `json:"started_at"`
	Version        string        `json:"version"`
	Accounts       []AccountInfo `json:"accounts,omitempty"`
	// HopPools are the hop pools of the global default route (connections
	// without an account route); omitted when it has no pool of several hops.
	HopPools []HopPoolInfo `json:"hop_pools,omitempty"`
	Servers  []ServerInfo  `json:"servers,omitempty"`
	// Activity has one entry per account while the core runs.
	Activity []AccountActivity `json:"activity,omitempty"`
	Warm     *WarmInfo         `json:"warm,omitempty"`
	Stats    *StatsInfo        `json:"stats,omitempty"`
	Affinity *AffinityInfo     `json:"affinity,omitempty"`
	Refresh  *RefreshInfo      `json:"refresh,omitempty"`
	Reload   *ReloadInfo       `json:"reload,omitempty"`
	MCPJack  *MCPJackInfo      `json:"mcp-jack,omitempty"`
}

// Server is the loopback control HTTP server. It always binds 127.0.0.1:0,
// independent of the proxy bind address.
type Server struct {
	ln     net.Listener
	srv    *http.Server
	addr   string // "127.0.0.1:<port>"
	token  string
	status func() Status
	stop   func()
	once   sync.Once
	wake   atomic.Pointer[func(newNetwork bool) int]
}

// StartServer starts the control server. stop is invoked at most once, by
// the first POST /v1/stop.
func StartServer(token string, status func() Status, stop func()) (*Server, error) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", "0"))
	if err != nil {
		return nil, fmt.Errorf("listen control port: %w", err)
	}
	s := &Server{ln: ln, addr: ln.Addr().String(), token: token, status: status, stop: stop}
	s.srv = &http.Server{
		Handler:           http.MaxBytesHandler(http.HandlerFunc(s.handle), 1<<20),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// OnWake sets what POST /v1/wake calls: the device woke up or, with
// newNetwork, is on another network. It returns how many connections it closed.
func (s *Server) OnWake(wake func(newNetwork bool) int) { s.wake.Store(&wake) }

// Addr returns the 127.0.0.1:<port> address the server listens on.
func (s *Server) Addr() string { return s.addr }

// Close shuts the server down gracefully (in-flight requests, such as the
// stop answer, finish) and forces it after two seconds. A server that never
// started closes as a no-op.
func (s *Server) Close() error {
	if s.srv == nil || s.ln == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.srv.Shutdown(ctx); err != nil {
		return s.srv.Close()
	}
	return nil
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	// Cheap DNS-rebinding guard: only the exact loopback host:port of this
	// listener is accepted.
	if r.Host != s.addr {
		writeCtlErr(w, http.StatusForbidden, "FORBIDDEN_HOST", "forbidden")
		return
	}
	if !s.authorized(r) {
		writeCtlErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "unauthorized")
		return
	}
	switch {
	case r.URL.Path == "/v1/status" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, s.status())
	case r.URL.Path == "/v1/stop" && r.Method == http.MethodPost:
		writeJSON(w, http.StatusAccepted, map[string]bool{"stopping": true})
		// The answer must reach the client before the angel starts to stop.
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		s.once.Do(s.stop)
	case r.URL.Path == "/v1/wake" && r.Method == http.MethodPost:
		closed := 0
		if wake := s.wake.Load(); wake != nil {
			closed = (*wake)(r.URL.Query().Get("new_network") == "1")
		}
		writeJSON(w, http.StatusOK, map[string]int{"closed": closed})
	case r.URL.Path == "/v1/status" || r.URL.Path == "/v1/stop" || r.URL.Path == "/v1/wake":
		writeCtlErr(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	default:
		writeCtlErr(w, http.StatusNotFound, "NOT_FOUND", "not found")
	}
}

// authorized checks the bearer token in constant time.
func (s *Server) authorized(r *http.Request) bool {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) <= len(prefix) || h[:len(prefix)] != prefix {
		return false
	}
	got := h[len(prefix):]
	return len(got) == len(s.token) && subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The status line is already written: a failed write means the client went away.
		return
	}
}

func writeCtlErr(w http.ResponseWriter, code int, errCode, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "error": map[string]string{"code": errCode, "message": msg}})
}

// ErrControlRejected marks a non-2xx control answer.
var ErrControlRejected = errors.New("control request rejected")

// ErrStatusShape marks a live angel whose status answer does not decode in
// full: it runs another netivri build. Its pid and the scalar header still
// decode, so it is told apart from a dead angel and can be stopped.
var ErrStatusShape = errors.New("the running angel is another netivri build")

// statusHeader holds the status fields every build answers in the same shape.
type statusHeader struct {
	Angel      string   `json:"angel"`
	Foreground bool     `json:"foreground"`
	PID        int      `json:"pid"`
	Listen     string   `json:"listen"`
	Protocols  []string `json:"protocols"`
	Auth       string   `json:"auth"`
	StartedAt  string   `json:"started_at"`
	Version    string   `json:"version"`
}

// parseControlStatus decodes a /v1/status answer. An answer whose header
// decodes but whose body does not returns that header with ErrStatusShape.
func parseControlStatus(data []byte, code int) (Status, error) {
	if code != http.StatusOK {
		return Status{}, fmt.Errorf("%w: HTTP %d", ErrControlRejected, code)
	}
	var st Status
	if err := json.Unmarshal(data, &st); err != nil {
		var h statusHeader
		if json.Unmarshal(data, &h) != nil || h.PID <= 0 {
			return Status{}, fmt.Errorf("decode status answer: %w", err)
		}
		v := h.Version
		if v == "" {
			v = "unknown"
		}
		return Status{
				Angel: h.Angel, Foreground: h.Foreground, PID: h.PID, Listen: h.Listen,
				Protocols: h.Protocols, Auth: h.Auth, StartedAt: h.StartedAt, Version: h.Version,
			}, fmt.Errorf("%w (pid %d, version %s); restart it: netivri down, then netivri up (decode status answer: %w)",
				ErrStatusShape, h.PID, v, err)
	}
	return st, nil
}
