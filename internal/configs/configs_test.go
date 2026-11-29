package configs

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	SetMaskKey(nil)
	if got := Mask("pwd", "hunter2"); got != "[masked]" {
		t.Errorf("no key: %q", got)
	}
	if got := Mask("pwd", ""); got != "" {
		t.Errorf("empty: %q", got)
	}
	SetMaskKey([]byte("k1"))
	defer SetMaskKey(nil)
	a, b := Mask("pwd", "hunter2"), Mask("pwd", "hunter3")
	if !strings.HasPrefix(a, "[masked ") || len(a) != len("[masked abcd]") {
		t.Errorf("with key: %q", a)
	}
	if a == b {
		t.Errorf("a changed secret should change the mask: %q", a)
	}
	if Mask("pwd", "hunter2") != a {
		t.Error("not stable")
	}
	if Mask(a, a) != a {
		t.Error("masking twice changes it")
	}
	if strings.Contains(a, "hunter") {
		t.Error("leaks")
	}
}

func TestIsSecret(t *testing.T) {
	for name, want := range map[string]bool{
		"password": true, "x_passphrase": true, "x_shared_secret": true, "pwd": true, "com": true,
		"wpa-pre-shared-key": true, "private_key": true, "privkey": true, "key": false, "wpa-key": true, "x_authkey": true, "wpakey": true, "cipassword": true,
		"authentication-password": true, "prv": true, "api_key": true, "token": true, "psk": true,
		"public_key": false, "wireguard_public_key": false, "ipsec_key_exchange": false, "name": false,
		"group_rekey": false, "monkey": false, "keyid": false, "comment": false, "passthrough": false,
	} {
		if got := IsSecret(name); got != want {
			t.Errorf("IsSecret(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestJSON(t *testing.T) {
	SetMaskKey(nil)
	v, err := Decode([]byte(`{"b":1,"a":{"x_passphrase":"s3cret","name":"lan","rx_bytes":99},"list":[1,2],"n":1.50}`))
	if err != nil {
		t.Fatal(err)
	}
	got, n := JSON(v, func(k string) bool { return k == "rx_bytes" })
	want := `{
  "a": {
    "name": "lan",
    "x_passphrase": "[masked]"
  },
  "b": 1,
  "list": [1, 2],
  "n": 1.50
}
`
	if got != want || n != 1 {
		t.Errorf("got %d masked:\n%s", n, got)
	}
}

func TestKV(t *testing.T) {
	SetMaskKey(nil)
	got, n := KV(map[string]string{"name": "web", "cipassword": "x", "description": "one\ntwo\n", "cores": "2"})
	want := "cipassword: [masked]\ncores: 2\ndescription: one\n  two\nname: web\n"
	if got != want || n != 1 {
		t.Errorf("got %d:\n%s", n, got)
	}
}

// apply rebuilds both texts from a diff.
func apply(es []Edit) (a, b []string) {
	for _, e := range es {
		if e.Op != Added {
			a = append(a, e.Text)
		}
		if e.Op != Removed {
			b = append(b, e.Text)
		}
	}
	return
}

func TestLinesRebuildsBoth(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	words := []string{"a", "b", "c", "d", "e"}
	for range 500 {
		gen := func() []string {
			n := r.IntN(12)
			out := make([]string, n)
			for i := range out {
				out[i] = words[r.IntN(len(words))]
			}
			return out
		}
		x, y := gen(), gen()
		join := func(s []string) string {
			if len(s) == 0 {
				return ""
			}
			return strings.Join(s, "\n") + "\n"
		}
		es := Lines(join(x), join(y))
		a, b := apply(es)
		if !slices.Equal(a, x) || !slices.Equal(b, y) {
			t.Fatalf("%q → %q: diff rebuilds %q → %q", x, y, a, b)
		}
		// Line numbers count up on each side.
		na, nb := 0, 0
		for _, e := range es {
			if e.Op != Added {
				na++
				if e.A != na {
					t.Fatalf("A numbering: %+v", es)
				}
			}
			if e.Op != Removed {
				nb++
				if e.B != nb {
					t.Fatalf("B numbering: %+v", es)
				}
			}
		}
	}
}

func TestLinesMinimal(t *testing.T) {
	es := Lines("a\nb\nc\nd\n", "a\nB\nc\nd\ne\n")
	add, rm := Stat(es)
	if add != 2 || rm != 1 {
		t.Errorf("+%d -%d: %+v", add, rm, es)
	}
}

func TestSideBySide(t *testing.T) {
	var a, b []string
	for i := range 20 {
		a = append(a, "l"+string(rune('a'+i)))
	}
	b = append(b, a...)
	b[10] = "changed"
	rows := SideBySide(Lines(strings.Join(a, "\n")+"\n", strings.Join(b, "\n")+"\n"), 2)
	var kinds []string
	for _, r := range rows {
		kinds = append(kinds, r.Kind)
	}
	want := []string{"skip", "same", "same", "changed", "same", "same", "skip"}
	if !slices.Equal(kinds, want) {
		t.Errorf("rows %v", kinds)
	}
	if rows[0].Skip != 8 || rows[3].Left.N != 11 || rows[3].Right.Text != "changed" {
		t.Errorf("%+v %+v", rows[0], rows[3])
	}
}

func TestSections(t *testing.T) {
	a := "[link.b]\nnm Port1 = 'a'\nnm Port2 = 'b'\n[sys.b]\nid = 'sw'\n"
	b := "[link.b]\nnm Port1 = 'a'\nnm Port2 = 'c'\n[sys.b]\nid = 'sw2'\n"
	if got := Sections("ini", a, b, Lines(a, b)); !slices.Equal(got, []string{"link.b", "sys.b"}) {
		t.Errorf("ini: %v", got)
	}
	ka, kb := "cores: 2\nmemory: 2048\n", "cores: 4\nmemory: 2048\nnet1: x\n"
	if got := Sections("kv", ka, kb, Lines(ka, kb)); !slices.Equal(got, []string{"cores", "net1"}) {
		t.Errorf("kv: %v", got)
	}
	if Sections("xml", a, b, Lines(a, b)) != nil {
		t.Error("xml has no sections")
	}
}

func TestLinesBig(t *testing.T) {
	var a, b strings.Builder
	for i := range 20000 {
		a.WriteString(strings.Repeat("x", i%7) + "\n")
		b.WriteString(strings.Repeat("y", i%5) + "\n")
	}
	es := Lines(a.String(), b.String())
	x, y := apply(es)
	if len(x) != 20000 || len(y) != 20000 {
		t.Fatalf("%d %d", len(x), len(y))
	}
}
