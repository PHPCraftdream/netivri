//go:build windows

package autostart

import (
	"crypto/rand"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The real registry, below keys of the test's own: nothing here starts at logon.
func TestRegistryLifecycle(t *testing.T) {
	root := `Software\netivri-test-` + rand.Text()
	run, approved := root+`\Run`, root+`\Approved`
	t.Cleanup(func() {
		for _, key := range []string{run, approved, root} {
			_ = registry.DeleteKey(registry.CURRENT_USER, key)
		}
	})
	m := newRegistry(run, approved)
	lifecycle(t, m)

	// The "Startup apps" switch of Windows.
	e := Entry{Exe: `C:\netivri.exe`, Args: []string{"up"}}
	if err := m.Enable(e); err != nil {
		t.Fatal(err)
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, approved, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = key.Close() }()
	for flag, blocked := range map[byte]bool{2: false, 3: true} {
		if err := key.SetBinaryValue(Name, []byte{flag, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil {
			t.Fatal(err)
		}
		if st, err := m.State(); err != nil || st.Blocked != blocked {
			t.Errorf("switch %d: state = %+v, %v", flag, st, err)
		}
	}
}
