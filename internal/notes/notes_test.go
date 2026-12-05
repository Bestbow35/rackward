package notes

import "testing"

func TestLooksSecret(t *testing.T) {
	secret := []string{
		"password: hunter2",
		"root / Token=abc123",
		"api key = sk_live_xxx",
		"Tr0ub4dor&3xyz",
		"login is admin, pw K9#mQ2!vLp7zR",
		"5f4dcc3b5aa765d61d8327deb882cf99aa11",
		"-----BEGIN OPENSSH PRIVATE KEY-----",
	}
	fine := []string{
		"Bitwarden › Homelab › pve-01 root",
		"1Password vault Lab, item \"Proxmox root\"",
		"sticker under the NAS",
		"https://vault.example.com/ui/vault/secrets/kv/show/homelab/pve-01",
		"Lab-Server-01 in the KeePass file on the USB key",
		"PowerEdgeR740xd2 iDRAC: default on the pull-out tag",
		"admin@example.com mailbox",
		"Where the password is: the safe",
		"",
	}
	for _, s := range secret {
		if !LooksSecret(s) {
			t.Errorf("LooksSecret(%q) = false", s)
		}
	}
	for _, s := range fine {
		if LooksSecret(s) {
			t.Errorf("LooksSecret(%q) = true", s)
		}
	}
}

func TestSnippet(t *testing.T) {
	text := "The NAS has four disks in a RAIDZ1 pool. To replace one, offline it first, then swap the disk and resilver."
	if got := Snippet(text, "resilver", 40); got != "…offline it first, then swap the disk and resilver." && len([]rune(got)) > 42 {
		t.Errorf("snippet %q", got)
	}
	got := Snippet(text, "RESILVER", 40)
	if got[len(got)-len("resilver."):] != "resilver." || got[:len("…")] != "…" {
		t.Errorf("snippet around the match %q", got)
	}
	if got := Snippet(text, "nothing", 20); got != "The NAS has four dis…" {
		t.Errorf("no match %q", got)
	}
	if got := Snippet("short  text", "x", 40); got != "short text" {
		t.Errorf("short %q", got)
	}
}

func TestInline(t *testing.T) {
	for typ, want := range map[string]bool{"application/pdf": true, "image/png": true, "IMAGE/JPEG; q=1": true,
		"image/svg+xml": false, "text/html": false, "application/octet-stream": false, "": false} {
		if Inline(typ) != want {
			t.Errorf("Inline(%q) != %v", typ, want)
		}
	}
}

func TestLinksAreNotSecrets(t *testing.T) {
	for _, ok := range []string{
		"See [[device:dev_9fK2x7Qp3LmZ4w|pve-01]] and [[device:dev_9fK2x7Qp3LmZ4w]].",
		"[[service:123456789012|HTTP]] and [[note:12|Power cut]] and [[Power cut: the plan]]",
	} {
		if LooksSecret(ok) {
			t.Errorf("%q looks secret", ok)
		}
	}
	for _, bad := range []string{
		"[[device:d1|pve-01]] password: hunter22",
		"[[Power cut]] then Xk9#mQ2!vLp7",
		"[[x|password: hunter22]]",
	} {
		if !LooksSecret(bad) {
			t.Errorf("%q doesn't look secret", bad)
		}
	}
}
