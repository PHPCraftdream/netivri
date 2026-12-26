package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/config"
)

var mcpJackToolName = regexp.MustCompile(`netivri_[a-z_]+[a-z]`)

// The guide an agent sets itself up with names every tool under the level that
// offers it.
func TestMCPJackGuideNamesTheToolsOfEveryLevel(t *testing.T) {
	notes := findHelpTopic("mcp-jack").Notes
	named := map[string]bool{}
	for i, level := range mcpJackLevels {
		for _, name := range mcpJackToolName.FindAllString(notes[i], -1) {
			named[name] = true
		}
		offered := jackTools(t, jackStack(t, t.TempDir(), level, func(string, ...any) {}))
		want, got := slices.Sorted(maps.Keys(offered)), slices.Sorted(maps.Keys(named))
		if !slices.Equal(got, want) {
			t.Errorf("%s: the guide names %v, the server offers %v", level, got, want)
		}
	}
	if mcpJackLevels[2] != config.MCPJackConfigure {
		t.Fatalf("levels = %v", mcpJackLevels)
	}
}

// The guide installs the jack of the mcp-jack version netivri is built with.
func TestMCPJackGuideInstallsTheSameVersion(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`github\.com/PHPCraftdream/mcp-jack (v\S+)`).FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatal("go.mod does not require mcp-jack")
	}
	text := renderTopic(findHelpTopic("mcp-jack"))
	if want := "go install github.com/PHPCraftdream/mcp-jack/cmd/jack@" + m[1]; !strings.Contains(text, want) {
		t.Errorf("the guide lacks %q", want)
	}
}
