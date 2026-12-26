package core

import (
	"net/netip"
	"reflect"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

// closingTracker records that it was closed.
type closingTracker struct {
	*fakeTracker
	closed *[]string
}

func (t closingTracker) Close() error {
	*t.closed = append(*t.closed, t.id)
	return nil
}

func connTracker(id, login string, port uint16, start time.Time, closed *[]string) throughputTracker {
	info := &statistic.TrackerInfo{
		Metadata: &C.Metadata{
			InUser: login, NetWork: C.TCP, Host: "example.org", DstPort: 443,
			SrcIP: netip.MustParseAddr("127.0.0.1"), SrcPort: port,
		},
		Start: start,
		Chain: C.Chain{"netivri-r0-0", "group"},
	}
	info.UploadTotal.Store(int64(port))
	info.DownloadTotal.Store(int64(port) * 2)
	return closingTracker{&fakeTracker{id: id, info: info}, closed}
}

func TestListConnectionsNewestFirst(t *testing.T) {
	var closed []string
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	source := &fakeTrackerSource{trackers: []throughputTracker{
		connTracker("b", "alice", 1001, old, &closed),
		connTracker("a", "bob", 1002, old, &closed),
		connTracker("c", "alice", 1003, old.Add(time.Minute), &closed),
		&fakeTracker{id: "no-info"},
		&fakeTracker{id: "no-metadata", info: &statistic.TrackerInfo{}},
	}}
	got := listConnections(source, activityLabels)
	ids := make([]string, len(got))
	for i, c := range got {
		ids[i] = c.ID
	}
	if !reflect.DeepEqual(ids, []string{"c", "a", "b"}) {
		t.Fatalf("order = %v", ids)
	}
	want := Connection{
		ID: "c", Account: "alice", Network: "tcp", Source: "127.0.0.1:1003", Target: "example.org:443",
		Node: "main/a", Start: old.Add(time.Minute), Upload: 1003, Download: 2006,
	}
	if got[0] != want {
		t.Errorf("connection = %+v, want %+v", got[0], want)
	}
	if empty := listConnections(&fakeTrackerSource{}, nil); empty == nil || len(empty) != 0 {
		t.Errorf("no connections = %#v", empty)
	}
}

func TestCloseConnectionsClosesTheMatchingOnes(t *testing.T) {
	var closed []string
	source := &fakeTrackerSource{trackers: []throughputTracker{
		connTracker("1", "alice", 1001, time.Time{}, &closed),
		connTracker("2", "bob", 1002, time.Time{}, &closed),
		connTracker("3", "alice", 1003, time.Time{}, &closed),
		// Matched but without Close: not counted.
		activityTracker("4", "alice", C.Chain{"DIRECT"}, 0, 0),
	}}
	n := closeConnections(source, activityLabels, func(c Connection) bool { return c.Account == "alice" })
	if n != 2 || !reflect.DeepEqual(closed, []string{"1", "3"}) {
		t.Fatalf("closed %d: %v", n, closed)
	}
	closed = nil
	if n := closeConnections(source, nil, func(Connection) bool { return false }); n != 0 || closed != nil {
		t.Fatalf("closed %d: %v", n, closed)
	}
}
