package swos

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/configs"
)

func TestBackupConfig(t *testing.T) {
	snap, err := Parse("sw", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Configs) != 1 {
		t.Fatalf("configs %+v", snap.Configs)
	}
	c := snap.Configs[0]
	if c.Name != ConfigName || c.DeviceKey != "self" || c.Source != "sw" || c.Format != "ini" || c.Masked != 2 {
		t.Errorf("config %+v", c)
	}
	for _, want := range []string{"[link.b]\n", "en = ports 1-17\n", "nm Port1 = 'SFP1'\n", "pwd = '[masked]'\n",
		"com = '[masked]'\n", "mrto = port 1\n", "Port1 forwards to = ports "} {
		if !strings.Contains(c.Content, want) {
			t.Errorf("config lacks %q", want)
		}
	}
}

func TestMaskBackup(t *testing.T) {
	configs.SetMaskKey([]byte("k"))
	defer configs.SetMaskKey(nil)
	in := []byte(".pwd.b:{pwd:'68756e74657232'},snmp.b:{en:0x01,com:'7075626c6963',ci:'',loc:''},sys.b:{id:'7377'}")
	out, n, err := MaskBackup(in)
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	s := string(out)
	if strings.Contains(s, "68756e74657232") || strings.Contains(s, "7075626c6963") || !strings.Contains(s, "id:'7377'") {
		t.Errorf("masked: %s", s)
	}
	text, err := RenderBackup(out)
	if err != nil || !strings.Contains(text, "pwd = '[masked ") || strings.Contains(text, "hunter") {
		t.Errorf("rendered %q %v", text, err)
	}
	again, n2, _ := MaskBackup(out)
	if n2 != 0 || string(again) != s {
		t.Errorf("masking twice: %d", n2)
	}
}

func TestPortList(t *testing.T) {
	for m, want := range map[uint64]string{0: "none", 1: "port 1", 0b1011: "ports 1-2, 4", 0x1ffff: "ports 1-17"} {
		if got := portList(m); got != want {
			t.Errorf("%b: %q, want %q", m, got, want)
		}
	}
}
