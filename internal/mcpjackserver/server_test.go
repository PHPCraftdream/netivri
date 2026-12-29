package mcpjackserver

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	jack "github.com/PHPCraftdream/mcp-jack"
	"github.com/PHPCraftdream/mcp-jack/client"
	jackserver "github.com/PHPCraftdream/mcp-jack/server"
	"github.com/PHPCraftdream/mcp-jack/userkey"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
)

// whoHandler is an MCP server with one tool that names the verified caller.
func whoHandler() http.Handler {
	s := server.NewMCPServer("test", "1")
	s.AddTool(mcp.NewTool("who"), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		caller, ok := jackserver.IdentityFromContext(ctx)
		if !ok {
			return mcp.NewToolResultError("nobody"), nil
		}
		return mcp.NewToolResultText("caller:" + caller.Name()), nil
	})
	return server.NewStreamableHTTPServer(s,
		server.WithStateLess(true), server.WithDisableStreaming(true), server.WithDisableLocalhostProtection(true))
}

// memoryTransport answers the requests of a client straight from a handler, so
// a test opens no port.
type memoryTransport struct{ handler http.Handler }

func (m memoryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body io.Reader
	if r.Body != nil {
		body = r.Body
	}
	req := httptest.NewRequest(r.Method, r.URL.RequestURI(), body).WithContext(r.Context())
	req.Host, req.Header, req.ContentLength = r.URL.Host, r.Header.Clone(), r.ContentLength
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	m.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = r
	return resp, nil
}

// identity is a registered user and what its client needs.
type identity struct {
	home       string
	store      *mcpjackauth.Store
	key        ed25519.PrivateKey
	credential *userkey.ImportedCredential
}

// register makes a store with the user "agent" for memoryEndpoint.
func register(t *testing.T) identity {
	t.Helper()
	const endpoint = memoryEndpoint
	home := t.TempDir()
	store := mcpjackauth.Open(home)
	key, err := store.ServerKey()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "agent.credential")
	publicKey, err := store.Issue(endpoint, path)
	if err != nil {
		t.Fatal(err)
	}
	listUsers(t, home, config.MCPJackUser{Name: "agent", PublicKey: publicKey})
	public, _, err := store.Identity()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := userkey.ImportCredential(data, userkey.ExpectedIdentity{
		URL: endpoint, Aud: mcpjackauth.Audience,
		ServerPublicKey: []byte(key[ed25519.SeedSize:]), ServerKID: public.KID,
	})
	if err != nil {
		t.Fatalf("import the credential: %v", err)
	}
	return identity{home: home, store: store, key: key, credential: credential}
}

// listUsers writes users into config.ktav of home.
func listUsers(t *testing.T, home string, users ...config.MCPJackUser) {
	t.Helper()
	cfg, err := config.LoadOrDefault(config.ConfigPath(home))
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetMCPJackSettings(config.MCPJack{Users: users})
	if err := config.Save(config.ConfigPath(home), cfg); err != nil {
		t.Fatal(err)
	}
}

func (i identity) config(loopback bool) Config {
	return Config{
		Bind: "127.0.0.1", Loopback: loopback, Audience: mcpjackauth.Audience,
		Key: i.key, Users: i.store.Registry(), Handler: whoHandler(),
	}
}

// client is the client of the user.
func (i identity) client(t *testing.T, transport http.RoundTripper, encryption client.Encryption) *client.Client {
	t.Helper()
	c, err := client.NewClient(client.Config{
		BaseURL: i.credential.Connection.BaseURL, Aud: i.credential.Connection.Aud,
		Signer: i.credential.Signer, ServerKey: i.credential.Connection.ServerKey,
		HTTP: &http.Client{Transport: transport}, Encryption: encryption,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func deadline(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func who(t *testing.T, c *client.Client) (string, error) {
	t.Helper()
	body, err := c.Call(deadline(t), "tools/call", map[string]any{"name": "who", "arguments": map[string]any{}})
	return string(body), err
}

const memoryEndpoint = "http://127.0.0.1:7895" + Path

// inMemory is a registered user and the handler it calls.
func inMemory(t *testing.T, loopback bool) (identity, memoryTransport) {
	t.Helper()
	user := register(t)
	handler, err := NewHandler(user.config(loopback))
	if err != nil {
		t.Fatal(err)
	}
	return user, memoryTransport{handler}
}

func TestRegisteredUserIsNamedToTheHandler(t *testing.T) {
	user, transport := inMemory(t, true)
	// A client that only takes encryption up when it is offered gets it too.
	for _, mode := range []client.Encryption{"required", "optional"} {
		body, err := who(t, user.client(t, transport, mode))
		if err != nil || !strings.Contains(body, "caller:agent") {
			t.Fatalf("%s: body = %s, err = %v", mode, body, err)
		}
	}
}

func TestRemovedUserIsRefused(t *testing.T) {
	user, transport := inMemory(t, true)
	c := user.client(t, transport, "required")
	if body, err := who(t, c); err != nil {
		t.Fatalf("before the removal: %s %v", body, err)
	}
	listUsers(t, user.home)
	if body, err := who(t, c); err == nil {
		t.Fatalf("a removed user got %s", body)
	}
}

func TestUnregisteredKeyIsRefused(t *testing.T) {
	user, transport := inMemory(t, true)
	// The right server key is pinned, so an accepted request would verify.
	stranger := register(t)
	stranger.credential.Connection = user.credential.Connection
	if body, err := who(t, stranger.client(t, transport, "required")); err == nil {
		t.Fatalf("an unknown key got %s", body)
	}
}

// Encryption is forced, on the loopback address as on any other.
func TestPlainRequestsAreRefused(t *testing.T) {
	for _, loopback := range []bool{true, false} {
		user, transport := inMemory(t, loopback)
		// The client hands the refusal of the server over as the answer.
		for _, mode := range []client.Encryption{"", "off"} {
			body, err := who(t, user.client(t, transport, mode))
			if strings.Contains(body, "caller:") || err == nil && !strings.Contains(body, "encryption_required") {
				t.Fatalf("loopback %v, mode %q: a plain request got %s (%v)", loopback, mode, body, err)
			}
		}
		body, err := who(t, user.client(t, transport, "required"))
		if err != nil || !strings.Contains(body, "caller:agent") {
			t.Fatalf("loopback %v encrypted: body = %s, err = %v", loopback, body, err)
		}
	}
}

func TestWhoAmIIsTheOnlyJackTool(t *testing.T) {
	user, transport := inMemory(t, true)
	c := user.client(t, transport, "required")
	me, err := c.WhoAmI(deadline(t))
	if err != nil {
		t.Fatalf("whoami: %v", err)
	}
	if me.Name != "agent" {
		t.Errorf("whoami = %+v", me)
	}
	if list, err := c.AdminUserList(deadline(t)); err == nil {
		t.Errorf("a user list over the network: %+v", list)
	}
	// Even a caller mcp-jack would let through gets no other jack.* tool.
	policy := whoAmIOnly{}
	for _, tool := range []string{jackserver.ToolEnroll, jackserver.ToolRotateKey, jackserver.ToolAdminUserList, jackserver.ToolAdminUserCreate} {
		if _, denied := policy.Call(&jackserver.NativeCall{Tool: tool}); denied == nil || denied.HTTPStatus != http.StatusForbidden {
			t.Errorf("%s: %+v", tool, denied)
		}
	}
}

func TestNewHandlerRefusesAnUnusableConfiguration(t *testing.T) {
	user := register(t)
	noAudience := user.config(true)
	noAudience.Audience = ""
	noKey := user.config(true)
	noKey.Key = nil
	noHandler := user.config(true)
	noHandler.Handler = nil
	for name, cfg := range map[string]Config{"audience": noAudience, "key": noKey, "handler": noHandler} {
		if _, err := NewHandler(cfg); err == nil {
			t.Errorf("without %s: accepted", name)
		}
		if _, err := Start(cfg); err == nil {
			t.Errorf("without %s: started", name)
		}
	}
}

func serve(handler http.Handler, target, host, origin, remote string) int {
	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	req.Header.Set("Content-Type", "application/json")
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if remote != "" {
		req.RemoteAddr = remote
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code
}

func TestUnsignedAndBrowserRequestsAreRefused(t *testing.T) {
	_, transport := inMemory(t, true)
	handler := transport.handler
	if code := serve(handler, Path, "127.0.0.1:7895", "", ""); code < 400 || code >= 500 {
		t.Errorf("unsigned request: %d", code)
	}
	if code := serve(handler, Path, "evil.example", "", ""); code != http.StatusForbidden {
		t.Errorf("foreign Host: %d", code)
	}
	if code := serve(handler, Path, "127.0.0.1:7895", "http://evil.example", ""); code != http.StatusForbidden {
		t.Errorf("foreign Origin: %d", code)
	}
	if code := serve(handler, "/mcp", "127.0.0.1:7895", "", ""); code != http.StatusNotFound {
		t.Errorf("the plain MCP path: %d", code)
	}
}

func TestHostGuard(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for _, c := range []struct {
		bind, host, origin string
		loopback           bool
		want               int
	}{
		{"127.0.0.1", "127.0.0.1:7895", "", true, 200},
		{"127.0.0.1", "localhost:7895", "", true, 200},
		{"127.0.0.1", "[::1]:7895", "", true, 200},
		{"127.0.0.1", "localhost.", "", true, 200},
		{"127.0.0.1", "192.0.2.10", "", true, 403},
		{"127.0.0.1", "example.org", "", true, 403},
		{"127.0.0.1", "", "", true, 403},
		{"127.0.0.1", "localhost", "http://localhost:3000", true, 200},
		{"127.0.0.1", "localhost", "null", true, 403},
		{"127.0.0.1", "localhost", "://bad", true, 403},
		{"0.0.0.0", "192.0.2.10:7895", "", false, 200},
		{"0.0.0.0", "example.org", "", false, 200},
		{"127.0.0.1", strings.Repeat("a", 56) + ".onion", "", true, 200},
		{"127.0.0.1", "short.onion", "", true, 403},
		{"127.0.0.1", strings.Repeat("a", 56) + ".onion.example.org", "", true, 403},
		{"0.0.0.0", "0.0.0.0", "http://0.0.0.0", false, 403},
		{"192.0.2.10", "192.0.2.10:7895", "http://192.0.2.10", false, 200},
	} {
		req := httptest.NewRequest(http.MethodPost, Path, nil)
		req.Host = c.host
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		rec := httptest.NewRecorder()
		hostGuard(c.bind, c.loopback, ok).ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("bind %s host %q origin %q: %d, want %d", c.bind, c.host, c.origin, rec.Code, c.want)
		}
	}
}

func TestHostnameAndPeerSource(t *testing.T) {
	for in, want := range map[string]string{
		"a.example:80": "a.example", "a.example.": "a.example", "[::1]:80": "::1", "[::1]": "::1", "127.0.0.1": "127.0.0.1",
	} {
		if got := hostname(in); got != want {
			t.Errorf("hostname(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"192.0.2.10:5000":        "192.0.2.10",
		"[::ffff:192.0.2.10]:1":  "192.0.2.10",
		"[2001:db8:1:2:3::4]:80": "2001:db8:1:2::/64",
		"[fe80::1%eth0]:80":      "fe80::/64",
		"pipe":                   "pipe",
	} {
		if got := peerSource(in); got != want {
			t.Errorf("peerSource(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAdmissionLimitsTheRate(t *testing.T) {
	handler := admission(jackserver.NewNonceStore(), false, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	refused := 0
	for range 4 * ratePerSecond {
		if serve(handler, Path, "", "", "") == http.StatusServiceUnavailable {
			refused++
		}
	}
	if refused == 0 {
		t.Fatal("no request was refused")
	}
}

// held runs count requests from remote that stay inside the handler until the
// returned release is called.
func held(t *testing.T, handler http.Handler, entered <-chan struct{}, gate chan struct{}, count int, remote string) (release func()) {
	t.Helper()
	var wg sync.WaitGroup
	for range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			serve(handler, Path, "", "", remote)
		}()
		select {
		case <-entered:
		case <-time.After(30 * time.Second):
			t.Fatal("a request did not get in")
		}
	}
	return func() { close(gate); wg.Wait() }
}

func blocking() (handler http.Handler, entered chan struct{}, gate chan struct{}) {
	entered, gate = make(chan struct{}, 128), make(chan struct{})
	return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		entered <- struct{}{}
		<-gate
	}), entered, gate
}

func TestAdmissionLimitsRequestsInFlight(t *testing.T) {
	next, entered, gate := blocking()
	handler := admission(jackserver.NewNonceStore(), false, next)
	release := held(t, handler, entered, gate, maxConcurrent, "")
	defer release()
	if code := serve(handler, Path, "", "", ""); code != http.StatusServiceUnavailable {
		t.Fatalf("one more: %d", code)
	}
}

func TestAdmissionSharesBetweenAddresses(t *testing.T) {
	next, entered, gate := blocking()
	handler := admission(jackserver.NewNonceStore(), true, next)
	release := held(t, handler, entered, gate, sourceConcurrent, "192.0.2.1:1000")
	if code := serve(handler, Path, "", "", "192.0.2.1:1001"); code != http.StatusServiceUnavailable {
		t.Errorf("the same address: %d", code)
	}
	done := make(chan int, 1)
	go func() { done <- serve(handler, Path, "", "", "192.0.2.2:1000") }()
	select {
	case <-entered:
	case code := <-done:
		t.Errorf("another address was refused: %d", code)
	}
	release()
}

func TestAdmissionRefusesWhenTheNoncesAreFull(t *testing.T) {
	nonces := jackserver.NewNonceStore()
	until := time.Now().Add(time.Hour).Unix()
	for i := range maxNonces {
		nonces.CheckAndRecord("kid", jack.EncodeBase64URL([]byte{byte(i), byte(i >> 8)}), time.Now().Unix(), until)
	}
	handler := admission(nonces, false, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	if code := serve(handler, Path, "", "", ""); code != http.StatusServiceUnavailable {
		t.Fatalf("full store: %d", code)
	}
}

type fakeConn struct {
	net.Conn
	remote net.Addr
	closed *int
}

func (c fakeConn) RemoteAddr() net.Addr { return c.remote }
func (c fakeConn) Close() error         { *c.closed++; return nil }

type fakeListener struct {
	net.Listener
	queue []net.Conn
}

func (l *fakeListener) Accept() (net.Conn, error) {
	if len(l.queue) == 0 {
		return nil, net.ErrClosed
	}
	next := l.queue[0]
	l.queue = l.queue[1:]
	return next, nil
}

func conns(count int, ip string, closed *int) []net.Conn {
	out := make([]net.Conn, count)
	for i := range out {
		out[i] = fakeConn{remote: &net.TCPAddr{IP: net.ParseIP(ip), Port: 1000 + i}, closed: closed}
	}
	return out
}

func TestBoundedListenerClosesWhatIsOverTheLimits(t *testing.T) {
	var closed int
	inner := &fakeListener{queue: append(conns(sourceConnections+1, "192.0.2.1", &closed), conns(1, "192.0.2.2", &closed)...)}
	l := newBoundedListener(inner)
	open := make([]net.Conn, 0, sourceConnections+1)
	for range sourceConnections + 1 {
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
	}
	// The one over the share of the first address was closed, the other
	// address got in.
	if closed != 1 || open[len(open)-1].RemoteAddr().String() != "192.0.2.2:1000" {
		t.Fatalf("closed %d, last %s", closed, open[len(open)-1].RemoteAddr())
	}
	if _, err := l.Accept(); err == nil {
		t.Fatal("the error of the listener is lost")
	}
	for _, c := range open {
		_ = c.Close()
		_ = c.Close() // a second close gives nothing back twice
	}
	if l.total != 0 || len(l.held) != 0 {
		t.Fatalf("still held: %d %v", l.total, l.held)
	}
}

func TestBoundedListenerLimitsTheTotal(t *testing.T) {
	l := newBoundedListener(&fakeListener{})
	for i := range maxConnections {
		if !l.take(net.IPv4(192, 0, byte(i/sourceConnections), 1).String()) {
			t.Fatalf("connection %d refused", i)
		}
	}
	if l.take("192.0.3.1") {
		t.Fatal("one more was taken")
	}
}

// `jack bridge` takes an answer only as one line, with the client that relays
// it: the legacy handshake of a stdio MCP client included.
func TestAnswersAreOneLine(t *testing.T) {
	user, transport := inMemory(t, true)
	c := user.client(t, transport, "required")
	for method, params := range map[string]map[string]any{
		"initialize": {"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}},
		"tools/list": {},
		"tools/call": {"name": "who", "arguments": map[string]any{}},
	} {
		body, err := c.Call(deadline(t), method, params)
		if err != nil || len(body) == 0 || bytes.ContainsAny(body, "\r\n") {
			t.Errorf("%s: %q %v", method, body, err)
		}
	}
}

func TestSingleLine(t *testing.T) {
	handler := singleLine(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "9")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("{\"a\":1}\r\n"))
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, Path, nil))
	if rec.Code != http.StatusAccepted || rec.Body.String() != `{"a":1}` || rec.Header().Get("Content-Length") != "" || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if singleLine(nil) != nil {
		t.Fatal("no handler became one")
	}
}
