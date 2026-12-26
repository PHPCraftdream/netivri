package core

import (
	"sort"
	"time"

	"github.com/metacubex/mihomo/tunnel/statistic"
)

// Connection is one open connection through the proxy.
type Connection struct {
	ID      string
	Account string // login; empty without authentication
	Network string // tcp or udp
	Source  string // the client's address
	Target  string // host:port
	Node    string // node label, or ActivityDirect / ActivityNode
	Start   time.Time
	// Upload and Download are the bytes moved so far.
	Upload   int64
	Download int64
}

// Connections returns the open connections, the newest first. Like Activity it
// reads Mihomo's trackers and is safe to call while the instance runs.
func (i *Instance) Connections() []Connection {
	return listConnections(managerSource{statistic.DefaultManager}, i.state().connLabels)
}

// CloseConnections closes the open connections that match and returns how many
// it closed.
func (i *Instance) CloseConnections(match func(Connection) bool) int {
	return closeConnections(managerSource{statistic.DefaultManager}, i.state().connLabels, match)
}

// connectionOf describes a tracker; ok is false without its metadata.
func connectionOf(t throughputTracker, labels map[string]string) (Connection, bool) {
	info := t.Info()
	if info == nil || info.Metadata == nil {
		return Connection{}, false
	}
	return Connection{
		ID:       t.ID(),
		Account:  info.Metadata.InUser,
		Network:  info.Metadata.NetWork.String(),
		Source:   info.Metadata.SourceAddress(),
		Target:   info.Metadata.RemoteAddress(),
		Node:     activityLabel(info.Chain, labels),
		Start:    info.Start,
		Upload:   info.UploadTotal.Load(),
		Download: info.DownloadTotal.Load(),
	}, true
}

func listConnections(source trackerSource, labels map[string]string) []Connection {
	out := []Connection{}
	source.Range(func(t throughputTracker) bool {
		if c, ok := connectionOf(t, labels); ok {
			out = append(out, c)
		}
		return true
	})
	sort.Slice(out, func(x, y int) bool {
		if !out[x].Start.Equal(out[y].Start) {
			return out[x].Start.After(out[y].Start)
		}
		return out[x].ID < out[y].ID
	})
	return out
}

func closeConnections(source trackerSource, labels map[string]string, match func(Connection) bool) int {
	var matched []throughputTracker
	source.Range(func(t throughputTracker) bool {
		if c, ok := connectionOf(t, labels); ok && match(c) {
			matched = append(matched, t)
		}
		return true
	})
	closed := 0
	for _, t := range matched {
		// Every tracker of Mihomo can be closed; closing it drops it from the list.
		if c, ok := t.(interface{ Close() error }); ok {
			_ = c.Close()
			closed++
		}
	}
	return closed
}
