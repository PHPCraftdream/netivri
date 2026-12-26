// Package mcpjackserver serves an MCP handler behind mcp-jack: only requests signed
// by a registered key reach it and every answer is signed. It knows nothing of
// netivri's tools (docs/design/mcp-jack.md).
package mcpjackserver

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	jack "github.com/PHPCraftdream/mcp-jack"
	jackserver "github.com/PHPCraftdream/mcp-jack/server"
)

// Path is where the server answers.
const Path = "/mcp-jack"

// Bounds for work done before a caller is authenticated.
const (
	maxConcurrent  = 32
	ratePerSecond  = 64
	maxNonces      = 4096
	maxBody        = 1 << 20
	maxSessions    = 64 // encrypted sessions per user; every client command opens one
	maxConnections = 128

	// The share of one address when other machines can connect.
	sourceConcurrent  = maxConcurrent / 2
	sourceRate        = ratePerSecond / 2
	sourceConnections = maxConnections / 2
)

// Config is one mcp-jack server.
type Config struct {
	// Bind and Port are where it listens.
	Bind string
	Port int
	// Loopback reports that only this machine can connect. Otherwise every
	// request must be encrypted.
	Loopback bool
	Audience string
	Key      ed25519.PrivateKey
	Users    jackserver.AdmissionStateStore
	// Handler answers the verified MCP requests with a whole JSON body.
	Handler http.Handler
}

// Server is a running mcp-jack server.
type Server struct {
	srv  *http.Server
	addr net.Addr
}

// NewHandler is the server without its listener: mcp-jack behind the limits
// and the Host and Origin checks, in front of cfg.Handler. Port is not used.
func NewHandler(cfg Config) (http.Handler, error) {
	nonces := jackserver.NewNonceStore()
	verifier, err := jackserver.NewVerifier(jackserver.Config{
		Aud:    cfg.Audience,
		State:  cfg.Users,
		Nonces: nonces,
		Native: whoAmIOnly{jackserver.NewNativeTools(jackserver.NativeOptions{})},
	})
	if err != nil {
		return nil, fmt.Errorf("mcp-jack verifier: %w", err)
	}
	encryption := jackserver.EncryptionOptional
	if !cfg.Loopback {
		encryption = jackserver.EncryptionRequired
	}
	signed, err := jackserver.NewHandler(jackserver.HandlerConfig{
		Verifier:         verifier,
		ServerKey:        cfg.Key,
		Profile:          jackserver.ProfileBoth,
		MaxBodyBytes:     maxBody,
		MaxResponseBytes: maxBody,
		Encryption:       encryption,
		Sessions:         jackserver.SessionLimits{PerKey: maxSessions},
	}, cfg.Handler)
	if err != nil {
		return nil, fmt.Errorf("mcp-jack handler: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle(Path, admission(nonces, !cfg.Loopback, signed))
	return hostGuard(cfg.Bind, cfg.Loopback, mux), nil
}

// Start listens and serves until Close.
func Start(cfg Config) (*Server, error) {
	handler, err := NewHandler(cfg)
	if err != nil {
		return nil, err
	}
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", net.JoinHostPort(cfg.Bind, strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, err
	}
	s := &Server{addr: listener.Addr(), srv: &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}}
	if !cfg.Loopback {
		listener = newBoundedListener(listener)
	}
	go func() { _ = s.srv.Serve(listener) }()
	return s, nil
}

// Addr is the address the server listens on.
func (s *Server) Addr() string { return s.addr.String() }

// Close stops the server: it waits a little for requests in flight and then
// cuts them.
func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := s.srv.Shutdown(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		return s.srv.Close()
	}
	return err
}

// whoAmIOnly serves jack.whoami and no other jack.* tool: users are managed by
// the commands on this machine only.
type whoAmIOnly struct{ native jackserver.NativeTools }

func (p whoAmIOnly) Call(call *jackserver.NativeCall) (jackserver.NativeResult, *jack.Error) {
	if call.Tool != jackserver.ToolWhoAmI {
		return jackserver.NativeResult{}, &jack.Error{HTTPStatus: http.StatusForbidden, Code: jack.CodeOperationDenied, Message: "operation is not enabled"}
	}
	return p.native.Call(call)
}
