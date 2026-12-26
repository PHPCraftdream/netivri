package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PHPCraftdream/mcp-jack/userkey"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/tui"
)

// openMCPJack selects the mcp-jack entry of the Service screen.
func openMCPJack(f *serviceFixture) {
	f.s.selected = "mcp-jack"
	f.s.refresh()
}

func answerPrompt(f *serviceFixture, value string) {
	f.t.Helper()
	if f.s.prompt == nil {
		f.t.Fatalf("no open prompt for %q", value)
	}
	screen, cmd := f.s.Update(tui.PromptResultMsg{Value: value})
	f.s = mustAs[*serviceScreen](f.t, screen)
	f.drain(cmd)
}

func mcpJackUserNames(t *testing.T, home string) string {
	t.Helper()
	users, err := McpJackUserList(home)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(users))
	for i, u := range users {
		out[i] = u.Name
	}
	return strings.Join(out, ",")
}

func TestServiceMCPJackOffSaysHowToTurnItOn(t *testing.T) {
	f := newServiceFixture(t, false)
	if got := f.s.list.Rows[3].Cells[1]; got != "off" {
		t.Fatalf("mcp-jack row = %q", got)
	}
	openMCPJack(f)
	c := f.s.workspace.Card
	if len(c.Info) == 0 || !strings.Contains(c.Info[0], "Settings") {
		t.Fatalf("info = %v", c.Info)
	}
	if l, _ := cardLine(c, "mcp-jack-remove"); !l.Disabled {
		t.Fatal("Remove must be disabled without users")
	}
}

func TestServiceMCPJackAddImportRemove(t *testing.T) {
	f := newServiceFixture(t, false)
	home := f.s.home
	cfg := config.Default()
	cfg.SetMCPJackSettings(config.MCPJack{Port: 7895, Access: config.MCPJackOperate})
	if err := config.Save(config.ConfigPath(home), cfg); err != nil {
		t.Fatal(err)
	}
	f.drain(f.s.probeCmd())
	openMCPJack(f)
	if l, _ := cardLine(f.s.workspace.Card, "mcp-jack-url"); l.Value != "http://127.0.0.1:7895/mcp-jack" {
		t.Fatalf("url = %q", l.Value)
	}
	if got := f.s.mcpJackState(); got != "not serving" {
		t.Fatalf("state = %q", got)
	}

	// Add: name, file, address.
	credential := filepath.Join(t.TempDir(), "agent.credential")
	f.key("u")
	answerPrompt(f, "agent")
	answerPrompt(f, credential)
	answerPrompt(f, "http://127.0.0.1:7895/mcp-jack")
	if _, err := os.Stat(credential); err != nil {
		t.Fatalf("no credential: %v (toasts %v)", err, f.toasts)
	}
	if got := mcpJackUserNames(t, home); got != "agent" {
		t.Fatalf("users = %q", got)
	}

	// Import a key the client made.
	client, err := userkey.GenerateClientKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := userkey.ExportPublicEnvelope(client)
	if err != nil {
		t.Fatal(err)
	}
	publicFile := filepath.Join(t.TempDir(), "laptop.public.json")
	if err := os.WriteFile(publicFile, public, 0o600); err != nil {
		t.Fatal(err)
	}
	f.key("i")
	answerPrompt(f, "laptop")
	answerPrompt(f, publicFile)
	answerPrompt(f, "")
	if got := mcpJackUserNames(t, home); got != "agent,laptop" {
		t.Fatalf("users = %q (toasts %v)", got, f.toasts)
	}

	// Remove asks which one and then confirms.
	f.key("d")
	answerPrompt(f, "agent")
	if f.s.confirm == nil {
		t.Fatal("no confirmation")
	}
	screen, cmd := f.s.Update(tui.ConfirmResultMsg{Confirmed: true})
	f.s = mustAs[*serviceScreen](t, screen)
	f.drain(cmd)
	if got := mcpJackUserNames(t, home); got != "laptop" {
		t.Fatalf("users = %q", got)
	}
}

func TestServiceMCPJackCancelChangesNothing(t *testing.T) {
	f := newServiceFixture(t, false)
	openMCPJack(f)
	f.key("u")
	screen, cmd := f.s.Update(tui.PromptResultMsg{Canceled: true})
	f.s = mustAs[*serviceScreen](t, screen)
	f.drain(cmd)
	if f.s.dialog != nil || f.s.CapturingInput() {
		t.Fatal("the dialog stayed open")
	}
	if got := mcpJackUserNames(t, f.s.home); got != "" {
		t.Fatalf("users = %q", got)
	}
}

// turnOnMCPJack sets the port in the home of the fixture and reads it again.
func turnOnMCPJack(f *serviceFixture) {
	f.t.Helper()
	if _, err := ConfigSet(f.s.home, "mcp-jack.port", "7895"); err != nil {
		f.t.Fatal(err)
	}
	f.drain(f.s.probeCmd())
	openMCPJack(f)
}

func lastToast(f *serviceFixture) string {
	if len(f.toasts) == 0 {
		return ""
	}
	return f.toasts[len(f.toasts)-1]
}

func TestServiceMCPJackShowsWhatTheAngelReports(t *testing.T) {
	f := newServiceFixture(t, true)
	turnOnMCPJack(f)
	for _, c := range []struct {
		info  *angel.MCPJackInfo
		state string
		text  string
	}{
		{&angel.MCPJackInfo{Listen: "127.0.0.1:7895", Access: "read"}, "serving", "users"},
		{&angel.MCPJackInfo{Access: "read", Error: "the port is taken"}, "error", "the port is taken"},
		{nil, "not serving", "users"},
	} {
		f.s.probe = func(string) (angel.Status, error) { return angel.Status{MCPJack: c.info}, nil }
		f.drain(f.s.probeCmd())
		card := f.s.workspace.Card
		if got := f.s.mcpJackState(); got != c.state {
			t.Errorf("%+v: state %q, want %q", c.info, got, c.state)
		}
		if len(card.Info) == 0 || !strings.Contains(card.Info[0], c.text) {
			t.Errorf("%+v: info %v", c.info, card.Info)
		}
	}
	// Until the first answer the state is unknown.
	fresh := mustAs[*serviceScreen](t, newServiceScreen(t.TempDir(), tui.Env{}))
	if got := fresh.mcpJackState(); got != "…" {
		t.Errorf("before the probe: %q", got)
	}
}

func TestServiceMCPJackShowsAReadError(t *testing.T) {
	f := newServiceFixture(t, false)
	if _, err := McpJackUserAdd(f.s.home, "agent", filepath.Join(t.TempDir(), "a.credential"), "http://127.0.0.1:1/mcp-jack"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.s.home, "mcp-jack", "users.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.drain(f.s.probeCmd())
	openMCPJack(f)
	if got := f.s.mcpJackState(); got != "error" {
		t.Fatalf("state = %q", got)
	}
	if c := f.s.workspace.Card; len(c.Info) == 0 || c.Info[0] == "" {
		t.Fatalf("info = %v", c.Info)
	}
}

func TestServiceMCPJackFailuresAreReported(t *testing.T) {
	f := newServiceFixture(t, false)
	turnOnMCPJack(f)
	existing := filepath.Join(t.TempDir(), "there")
	if err := os.WriteFile(existing, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.key("u")
	answerPrompt(f, "agent")
	answerPrompt(f, existing)
	answerPrompt(f, "")
	if got := lastToast(f); !strings.Contains(got, "already exists") {
		t.Errorf("add over a file: %q", got)
	}
	f.key("i")
	answerPrompt(f, "laptop")
	answerPrompt(f, filepath.Join(t.TempDir(), "none"))
	answerPrompt(f, "")
	if got := lastToast(f); !strings.Contains(got, "public key file") {
		t.Errorf("import of a missing file: %q", got)
	}
	// Nothing to remove: a word about it and no dialog.
	f.key("d")
	if f.s.dialog != nil || !strings.Contains(lastToast(f), "no user") {
		t.Errorf("remove without users: dialog %v, %q", f.s.dialog != nil, lastToast(f))
	}
	if got := mcpJackUserNames(t, f.s.home); got != "" {
		t.Errorf("users = %q", got)
	}
}

func TestServiceMCPJackRemoveCanBeCancelled(t *testing.T) {
	f := newServiceFixture(t, false)
	turnOnMCPJack(f)
	if _, err := McpJackUserAdd(f.s.home, "agent", filepath.Join(t.TempDir(), "a.credential"), ""); err != nil {
		t.Fatal(err)
	}
	f.drain(f.s.probeCmd())
	f.key("d")
	answerPrompt(f, "agent")
	screen, cmd := f.s.Update(tui.ConfirmResultMsg{Canceled: true})
	f.s = mustAs[*serviceScreen](t, screen)
	f.drain(cmd)
	if f.s.dialog != nil || mcpJackUserNames(t, f.s.home) != "agent" {
		t.Fatalf("a cancelled removal: users %q", mcpJackUserNames(t, f.s.home))
	}
}

func TestServiceMCPJackKeysAndDialogs(t *testing.T) {
	f := newServiceFixture(t, false)
	// The keys of the entry do nothing on another one.
	for _, k := range []string{"u", "i", "d"} {
		f.key(k)
		if f.s.dialog != nil {
			t.Fatalf("%s opened a dialog on the angel entry", k)
		}
	}
	turnOnMCPJack(f)
	// Enter on the action lines asks the first question of each.
	for _, id := range []string{"mcp-jack-add", "mcp-jack-import"} {
		card := f.s.workspace.Card
		for i, l := range card.Lines {
			if l.ID == id {
				card.Selected = i
			}
		}
		screen, cmd := f.s.activateCard()
		f.s = mustAs[*serviceScreen](t, screen)
		f.drain(cmd)
		if f.s.prompt == nil {
			t.Fatalf("%s: no prompt", id)
		}
		screen, _ = f.s.Update(tui.ThemeMsg{Theme: tui.NewTheme()})
		f.s = mustAs[*serviceScreen](t, screen)
		for _, size := range [][2]int{{60, 16}, {100, 30}} {
			if f.s.View(size[0], size[1]) == "" {
				t.Fatalf("%s: nothing drawn", id)
			}
		}
		f.s.mcpJackCloseFlow()
	}
	card := f.s.workspace.Card
	for i, l := range card.Lines {
		if l.ID == "mcp-jack-remove" {
			card.Selected = i
		}
	}
	screen, cmd := f.s.activateCard()
	f.s = mustAs[*serviceScreen](t, screen)
	f.drain(cmd)
	if !strings.Contains(lastToast(f), "no user") {
		t.Errorf("remove line without users: %q", lastToast(f))
	}
	// An answer nobody asked for changes nothing.
	screen, cmd = f.s.Update(tui.PromptResultMsg{Value: "x"})
	f.s = mustAs[*serviceScreen](t, screen)
	if cmd != nil || f.s.dialog != nil {
		t.Error("a stray answer did something")
	}
	f.s.flow = mcpJackFlow{step: "unknown"}
	if f.s.mcpJackAnswer(tui.PromptResultMsg{Value: "x"}) != nil || f.s.flow.step != "" {
		t.Error("an unknown step is not closed")
	}
}
