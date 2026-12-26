package main

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/PHPCraftdream/netivri/internal/angel"
	"github.com/PHPCraftdream/netivri/internal/config"
	"github.com/PHPCraftdream/netivri/internal/mcpjackauth"
	"github.com/PHPCraftdream/netivri/internal/tui"
)

// The mcp-jack entry of the Service screen: the mcp-jack server and its users, i.e.
// what `netivri mcp-jack` does, through the same operations. The server itself is
// set up on the Settings screen.

// mcpJackView is what the screen shows of the mcp-jack server.
type mcpJackView struct {
	status McpJackStatusResult
	users  []mcpjackauth.User
	err    error
}

type serviceMCPJackDoneMsg struct {
	text string
	err  error
}

// mcpJackFlow is a question chain: add, import or remove a user.
type mcpJackFlow struct {
	step               string
	name, file, target string
}

func readMCPJackView(home string, st angel.Status, running bool) mcpJackView {
	status, err := mcpJackStatusOf(home, st, running)
	if err != nil {
		return mcpJackView{err: err}
	}
	users, err := McpJackUserList(home)
	return mcpJackView{status: status, users: users, err: err}
}

func (s *serviceScreen) mcpJackState() string {
	switch {
	case !s.probed:
		return "…"
	case s.mcpJack.err != nil || s.mcpJack.status.Error != "":
		return "error"
	case !s.mcpJack.status.Enabled:
		return "off"
	case s.mcpJack.status.Listen != "":
		return "serving"
	}
	return "not serving"
}

func (s *serviceScreen) mcpJackCard() *tui.Card {
	st := s.mcpJack.status
	url, access, key := "—", "—", "—"
	if st.URL != "" {
		url = st.URL
	}
	if st.Access != "" {
		access = st.Access
	}
	if st.ServerPublicKey != "" {
		key = st.ServerPublicKey
	}
	lines := make([]tui.CardLine, 0, 7+len(s.mcpJack.users))
	lines = append(lines, []tui.CardLine{
		{ID: "mcp-jack-state", Label: "State", Value: s.mcpJackState(), Kind: tui.CardReadOnly},
		{ID: "mcp-jack-url", Label: "URL", Value: url, Kind: tui.CardReadOnly},
		{ID: "mcp-jack-access", Label: "Access", Value: access, Kind: tui.CardReadOnly},
		{ID: "mcp-jack-key", Label: "Server key", Value: key, Kind: tui.CardReadOnly},
		{ID: "mcp-jack-add", Label: "Add user...", Hotkey: "u", Kind: tui.CardAction, Action: true},
		{ID: "mcp-jack-import", Label: "Import key...", Hotkey: "i", Kind: tui.CardAction, Action: true},
		{ID: "mcp-jack-remove", Label: "Remove user...", Hotkey: "d", Kind: tui.CardAction, Action: true, Disabled: len(s.mcpJack.users) == 0},
	}...)
	for i, u := range s.mcpJack.users {
		lines = append(lines, tui.CardLine{ID: "mcp-jack-user-" + strconv.Itoa(i), Label: u.Name, Value: u.KID, Kind: tui.CardReadOnly})
	}
	c := tui.NewCard("mcp-jack", lines)
	switch {
	case s.busy != "":
		c.Info = []string{s.busy + "…"}
	case s.mcpJack.err != nil:
		c.Info = []string{serviceErrorText(s.mcpJack.err)}
	case st.Error != "":
		c.Info = []string{st.Error}
	case !st.Enabled:
		c.Info = []string{"Off. Set the mcp-jack port on the Settings screen."}
	default:
		c.Info = []string{fmt.Sprintf("%d users; their clients set encryption %s.", len(s.mcpJack.users), st.Encryption)}
	}
	return c
}

// mcpJackAsk opens the prompt of one step of the current chain.
func (s *serviceScreen) mcpJackAsk(step, label, hint, value string) tea.Cmd {
	s.flow.step = step
	s.prompt = tui.NewPrompt(tui.TextPrompt, "Service · mcp-jack", label, hint, value)
	s.prompt.SetTheme(s.theme)
	s.dialog = s.prompt
	return nil
}

func (s *serviceScreen) mcpJackStartAdd() tea.Cmd {
	s.flow = mcpJackFlow{}
	return s.mcpJackAsk("add-name", "Name", "a name for the new user", "")
}

func (s *serviceScreen) mcpJackStartImport() tea.Cmd {
	s.flow = mcpJackFlow{}
	return s.mcpJackAsk("import-name", "Name", "a name for the owner of the key", "")
}

func (s *serviceScreen) mcpJackStartRemove() tea.Cmd {
	if len(s.mcpJack.users) == 0 {
		return s.toast("There is no user to remove")
	}
	s.flow = mcpJackFlow{step: "remove-name"}
	s.prompt = tui.NewPrompt(tui.ChoicePrompt, "Service · mcp-jack", "User", "whose access to remove", s.mcpJack.users[0].Name)
	for _, u := range s.mcpJack.users {
		s.prompt.Options = append(s.prompt.Options, tui.PromptOption{Label: u.Name, Value: u.Name})
	}
	s.prompt.SetTheme(s.theme)
	s.dialog = s.prompt
	return nil
}

func (s *serviceScreen) mcpJackCloseFlow() {
	s.dialog, s.prompt, s.flow = nil, nil, mcpJackFlow{}
}

// mcpJackAnswer takes the answer of the open prompt and asks the next question or
// runs the operation.
func (s *serviceScreen) mcpJackAnswer(x tui.PromptResultMsg) tea.Cmd {
	if x.Canceled {
		s.mcpJackCloseFlow()
		return nil
	}
	value := strings.TrimSpace(x.Value)
	urlHint := "the address the client connects to; another machine needs http://{ADDRESS}:{PORT}/mcp-jack"
	switch s.flow.step {
	case "add-name":
		s.flow.name = value
		return s.mcpJackAsk("add-file", "File", "where to write the credential with the private key", value+".credential")
	case "add-file":
		s.flow.file = value
		return s.mcpJackAsk("add-url", "URL", urlHint, s.mcpJack.status.URL)
	case "add-url":
		s.flow.target = value
		flow := s.flow
		s.mcpJackCloseFlow()
		return s.mcpJackRunFlow("Adding the user", func() (string, error) {
			result, err := s.mcpJackAdd(s.home, flow.name, flow.file, flow.target)
			return "Credential written to " + result.Credential + "; hand it over and delete it", err
		})
	case "import-name":
		s.flow.name = value
		return s.mcpJackAsk("import-file", "Public key", "the public key, or the public file the client made", "")
	case "import-file":
		s.flow.file = value
		return s.mcpJackAsk("import-url", "URL", urlHint, s.mcpJack.status.URL)
	case "import-url":
		s.flow.target = value
		flow := s.flow
		s.mcpJackCloseFlow()
		file, key := flow.file, ""
		if _, err := (config.MCPJackUser{PublicKey: file}).Key(); err == nil {
			file, key = "", file
		}
		return s.mcpJackRunFlow("Importing the key", func() (string, error) {
			result, err := s.mcpJackImport(s.home, flow.name, file, key, flow.target)
			return "Registered " + result.User.Name, err
		})
	case "remove-name":
		name := x.Value
		s.mcpJackCloseFlow()
		s.flow.name = name
		s.confirm = &tui.Confirm{Prompt: "Remove " + name + " from the mcp-jack server?", ConfirmLabel: "Remove", Theme: s.theme}
		s.dialog, s.mode = s.confirm, "confirm-mcp-jack-remove"
		return nil
	}
	s.mcpJackCloseFlow()
	return nil
}

func (s *serviceScreen) mcpJackRunFlow(label string, run func() (string, error)) tea.Cmd {
	s.busy = label
	return s.bg(label, func() tea.Msg {
		text, err := run()
		return serviceMCPJackDoneMsg{text: text, err: err}
	})
}
