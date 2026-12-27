package actions

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// sshHost restarts the listed systemd units of one host.
type sshHost struct {
	cfg     config.ActionSSH
	addr    string // host:port
	signer  ssh.Signer
	hostKey ssh.PublicKey
}

func newSSH(e config.ActionSSH) (*sshHost, error) {
	pem, err := os.ReadFile(e.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("key_file: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(pem)
	if err != nil {
		return nil, fmt.Errorf("key_file %s: %w (a key without a passphrase)", e.KeyFile, err)
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(e.HostKey))
	if err != nil {
		return nil, fmt.Errorf("host_key: %w", err)
	}
	addr := e.Address
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), "22")
	}
	return &sshHost{cfg: e, addr: addr, signer: signer, hostKey: pub}, nil
}

// is: the entry's device by name, or the device that has its address.
func (h *sshHost) is(d *diff.Device, inv Inventory) bool {
	if want := h.cfg.Device; want != "" {
		return d.ID == want || slices.ContainsFunc(d.Names(), func(n string) bool { return strings.EqualFold(n, want) })
	}
	host, _, err := net.SplitHostPort(h.addr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return sameHost(host, d.Hostname) || sameHost(host, d.SourceName())
	}
	same := func(s string) bool {
		a, err := netip.ParseAddr(s)
		return err == nil && a.Unmap() == ip.Unmap()
	}
	return same(d.MgmtIP) || slices.ContainsFunc(inv.Addresses, func(a model.Address) bool { return a.DeviceID == d.ID && same(a.IP) })
}

// offerSSH: a restart per unit listed for this device.
func (r *Runner) offerSSH(d *diff.Device, inv Inventory) []Action {
	var out []Action
	names := make([]string, 0, len(r.ssh))
	for n := range r.ssh {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		h := r.ssh[n]
		if !h.is(d, inv) {
			continue
		}
		for _, unit := range h.cfg.Units {
			if !config.UnitName.MatchString(unit) || slices.ContainsFunc(out, func(a Action) bool { return a.Arg == unit }) {
				continue
			}
			out = append(out, Action{Kind: config.ActionKindServiceRestart, Verb: VerbRestart, Arg: unit, Label: "Restart " + unit,
				Target: nameOf(d), Via: "SSH " + n, Affects: []string{d.ID},
				Detail: "Over SSH as " + h.cfg.User + ": systemctl restart " + unit + ".",
				run:    func(ctx context.Context) (Result, error) { return h.restart(ctx, unit) }})
		}
	}
	return out
}

// restart runs the two fixed commands: restart the unit, then ask how it is.
func (h *sshHost) restart(ctx context.Context, unit string) (Result, error) {
	if !config.UnitName.MatchString(unit) || !slices.Contains(h.cfg.Units, unit) {
		return Result{}, fmt.Errorf("%q is not a listed unit", unit)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", h.addr)
	if err != nil {
		return Result{}, fmt.Errorf("ssh: %w", err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	algos := []string{h.hostKey.Type()}
	if h.hostKey.Type() == ssh.KeyAlgoRSA {
		algos = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	cc, chans, reqs, err := ssh.NewClientConn(conn, h.addr, &ssh.ClientConfig{
		User:              h.cfg.User,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(h.signer)},
		HostKeyCallback:   ssh.FixedHostKey(h.hostKey), // pinned: no trust on first use
		HostKeyAlgorithms: algos,
		Timeout:           requestTimeout,
	})
	if err != nil {
		if strings.Contains(err.Error(), "host key mismatch") {
			return Result{}, errors.New("ssh: the host's key is not the pinned host_key: nothing was done")
		}
		return Result{}, fmt.Errorf("ssh: %w", err)
	}
	client := ssh.NewClient(cc, chans, reqs)
	defer func() { _ = client.Close() }()

	run := func(cmd string) (string, error) {
		s, err := client.NewSession()
		if err != nil {
			return "", err
		}
		defer func() { _ = s.Close() }()
		out, err := s.CombinedOutput(cmd)
		text := strings.Join(strings.Fields(string(out)), " ")
		if len(text) > 200 {
			text = text[:200] + "…"
		}
		return text, err
	}
	cmd := "systemctl restart -- " + unit
	if h.cfg.SudoOn() {
		cmd = "sudo -n " + cmd
	}
	if out, err := run(cmd); err != nil {
		if ctx.Err() != nil {
			return Result{Message: "the restart was sent and hadn't finished in time", Pending: true}, nil
		}
		return Result{}, fmt.Errorf("systemctl restart %s failed: %s (%w)", unit, out, err)
	}
	state, err := run("systemctl is-active -- " + unit)
	switch {
	case state == "active":
		return Result{Message: unit + " restarted; it's active"}, nil
	case state == "activating" || state == "reloading":
		return Result{Message: unit + " restarted; it's " + state, Pending: true}, nil
	case state == "" && err != nil:
		return Result{Message: unit + " restarted; its state couldn't be read"}, nil
	}
	return Result{}, fmt.Errorf("%s restarted, but it's %s", unit, state)
}
