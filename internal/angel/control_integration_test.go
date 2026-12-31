//go:build integration

package angel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && (host == "127.0.0.1" || host == "::1")
}

func requireStatus(t *testing.T, _ *Server, c Client, wantPID int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := c.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.Angel != "running" || st.PID != wantPID {
		t.Errorf("status angel=%q pid=%d", st.Angel, st.PID)
	}
}

func TestControlServerLive(t *testing.T) {
	s, err := StartServer("secret", func() Status { return Status{Angel: "running", PID: 99, Listen: "127.0.0.1:7890"} }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if !isLoopbackAddr(s.Addr()) {
		t.Fatalf("addr=%s", s.Addr())
	}
	c := Client{Addr: s.Addr(), Token: "secret"}
	requireStatus(t, s, c, 99)
	if _, err := (Client{Addr: s.Addr(), Token: "bad"}).Status(context.Background()); !errors.Is(err, ErrControlRejected) {
		t.Error("wrong token was not rejected")
	}
	called := make(chan struct{})
	s2, err := StartServer("t2", func() Status { return Status{} }, func() { close(called) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := (Client{Addr: s2.Addr(), Token: "t2"}).Stop(ctx); err != nil {
		t.Fatal("stop request failed")
	}
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("stop callback was not invoked")
	}
}

func TestControlServerClosed(t *testing.T) {
	s, err := StartServer("secret", func() Status { return Status{} }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	addr := s.Addr()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := (Client{Addr: addr, Token: "secret"}).Status(ctx); err == nil {
		t.Error("Status succeeded after Close")
	}
}

func TestProbeUnreachableRemovesStaleState(t *testing.T) {
	home := t.TempDir()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	st := testState()
	st.Control = addr
	if err := WriteState(home, st); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(context.Background(), home); !errors.Is(err, ErrNotRunning) {
		t.Error("Probe did not report not running")
	}
	if stateExists(home) {
		t.Error("state remains")
	}
}

func TestProbePidMismatch(t *testing.T) {
	s, err := StartServer("secret", func() Status { return Status{Angel: "running", PID: 12345} }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	home := t.TempDir()
	st := testState()
	st.Control = s.Addr()
	st.Token = "secret"
	if err := WriteState(home, st); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(context.Background(), home); !errors.Is(err, ErrNotRunning) {
		t.Error("Probe did not report not running")
	}
	if stateExists(home) {
		t.Error("state remains")
	}
}

func TestProbeLiveAngel(t *testing.T) {
	// The live answer differs from the state file in listen and auth: the
	// caller must get both, unmixed.
	live := Status{Angel: "running", PID: 4321, Listen: "127.0.0.1:7891", Auth: "enabled"}
	s, err := StartServer("secret", func() Status { return live }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	home := t.TempDir()
	st := testState() // PID 4321, auth none; its listen differs from the live one
	st.Control = s.Addr()
	st.Token = "secret"
	if err := WriteState(home, st); err != nil {
		t.Fatal(err)
	}
	gotState, gotLive, err := ProbeLive(context.Background(), home)
	if err != nil {
		t.Fatalf("ProbeLive: %v", err)
	}
	if gotState.Listen != st.Listen || gotState.Auth != "none" || gotState.Token != "secret" {
		t.Errorf("state = listen %q auth %q, want the state file values", gotState.Listen, gotState.Auth)
	}
	if gotLive.Listen != "127.0.0.1:7891" || gotLive.Auth != "enabled" || gotLive.PID != 4321 {
		t.Errorf("live = %+v, want the live answer", gotLive)
	}
}

func TestClientWithoutAuthRejectedLive(t *testing.T) {
	s, err := StartServer("secret", func() Status { return Status{} }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+s.Addr()+"/v1/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Do(req) //nolint:gosec // G704: target is the loopback test control server
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status=%d want 401", resp.StatusCode)
	}
}

func TestControlServerWake(t *testing.T) {
	s, err := StartServer("secret", func() Status { return Status{} }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	c := Client{Addr: s.Addr(), Token: "secret"}
	if closed, err := c.Wake(t.Context(), true); err != nil || closed != 0 {
		t.Fatalf("before OnWake: closed %d, err %v", closed, err)
	}
	var asked []bool
	s.OnWake(func(newNetwork bool) int { asked = append(asked, newNetwork); return 4 })
	for _, newNetwork := range []bool{false, true} {
		if closed, err := c.Wake(t.Context(), newNetwork); err != nil || closed != 4 {
			t.Fatalf("closed %d, err %v", closed, err)
		}
	}
	if len(asked) != 2 || asked[0] || !asked[1] {
		t.Errorf("asked %v", asked)
	}
	if _, err := (Client{Addr: s.Addr(), Token: "bad"}).Wake(t.Context(), true); !errors.Is(err, ErrControlRejected) {
		t.Error("wrong token was not rejected")
	}
}
