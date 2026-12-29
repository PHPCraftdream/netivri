package mcpjackserver

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	jackserver "github.com/PHPCraftdream/mcp-jack/server"
)

// peerSource is the address of a peer; one IPv6 host owns a whole /64.
func peerSource(remote string) string {
	peer, err := netip.ParseAddrPort(remote)
	if err != nil {
		return remote
	}
	ip := peer.Addr().Unmap().WithZone("")
	if ip.Is6() {
		network, _ := ip.Prefix(64)
		return network.String()
	}
	return ip.String()
}

// admission bounds unauthenticated work before signatures are checked. With
// perSource one address cannot use up what is meant for all.
func admission(nonces *jackserver.NonceStore, perSource bool, next http.Handler) http.Handler {
	slots := make(chan struct{}, maxConcurrent)
	var mu sync.Mutex
	var second int64
	var admitted int
	recent, active := map[string]int{}, map[string]int{} // requests per source
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().Unix()
		mu.Lock()
		if now != second {
			second, admitted = now, 0
			clear(recent)
		}
		allowed := true
		if perSource {
			from := peerSource(r.RemoteAddr)
			recent[from]++
			active[from]++
			defer func() {
				mu.Lock()
				defer mu.Unlock()
				if active[from]--; active[from] == 0 {
					delete(active, from)
				}
			}()
			allowed = recent[from] <= sourceRate && active[from] <= sourceConcurrent
		}
		if allowed {
			admitted++
			allowed = admitted <= ratePerSecond
		}
		mu.Unlock()
		if allowed {
			nonces.Purge(now)
			allowed = nonces.Len() < maxNonces
		}
		if !allowed {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var onionName = regexp.MustCompile(`(?i)^[a-z2-7]{56}\.onion$`)

// hostGuard refuses requests a web page can drive (DNS rebinding) before any
// signature is checked: on a loopback address the Host must name this machine
// or be an onion service, which no web page can point at a local port, and a
// present Origin must be local. A network address goes by any name (DNS, a
// router); every call is signed and encrypted there too.
func hostGuard(bind string, loopback bool, next http.Handler) http.Handler {
	local := func(name string) bool {
		if strings.EqualFold(name, "localhost") || strings.EqualFold(name, bind) {
			ip := net.ParseIP(name)
			return ip == nil || !ip.IsUnspecified()
		}
		ip := net.ParseIP(name)
		return ip != nil && ip.IsLoopback()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := hostname(r.Host) // never X-Forwarded-Host
		if loopback && !local(host) && !onionName.MatchString(host) {
			http.Error(w, "untrusted host", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !local(hostname(u.Host)) {
				http.Error(w, "untrusted origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// hostname is the bare host of "host" or "host:port".
func hostname(hostport string) string {
	h := hostport
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	} else {
		h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	}
	return strings.TrimSuffix(h, ".")
}

// boundedListener closes the connections over the limits at once: clients open
// one for every request, and a connection may stay idle or send slowly.
type boundedListener struct {
	net.Listener
	mu    sync.Mutex
	total int
	held  map[string]int // per peerSource
}

func newBoundedListener(listener net.Listener) *boundedListener {
	return &boundedListener{Listener: listener, held: map[string]int{}}
}

func (l *boundedListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		from := peerSource(conn.RemoteAddr().String())
		if l.take(from) {
			return &boundedConn{Conn: conn, release: sync.OnceFunc(func() { l.give(from) })}, nil
		}
		_ = conn.Close()
	}
}

func (l *boundedListener) take(from string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= maxConnections || l.held[from] >= sourceConnections {
		return false
	}
	l.total++
	l.held[from]++
	return true
}

func (l *boundedListener) give(from string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if l.held[from]--; l.held[from] == 0 {
		delete(l.held, from)
	}
}

type boundedConn struct {
	net.Conn
	release func()
}

func (c *boundedConn) Close() error {
	defer c.release()
	return c.Conn.Close()
}
