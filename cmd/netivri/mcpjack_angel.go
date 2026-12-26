package main

import (
	"sync"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
	"github.com/PHPCraftdream/netivri/internal/mcpjackserver"
)

// mcpJackListener is a running server as the service uses it.
type mcpJackListener interface {
	Addr() string
	Close() error
}

// mcpJackListen starts a server; unit tests replace it to open no port.
var mcpJackListen = func(cfg mcpjackserver.Config) (mcpJackListener, error) {
	srv, err := mcpjackserver.Start(cfg)
	if err != nil {
		return nil, err
	}
	return srv, nil
}

// mcpJackService keeps the mcp-jack server of the angel as the settings say: off,
// or on one address with one access level.
type mcpJackService struct {
	home string
	// proxy is what the tools do to this angel.
	proxy       mcpJackProxy
	logf, warnf logFunc

	// changing serialises apply and close. It is held while a server stops,
	// which waits for the requests in flight, so info must not need it: one of
	// those requests may be asking for the status.
	changing sync.Mutex
	closed   bool

	mu       sync.Mutex // guards the fields below
	settings config.MCPJack
	srv      mcpJackListener
	failure  string
}

// apply starts, stops or restarts the server after the configuration was read.
// A server that could not start is tried again with the next configuration.
func (m *mcpJackService) apply(cfg *config.Config) {
	m.changing.Lock()
	defer m.changing.Unlock()
	settings := cfg.MCPJackSettings()
	m.mu.Lock()
	// The users are read from the file for every request: only what the server
	// listens on and allows restarts it.
	same := settings.Port == m.settings.Port && settings.Bind == m.settings.Bind &&
		settings.Access == m.settings.Access && (m.srv != nil || !settings.Enabled())
	m.mu.Unlock()
	if m.closed || same {
		return
	}
	m.stop()
	var srv mcpJackListener
	var failure string
	if settings.Enabled() {
		var err error
		if srv, err = m.start(settings); err != nil {
			failure = err.Error()
			m.warnf("the mcp-jack server did not start: %v", err)
		}
	}
	m.mu.Lock()
	m.settings, m.srv, m.failure = settings, srv, failure
	m.mu.Unlock()
}

func (m *mcpJackService) start(settings config.MCPJack) (mcpJackListener, error) {
	store := mcpjackauth.Open(m.home)
	key, err := store.ServerKey()
	if err != nil {
		return nil, err
	}
	srv, err := mcpJackListen(mcpjackserver.Config{
		Bind:     settings.EffectiveBind(),
		Port:     settings.Port,
		Loopback: settings.Loopback(),
		Audience: mcpjackauth.Audience,
		Key:      key,
		Users:    store.Registry(),
		Handler:  newMCPJackHandler(m.home, settings.EffectiveAccess(), m.logf, m.proxy),
	})
	if err != nil {
		return nil, err
	}
	m.logf("mcp-jack server on %s access=%s", srv.Addr(), settings.EffectiveAccess())
	return srv, nil
}

// stop closes the running server; the caller holds changing.
func (m *mcpJackService) stop() {
	m.mu.Lock()
	srv := m.srv
	m.srv = nil
	m.mu.Unlock()
	if srv == nil {
		return
	}
	_ = srv.Close()
	m.logf("mcp-jack server stopped")
}

func (m *mcpJackService) close() {
	m.changing.Lock()
	defer m.changing.Unlock()
	m.closed = true
	m.stop()
}

// info is the mcp-jack server in the angel status, nil while it is off.
func (m *mcpJackService) info() *angel.MCPJackInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.settings.Enabled() {
		return nil
	}
	info := &angel.MCPJackInfo{Access: m.settings.EffectiveAccess(), Error: m.failure}
	if m.srv != nil {
		info.Listen = m.srv.Addr()
	}
	return info
}
