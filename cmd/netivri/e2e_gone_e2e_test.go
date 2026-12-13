//go:build e2e

package main

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/angel"
)

const e2eGoneToken = "gone-note-token-value"

func e2eGoneProc(home string) *upProc {
	return &upProc{cmd: &exec.Cmd{Process: &os.Process{Pid: 4321}}, home: home}
}

// e2eGoneControl serves a control endpoint that answers for pid 4321 to its token.
func e2eGoneControl(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+e2eGoneToken {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"pid":4321}`))
	}))
	t.Cleanup(server.Close)
	return server.Listener.Addr().String()
}

// TestE2EAngelGoneNote checks the facts a failure report gives about an angel
// that `status` no longer sees: its process, its state file and what its control
// endpoint answers. The token must never reach the text.
func TestE2EAngelGoneNote(t *testing.T) {
	t.Run("alive and invisible: state file deleted, control answers", func(t *testing.T) {
		p := e2eGoneProc(t.TempDir())
		p.control, p.token = e2eGoneControl(t), e2eGoneToken
		got := e2eAngelGoneNote(t.Context(), p)
		for _, want := range []string{"process pid 4321 running", "state file absent", "answers for pid 4321"} {
			if !strings.Contains(got, want) {
				t.Errorf("note lacks %q: %s", want, got)
			}
		}
		if strings.Contains(got, e2eGoneToken) {
			t.Errorf("note leaks the control token: %s", got)
		}
	})
	t.Run("state file still there", func(t *testing.T) {
		home := t.TempDir()
		p := e2eGoneProc(home)
		p.control, p.token = e2eGoneControl(t), e2eGoneToken
		if err := angel.WriteState(home, angel.State{PID: 4321, Control: p.control, Token: e2eGoneToken}); err != nil {
			t.Fatalf("write state: %v", err)
		}
		if got := e2eAngelGoneNote(t.Context(), p); !strings.Contains(got, "state file present, names pid 4321") || strings.Contains(got, e2eGoneToken) {
			t.Errorf("note: %s", got)
		}
	})
	t.Run("process exited", func(t *testing.T) {
		p := e2eGoneProc(t.TempDir())
		p.exited, p.exitErr = true, errors.New("exit status 2")
		got := e2eAngelGoneNote(t.Context(), p)
		if !strings.Contains(got, "exited (exit status 2)") || !strings.Contains(got, "control address unknown") {
			t.Errorf("note: %s", got)
		}
	})
	t.Run("nothing listens on the control address", func(t *testing.T) {
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		addr := l.Addr().String()
		if err := l.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		p := e2eGoneProc(t.TempDir())
		p.control, p.token = addr, e2eGoneToken
		got := e2eAngelGoneNote(t.Context(), p)
		if !strings.Contains(got, "control "+addr+" did not answer: ") || strings.Contains(got, e2eGoneToken) || strings.Contains(got, "http://") {
			t.Errorf("note: %s", got)
		}
	})
	t.Run("lookup by home", func(t *testing.T) {
		home := t.TempDir()
		if got := e2eAngelGoneNoteFor(t.Context(), home); got != "angel not started by this test" {
			t.Errorf("unknown home: %s", got)
		}
		p := e2eGoneProc(home)
		upProcsMu.Lock()
		upProcs[home] = p
		upProcsMu.Unlock()
		t.Cleanup(func() {
			upProcsMu.Lock()
			delete(upProcs, home)
			upProcsMu.Unlock()
		})
		if got := e2eAngelGoneNoteFor(t.Context(), home); !strings.Contains(got, "process pid 4321 running") {
			t.Errorf("known home: %s", got)
		}
	})
}
