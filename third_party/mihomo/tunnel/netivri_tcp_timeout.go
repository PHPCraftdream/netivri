package tunnel

import (
	"time"

	C "github.com/metacubex/mihomo/constant"
)

// NetivriTCPTimeouter lets an adapter extend the enclosing TCP dial timeout
// of handleTCPConn, so a slow chained pre hop has room to answer.
type NetivriTCPTimeouter interface {
	NetivriTCPTimeout() time.Duration
}

// netivriDialTimeout is the dial timeout for proxy: the adapter's
// NetivriTCPTimeout when it exceeds C.DefaultTCPTimeout, the default
// otherwise, so adapters without the interface are unchanged.
func netivriDialTimeout(proxy C.Proxy) time.Duration {
	timeout := C.DefaultTCPTimeout
	if t, ok := proxy.Adapter().(NetivriTCPTimeouter); ok {
		if d := t.NetivriTCPTimeout(); d > timeout {
			timeout = d
		}
	}
	return timeout
}
