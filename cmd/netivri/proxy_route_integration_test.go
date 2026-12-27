//go:build integration

package main

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	mihomoAuth "github.com/metacubex/mihomo/component/auth"
	"golang.org/x/net/proxy"

	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/core"
)

const proxyRouteTimeout = 30 * time.Second

// connectLog is a SOCKS5 proxy without authentication that records what it is
// asked to connect to.
type connectLog struct {
	mu      sync.Mutex
	targets []string
}

func (l *connectLog) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.targets...)
}

func startConnectLog(t *testing.T) (*connectLog, string) {
	t.Helper()
	log := &connectLog{}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go log.serve(c)
		}
	}()
	return log, ln.Addr().String()
}

func (l *connectLog) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(proxyRouteTimeout))
	read := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil
		}
		return b
	}
	greeting := read(2)
	if greeting == nil || read(int(greeting[1])) == nil {
		return
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return
	}
	request := read(4)
	if request == nil {
		return
	}
	var host string
	switch request[3] {
	case 1:
		if ip := read(4); ip != nil {
			host = net.IP(ip).String()
		}
	case 3:
		if size := read(1); size != nil {
			host = string(read(int(size[0])))
		}
	}
	port := read(2)
	if host == "" || port == nil {
		return
	}
	target := net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port))))
	l.mu.Lock()
	l.targets = append(l.targets, target)
	l.mu.Unlock()
	up, err := (&net.Dialer{Timeout: proxyRouteTimeout}).DialContext(context.Background(), "tcp", target)
	if err != nil {
		_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer func() { _ = up.Close() }()
	if _, err := c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
		return
	}
	go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
	_, _ = io.Copy(c, up)
}

// An account with pre and post proxies and no subscription reaches the
// destination through both, in that order.
func TestProxyRouteChainsPreAndPost(t *testing.T) {
	first, firstAddr := startConnectLog(t)
	second, secondAddr := startConnectLog(t)
	echo, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	t.Cleanup(func() { _ = echo.Close() })
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()

	cfg := config.Default()
	cfg.Accounts = []config.Account{{
		Login:     "alice",
		PreSOCKS5: config.HopList{"socks5://" + firstAddr}, PostSOCKS5: config.HopList{"socks5://" + secondAddr},
	}}
	routes, err := buildAccountRoutePool(cfg.Accounts, nil, nil, nil)
	if err != nil {
		t.Fatalf("build account routes: %v", err)
	}
	live := &liveAngel{opts: upOptions{Home: t.TempDir()}}
	users := mihomoAuth.NewAuthenticator([]mihomoAuth.AuthUser{{User: "alice", Pass: "alice-test-password"}})
	options, _, err := live.routeOptionsWithLoggerChecked(desiredState{cfg: cfg, bind: "127.0.0.1", pool: routes}, users, nil)
	if err != nil {
		t.Fatalf("build core options: %v", err)
	}
	options.Warm = nil // probes would add connections to the logs
	instance, err := core.Start(context.Background(), options)
	if err != nil {
		t.Fatalf("core.Start: %v", err)
	}
	t.Cleanup(func() { _ = instance.Close() })

	dialer, err := proxy.SOCKS5("tcp", instance.Addr(), &proxy.Auth{User: "alice", Password: "alice-test-password"}, &net.Dialer{Timeout: proxyRouteTimeout})
	if err != nil {
		t.Fatalf("dialer: %v", err)
	}
	conn, err := dialer.Dial("tcp", echo.Addr().String())
	if err != nil {
		t.Fatalf("dial through netivri: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(proxyRouteTimeout))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	reply := make([]byte, 4)
	if _, err := io.ReadFull(conn, reply); err != nil || string(reply) != "ping" {
		t.Fatalf("echo through the chain: %q, %v", reply, err)
	}

	if got := first.seen(); len(got) != 1 || got[0] != secondAddr {
		t.Errorf("first proxy connected to %v, want the second proxy", got)
	}
	if got := second.seen(); len(got) != 1 || got[0] != echo.Addr().String() {
		t.Errorf("second proxy connected to %v, want the destination", got)
	}
}
