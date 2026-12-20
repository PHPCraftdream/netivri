package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PHPCraftdream/netivri/internal/cli"
)

func editFixture(t *testing.T, src string) (string, func() string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.ktav")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, func() string {
		t.Helper()
		b, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func TestSaveEditsOnlyChangedValue(t *testing.T) {
	for _, tc := range []struct {
		src, old, next string
		change         func(*Config)
	}{
		{"\ufeff## local\r\nlisten.port: 7890\r\nfuture: keep", "7890", "9000", func(c *Config) { c.Listen.Port = 9000 }},
		{"## local\nlisten: {port: 7890, bind: 127.0.0.1}\n", "7890", "9000", func(c *Config) { c.Listen.Port = 9000 }},
		{"accounts: [\n    {\n        login: alice\n        ## country\n        exit_country: de\n        password: init\n    }\n]\n", "de", "FR", func(c *Config) { c.Accounts[0].ExitCountry = "FR" }},
		{validSample, "name: main", "name: backup", func(c *Config) { c.Subscriptions[0].Name = "backup" }},
	} {
		path, read := editFixture(t, tc.src)
		cfg, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		if read() != tc.src {
			t.Fatal("no-op changed source")
		}
		tc.change(cfg)
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		if read() != strings.Replace(tc.src, tc.old, tc.next, 1) {
			t.Errorf("unexpected layout for %s", tc.old)
		}
	}
}

func TestSaveDottedSibling(t *testing.T) {
	for _, end := range []string{"", "\r\n"} {
		src := "## local\r\nlisten.port: 7890\r\nfuture: keep" + end
		path, read := editFixture(t, src)
		cfg := Default()
		cfg.Listen.AllowedClients = "loopback"
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		want := strings.TrimSuffix(src, "\r\n") + "\r\nlisten.allowed_clients: loopback" + end
		if got := read(); got != want {
			t.Fatalf("source = %q, want %q", got, want)
		}
	}
}

func TestSaveInsertsAndClearsSettings(t *testing.T) {
	const note = "## keep this\nlisten.port: 7890\n"
	path, read := editFixture(t, note)
	cfg := Default()
	cfg.Fetch.Mode = FetchDirect
	cfg.Listen.AllowedClients = "loopback"
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "allowed_clients") || !strings.Contains(read(), "direct") {
		t.Fatal("missing settings")
	}
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	got := read()
	if !strings.Contains(got, "## keep this") || strings.Contains(got, "allowed_clients") || strings.Contains(got, "direct") || strings.Contains(got, "selection") {
		t.Fatalf("unexpected source: %s", got)
	}
}

func TestSaveMissingSectionOmitsDefaults(t *testing.T) {
	path, read := editFixture(t, "## local\nfetch.mode: direct\n")
	cfg := Default()
	cfg.Fetch.Mode = FetchDirect
	cfg.Listen.Port = 9000
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if got := read(); strings.Contains(got, "bind") || !strings.Contains(got, "9000") {
		t.Fatalf("unexpected source: %s", got)
	}
}

func TestSaveArrayChanges(t *testing.T) {
	path, read := editFixture(t, "## keep\naccounts: [{login: alice, password: init, extra: keep}]\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = append(cfg.Accounts, Account{Login: "bob", Password: "init"})
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "extra") {
		t.Fatal("lost unknown account field")
	}
	cfg.Accounts = cfg.Accounts[1:]
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, "## keep") || !strings.Contains(got, "bob") || strings.Contains(got, "extra") {
		t.Fatal("wrong account removed")
	}
}

func TestSaveRefusesLossyEdit(t *testing.T) {
	const src = "accounts: [\n    ## keep\n    {login: alice, password: init}\n]\n"
	path, read := editFixture(t, src)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = append(cfg.Accounts, Account{Login: "privateLogin", Password: "init"})
	err = Save(path, cfg)
	if err == nil {
		t.Fatal("expected an edit error")
	}
	msg := err.Error()
	if strings.Contains(msg, "privateLogin") || strings.Contains(msg, "alice") {
		t.Fatalf("error leaks source text: %s", msg)
	}
	var cliErr *cli.Error
	if !errors.As(err, &cliErr) {
		t.Fatalf("error is %T, want *cli.Error", err)
	}
	if strings.Contains(msg, "parse error") || !strings.Contains(msg, "was not changed") || !strings.Contains(cliErr.Hint, "move comments") {
		t.Fatalf("the error does not say what happened and what to do: %q, hint %q", msg, cliErr.Hint)
	}
	if read() != src {
		t.Fatal("failed edit changed file")
	}
	assertNoTempFiles(t, filepath.Dir(path))
}

// Growing an array while changing one of its items must keep the source of
// the items that stay, unrecognised fields included.
func TestSaveArrayGrowthWithChangeKeepsUnknownFields(t *testing.T) {
	path, read := editFixture(t, "## keep\naccounts: [{login: alice, password: init, extra: a}, {login: bob, exit_country: de, password: init, extra: b}]\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts[1].ExitCountry = "FR"
	cfg.Accounts = append(cfg.Accounts, Account{Login: "carol", Password: "init"}, Account{Login: "dave", Password: "init"})
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, "## keep") || strings.Count(got, "extra") != 2 {
		t.Fatalf("lost source of the kept accounts: %s", got)
	}
	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Accounts) != 4 || again.Accounts[1].ExitCountry != "FR" || again.Accounts[3].Login != "dave" {
		t.Fatalf("accounts = %+v", again.Accounts)
	}
}

// The header of files written before targeted edits says the file is
// rewritten; it is replaced on the first change and only then.
func TestSaveReplacesLegacyHeader(t *testing.T) {
	const lead = "## Managed by netivri: this file is rewritten on change and comments are not preserved."
	const tail = "## Keep personal notes in a separate file."
	current := strings.TrimSuffix(managedHeader, "\n")
	for _, tc := range []struct{ name, bom, eol string }{
		{"lf", "", "\n"},
		{"crlf with bom", string(rune(0xFEFF)), "\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.bom + lead + tc.eol + tail + tc.eol + "listen.port: 7890" + tc.eol
			path, read := editFixture(t, src)
			cfg, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			if read() != src {
				t.Fatal("a save without changes touched the file")
			}
			cfg.Listen.Port = 9000
			if err := Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			if want := tc.bom + current + tc.eol + "listen.port: 9000" + tc.eol; read() != want {
				t.Fatalf("source = %q, want %q", read(), want)
			}
		})
	}
}

func TestSaveKeepsEditedLegacyHeader(t *testing.T) {
	const src = "## Managed by netivri: this file is rewritten on change and comments are not preserved.\n## my own note\nlisten.port: 7890\n"
	path, read := editFixture(t, src)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Listen.Port = 9000
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if read() != strings.Replace(src, "7890", "9000", 1) {
		t.Fatal("an edited header was replaced")
	}
}
