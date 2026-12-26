//go:build integration

package mcpjackserver

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/PHPCraftdream/mcp-jack/client"
)

// listening starts a server on a free port with the user "agent" and points the
// client of the user at it.
func listening(t *testing.T, loopback bool) (*Server, identity) {
	t.Helper()
	user := register(t)
	s, err := Start(user.config(loopback))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	user.credential.Connection.BaseURL = "http://" + s.Addr() + Path
	return s, user
}

func TestServerAnswersAUserOverTheNetwork(t *testing.T) {
	for _, c := range []struct {
		loopback   bool
		encryption client.Encryption
	}{{true, "required"}, {false, "required"}} {
		s, user := listening(t, c.loopback)
		transport := &http.Transport{}
		t.Cleanup(transport.CloseIdleConnections)
		body, err := who(t, user.client(t, transport, c.encryption))
		if err != nil || !strings.Contains(body, "caller:agent") {
			t.Fatalf("loopback %v: body = %s, err = %v", c.loopback, body, err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		if body, err := who(t, user.client(t, transport, c.encryption)); err == nil {
			t.Fatalf("a closed server answered %s", body)
		}
	}
}

func TestStartReportsABusyPort(t *testing.T) {
	s, user := listening(t, true)
	_, port, err := net.SplitHostPort(s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	cfg := user.config(true)
	if cfg.Port, err = strconv.Atoi(port); err != nil {
		t.Fatal(err)
	}
	if second, err := Start(cfg); err == nil {
		_ = second.Close()
		t.Fatal("two servers on one port")
	}
}
