// The users page's endpoints (decision 0145), for the admin only: view-only
// users, and the tokens' owners. No answer holds a password or its hash.
package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

const (
	maxUsers       = 50
	maxUserComment = 200
	userNameRule   = "a name has 1 to 32 letters, digits, dots, _ - or @"
)

var reUserName = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,32}$`)

// UserDTO is a user as the page lists them.
type UserDTO struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	Enabled   bool       `json:"enabled"`
	Password  bool       `json:"password"` // has one: can sign in
	Stay      bool       `json:"stay"`     // stays signed in for a year
	Comment   string     `json:"comment,omitempty"`
	Created   time.Time  `json:"created_at"`
	By        string     `json:"created_by,omitempty"`
	LastLogin *time.Time `json:"last_login_at"`
	Tokens    int        `json:"tokens"` // that haven't expired or been revoked
}

// UserList is GET /api/users.
type UserList struct {
	// Enabled: users can be made. False with server.auth: none, where
	// everyone is let in as they are.
	Enabled bool      `json:"enabled"`
	Mode    string    `json:"mode"`
	Admin   string    `json:"admin,omitempty"` // the admin account's name (password mode)
	Max     int       `json:"max"`
	Users   []UserDTO `json:"users"`
}

func (s *server) usersEnabled() bool { return s.auth.cfg.Users != nil && s.tokensEnabled() }

func userDTO(u store.User, tokens int) UserDTO {
	return UserDTO{ID: u.ID, Name: u.Username, Role: u.Role, Enabled: u.Enabled, Password: u.PasswordHash != "", Stay: u.Stay,
		Comment: u.Comment, Created: u.Created, By: u.By, LastLogin: u.LastLogin, Tokens: tokens}
}

// GET /api/users
func (s *server) userList(w http.ResponseWriter, r *http.Request) {
	out := UserList{Enabled: s.usersEnabled(), Mode: s.auth.cfg.Mode, Max: maxUsers, Users: []UserDTO{}}
	if !out.Enabled {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if out.Mode == AuthPassword {
		if acct, _, ok := s.auth.account(r.Context()); ok {
			out.Admin = acct.Username
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	users, err := s.auth.cfg.Users.Users(ctx)
	if err != nil {
		s.userFailed(w, "load the users", err)
		return
	}
	tokens, err := s.auth.cfg.Tokens.Tokens(ctx)
	if err != nil {
		s.userFailed(w, "load the tokens", err)
		return
	}
	now, live := time.Now(), map[int64]int{}
	for _, t := range tokens {
		if t.Live(now) {
			live[t.UserID]++
		}
	}
	for _, u := range users {
		out.Users = append(out.Users, userDTO(u, live[u.ID]))
	}
	writeJSON(w, http.StatusOK, out)
}

type userBody struct {
	Name     *string `json:"name"`
	Password *string `json:"password"` // "" = none: can't sign in, only holds tokens
	Enabled  *bool   `json:"enabled"`
	Stay     *bool   `json:"stay"`
	Comment  *string `json:"comment"`
}

// apply puts what was sent into u, or says what is wrong with it.
func (s *server) apply(ctx context.Context, b userBody, u *store.User) (code int, msg string) {
	if b.Name != nil {
		name := strings.TrimSpace(*b.Name)
		if !reUserName.MatchString(name) {
			return http.StatusBadRequest, userNameRule
		}
		if acct, _, ok := s.auth.account(ctx); ok && s.auth.cfg.Mode == AuthPassword && strings.EqualFold(name, acct.Username) {
			return http.StatusConflict, "the admin has that name"
		}
		u.Username = name
	}
	if b.Comment != nil {
		if u.Comment = strings.TrimSpace(*b.Comment); len([]rune(u.Comment)) > maxUserComment {
			return http.StatusBadRequest, "the comment can be at most 200 characters"
		}
	}
	if b.Password != nil {
		u.PasswordHash = ""
		if *b.Password != "" {
			if msg := checkNewPassword(*b.Password, ""); msg != "" {
				return http.StatusBadRequest, msg
			}
			h, err := bcrypt.GenerateFromPassword([]byte(*b.Password), bcrypt.DefaultCost)
			if err != nil {
				return http.StatusInternalServerError, "could not hash the password"
			}
			u.PasswordHash = string(h)
		}
	}
	if b.Enabled != nil {
		u.Enabled = *b.Enabled
	}
	if b.Stay != nil {
		u.Stay = *b.Stay
	}
	return 0, ""
}

// POST /api/users {name, password?, stay?, comment?, enabled?}
func (s *server) addUser(w http.ResponseWriter, r *http.Request) {
	b, ok := s.userRequest(w, r)
	if !ok {
		return
	}
	if b.Name == nil {
		writeError(w, http.StatusBadRequest, userNameRule)
		return
	}
	s.auth.changeMu.Lock()
	defer s.auth.changeMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	u := store.User{Role: store.RoleViewer, Enabled: true, Created: time.Now().UTC(), By: requestUser(r)}
	if code, msg := s.apply(ctx, b, &u); code != 0 {
		writeError(w, code, msg)
		return
	}
	users, err := s.auth.cfg.Users.Users(ctx)
	if err != nil {
		s.userFailed(w, "load the users", err)
		return
	}
	if len(users) >= maxUsers {
		writeError(w, http.StatusConflict, "there are already "+strconv.Itoa(maxUsers)+" users: delete one first")
		return
	}
	if u.ID, err = s.auth.cfg.Users.AddUser(ctx, u); err != nil {
		s.userFailed(w, "save the user", err)
		return
	}
	s.recordUser(r, "user_added", u, "Added view-only user "+u.Username)
	writeJSON(w, http.StatusCreated, userDTO(u, 0))
}

// PUT /api/users/{id}: what's left out stays. Switching a user off, or a new
// password, ends their sessions; switched off, their tokens stop too.
func (s *server) putUser(w http.ResponseWriter, r *http.Request) {
	b, ok := s.userRequest(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.auth.changeMu.Lock()
	defer s.auth.changeMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	was, err := s.auth.cfg.Users.User(ctx, id)
	if err != nil {
		s.userFailed(w, "load the user", err)
		return
	}
	u := was
	if code, msg := s.apply(ctx, b, &u); code != 0 {
		writeError(w, code, msg)
		return
	}
	if err := s.auth.cfg.Users.UpdateUser(ctx, u); err != nil {
		s.userFailed(w, "save the user", err)
		return
	}
	switch {
	case !u.Enabled || u.PasswordHash != was.PasswordHash:
		s.auth.endOtherSessions(u.ID, "", "")
	case was.Stay && !u.Stay:
		s.auth.shortenSessions(u.ID)
	}
	what := "Changed view-only user " + was.Username
	switch {
	case was.Enabled && !u.Enabled:
		what = "Switched off view-only user " + u.Username
	case !was.Enabled && u.Enabled:
		what = "Switched on view-only user " + u.Username
	case was.Username != u.Username:
		what = "Renamed view-only user " + was.Username + " to " + u.Username
	case was.PasswordHash != u.PasswordHash:
		what = "Changed the password of view-only user " + u.Username
	}
	s.recordUser(r, "user_changed", u, what)
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/users/{id}: the user, their sessions and their tokens.
func (s *server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if !s.usersReady(w) {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.auth.changeMu.Lock()
	defer s.auth.changeMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	u, err := s.auth.cfg.Users.User(ctx, id)
	if err == nil {
		err = s.auth.cfg.Users.DeleteUser(ctx, id)
	}
	if err != nil {
		s.userFailed(w, "delete the user", err)
		return
	}
	s.auth.endOtherSessions(id, "", "")
	s.recordUser(r, "user_deleted", u, "Deleted view-only user "+u.Username+" and their tokens")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) usersReady(w http.ResponseWriter) bool {
	if !s.usersEnabled() {
		writeError(w, http.StatusConflict, "users need a login: server.auth is "+s.auth.cfg.Mode+", so nobody is asked who they are")
		return false
	}
	return true
}

func (s *server) userRequest(w http.ResponseWriter, r *http.Request) (b userBody, ok bool) {
	ok = s.usersReady(w) && decodeStrict(w, r, &b)
	return b, ok
}

func (s *server) userFailed(w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such user")
	case errors.Is(err, store.ErrExists):
		writeError(w, http.StatusConflict, "there is already a user with that name")
	default:
		s.log.Error("api: users", "what", what, "err", err)
		writeError(w, http.StatusInternalServerError, "could not "+what)
	}
}

func (s *server) recordUser(r *http.Request, action string, u store.User, msg string) {
	s.auth.record(model.LogEntry{Category: model.LogConfig, Action: action, Actor: requestUser(r), Remote: s.auth.clientAddr(r),
		Subject: "user:" + strconv.FormatInt(u.ID, 10), Severity: model.SevNotice, Outcome: model.OutcomeSuccess, Message: msg})
}

// tokenUser is the user a new token is for.
func (s *server) tokenUser(ctx context.Context, w http.ResponseWriter, id int64) (store.User, bool) {
	if s.auth.cfg.Users == nil {
		writeError(w, http.StatusBadRequest, "no such user")
		return store.User{}, false
	}
	u, err := s.auth.cfg.Users.User(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusBadRequest, "no such user")
	case err != nil:
		s.userFailed(w, "load the user", err)
	case !u.Enabled:
		writeError(w, http.StatusConflict, u.Username+" is switched off: none of their tokens would work")
	default:
		return u, true
	}
	return store.User{}, false
}

// shortenSessions ends a user's sessions by session_ttl from now: they no
// longer stay signed in for a year.
func (a *auth) shortenSessions(user int64) {
	last := a.now().Add(a.cfg.SessionTTL)
	var changed []store.LoginSession
	a.mu.Lock()
	for h, x := range a.sessions {
		if x.user == user && x.exp.After(last) {
			x.exp = last
			a.sessions[h] = x
			changed = append(changed, store.LoginSession{Hash: h, Cred: x.cred, Expires: last, UserID: user})
		}
	}
	a.mu.Unlock()
	a.persist("shorten a session", func(ctx context.Context, s SessionStore) error {
		for _, x := range changed {
			if err := s.SaveLoginSession(ctx, x); err != nil {
				return err
			}
		}
		return nil
	})
}
