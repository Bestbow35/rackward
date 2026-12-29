package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/store"
)

// apiAuth turns the validated server config into the API's auth settings.
func apiAuth(s config.Server) (api.AuthConfig, error) {
	a := api.AuthConfig{Mode: s.Auth, SessionTTL: s.SessionTTL, ProxyHeader: s.ProxyHeader,
		ProxyGroupsHeader: s.ProxyGroupsHeader, ProxyAdminGroups: slices.Clone(s.ProxyAdminGroups)}
	if s.AdminPasswordHash != "" {
		a.PasswordHash = []byte(s.AdminPasswordHash)
	}
	a.Hosts = slices.Clone(s.AllowedHosts)
	if u, err := url.Parse(s.BaseURL); err == nil && u.Host != "" {
		a.SecureCookie = u.Scheme == "https"
		a.Hosts = append(a.Hosts, u.Hostname())
	}
	for _, p := range s.TrustedProxies {
		pfx, err := config.ParsePrefix(p)
		if err != nil {
			return a, fmt.Errorf("server.trusted_proxies: %w", err)
		}
		a.TrustedProxies = append(a.TrustedProxies, pfx)
	}
	if a.TrustedProxies == nil {
		a.TrustedProxies = []netip.Prefix{}
	}
	return a, nil
}

const minPasswordLen = 8

// hashPassword reads a password (prompted twice on a terminal, one line on
// stdin otherwise) and prints its bcrypt hash.
func hashPassword(args []string, stdin *os.File, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hash-password", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cost := fs.Int("cost", bcrypt.DefaultCost, "bcrypt cost (10–14)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *cost < bcrypt.DefaultCost || *cost > 14 {
		fmt.Fprintln(stderr, "rackward hash-password: -cost must be 10–14")
		return 2
	}
	pw, err := readPassword(stdin, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "rackward hash-password: %v\n", err)
		return 1
	}
	if len(pw) < minPasswordLen {
		fmt.Fprintf(stderr, "rackward hash-password: use at least %d characters\n", minPasswordLen)
		return 1
	}
	if len(pw) > 72 {
		fmt.Fprintln(stderr, "rackward hash-password: at most 72 bytes (a bcrypt limit)")
		return 1
	}
	h, err := bcrypt.GenerateFromPassword(pw, *cost)
	if err != nil {
		fmt.Fprintf(stderr, "rackward hash-password: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(h))
	return 0
}

func readPassword(stdin *os.File, stderr io.Writer) ([]byte, error) {
	fd := int(stdin.Fd()) // #nosec G115 -- a file descriptor fits in an int
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		return []byte(strings.TrimRight(line, "\r\n")), nil
	}
	fmt.Fprint(stderr, "Password: ")
	a, err := term.ReadPassword(fd)
	fmt.Fprintln(stderr)
	if err != nil {
		return nil, err
	}
	fmt.Fprint(stderr, "Again: ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(stderr)
	if err != nil {
		return nil, err
	}
	if string(a) != string(b) {
		return nil, errors.New("the passwords don't match")
	}
	return a, nil
}

// resetLogin deletes the admin account kept in the database, for a forgotten
// password with no recovery code. Without a password in the config, the next
// visit to the UI asks for a new account (decision 0027); with one, the config
// password applies again (decision 0044). Restart the server afterwards: it
// keeps the account it read in memory.
func resetLogin(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("reset-login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, log, ok := loadConfig(*configPath, stderr)
	if !ok {
		return 1
	}
	st, err := store.Open(ctx, cfg.Storage.Path, log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward reset-login: %v\n", err)
		return 1
	}
	defer func() { _ = st.Close() }()
	fromConfig := cfg.Server.AdminPasswordHash != ""
	switch err := st.DeleteAccount(ctx); {
	case errors.Is(err, store.ErrNotFound) && fromConfig:
		fmt.Fprintln(stderr, "rackward reset-login: the password is set in the config (server.admin_password_hash /"+
			" RACKWARD_SERVER_ADMIN_PASSWORD_HASH): change it there (rackward hash-password makes a new one)")
		return 1
	case errors.Is(err, store.ErrNotFound):
		fmt.Fprintln(stdout, "No admin account to reset: the next visit to the web page creates one.")
	case err != nil:
		fmt.Fprintf(stderr, "rackward reset-login: %v\n", err)
		return 1
	case fromConfig:
		fmt.Fprintln(stdout, "Saved admin account removed. Restart Rackward (systemctl restart rackward). "+
			"The password in the config applies again with the username admin.")
	default:
		fmt.Fprintln(stdout, "Admin account removed. Restart Rackward (systemctl restart rackward), then open the web page to create a new one.")
	}
	return 0
}
