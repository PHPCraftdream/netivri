package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if err := Save(path, cfg); err == nil || strings.Contains(err.Error(), "privateLogin") || strings.Contains(err.Error(), "alice") {
		t.Fatal("expected a redacted edit error")
	}
	if read() != src {
		t.Fatal("failed edit changed file")
	}
	assertNoTempFiles(t, filepath.Dir(path))
}
