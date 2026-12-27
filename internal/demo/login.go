package demo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/store"
)

// Viewer is the demo's view-only user (decision 0145), there with -login.
const Viewer = "viewer"

// NewPassword makes a password for the demo's login: a new one at every start.
func NewPassword() (password, hash string, err error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	password = hex.EncodeToString(b)
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return password, string(h), err
}

// UserStore is the slice of the store SeedViewer needs.
type UserStore interface {
	UserByName(ctx context.Context, name string) (store.User, error)
	AddUser(ctx context.Context, u store.User) (int64, error)
	UpdateUser(ctx context.Context, u store.User) error
}

// SeedViewer adds the view-only user, or gives the one a kept demo database
// has the new password.
func SeedViewer(ctx context.Context, st UserStore, hash string, now time.Time) error {
	u, err := st.UserByName(ctx, Viewer)
	if errors.Is(err, store.ErrNotFound) {
		_, err = st.AddUser(ctx, store.User{Username: Viewer, Role: store.RoleViewer, PasswordHash: hash, Enabled: true,
			Comment: "The demo's view-only user", Created: now, By: "demo"})
		return err
	}
	if err != nil {
		return err
	}
	u.PasswordHash, u.Enabled = hash, true
	return st.UpdateUser(ctx, u)
}
