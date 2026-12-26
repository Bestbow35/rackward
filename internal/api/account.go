// Changing the admin account: first-run setup (decision 0027), and changing
// or resetting the password in the app (decision 0044).
package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// accountResult answers a change that made a recovery code: it is shown once
// and only its hash is kept.
type accountResult struct {
	sessionInfo
	RecoveryCode string `json:"recovery_code,omitempty"`
}

// Recovery codes are 20 characters of Crockford's base32 (no I, L, O or U):
// 100 random bits, typed in groups of five.
const (
	recoveryAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	recoveryLen      = 20
)

func newRecoveryCode() (shown, hash string, err error) {
	b := make([]byte, recoveryLen)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	var plain, grouped strings.Builder
	for i, x := range b {
		c := recoveryAlphabet[int(x)%len(recoveryAlphabet)] // 256 is a multiple of 32: no bias
		plain.WriteByte(c)
		if i > 0 && i%5 == 0 {
			grouped.WriteByte('-')
		}
		grouped.WriteByte(c)
	}
	return grouped.String(), recoveryHash(plain.String()), nil
}

// recoveryHash hashes a code as typed: any case, with or without dashes and
// spaces, with the letters that look like digits read as those digits. A fast
// hash is enough for a random 100-bit secret.
func recoveryHash(typed string) string {
	s := strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(typed))
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// fingerprint says which config hash a stored account replaces without keeping
// another copy of it.
func fingerprint(configHash []byte) string {
	sum := sha256.Sum256(configHash)
	return hex.EncodeToString(sum[:])
}

const reUsernameRule = "username: letters, digits and . _ @ - (up to 64), starting with a letter or digit"

// save writes the account and remembers it. fromConfig: it now stands in for
// the config's password.
func (a *auth) save(ctx context.Context, next store.Account, fromConfig bool) error {
	if a.cfg.Accounts == nil {
		return errors.New("no account store")
	}
	if fromConfig {
		next.ReplacesConfig = fingerprint(a.cfg.PasswordHash)
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	err := a.cfg.Accounts.UpdateAccount(ctx, next)
	if errors.Is(err, store.ErrNotFound) {
		err = a.cfg.Accounts.CreateAccount(ctx, next)
	}
	if err != nil {
		return err
	}
	a.acctMu.Lock()
	a.acct, a.absent = &next, false
	a.acctMu.Unlock()
	return nil
}

// endOtherSessions logs out every browser but the one holding the token keep
// ("" = all of them). The one kept moves to the password cred identifies.
func (a *auth) endOtherSessions(keep, cred string) {
	h := ""
	if keep != "" {
		h = tokenHash(keep)
	}
	a.mu.Lock()
	x, kept := a.sessions[h]
	for t := range a.sessions {
		if t != h {
			delete(a.sessions, t)
		}
	}
	if kept {
		x.cred = cred
		a.sessions[h] = x
	}
	a.mu.Unlock()
	a.persist("end the other sessions", func(ctx context.Context, s SessionStore) error {
		if err := s.DeleteLoginSessionsExcept(ctx, h); err != nil || !kept {
			return err
		}
		return s.SaveLoginSession(ctx, store.LoginSession{Hash: h, Cred: cred, Expires: x.exp})
	})
}

// recordAccount puts an account change, or a refused one, in the audit log.
func (a *auth) recordAccount(r *http.Request, action, actor, msg string, ok bool) {
	e := model.LogEntry{Category: model.LogLogin, Action: action, Actor: actor, Remote: a.clientAddr(r),
		Message: msg, Attrs: userAgent(r), Severity: model.SevInfo, Outcome: model.OutcomeSuccess}
	if !ok {
		e.Severity, e.Outcome = model.SevWarning, model.OutcomeFailure
	}
	a.record(e)
}

// throttled counts a guess (attempt), or answers 429 once the client has used
// up its wrong ones. A right guess is taken back with passed.
func (a *auth) throttled(w http.ResponseWriter, r *http.Request) (client string, blocked bool) {
	client = a.clientKey(r)
	if !a.attempt(client) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too many failed attempts; wait a minute")
		return client, true
	}
	return client, false
}

func accountBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "the body must be a JSON object")
		return false
	}
	return true
}

// current returns the account a signed-in change applies to, once the current
// password is confirmed.
func (a *auth) current(w http.ResponseWriter, r *http.Request, password, refused string) (store.Account, bool, bool) {
	acct, fromConfig, ok := a.account(r.Context())
	if !ok {
		writeError(w, http.StatusConflict, "no account yet")
		return acct, false, false
	}
	if a.cfg.Accounts == nil {
		writeError(w, http.StatusConflict, "the password is set in the config (server.admin_password_hash): change it there")
		return acct, false, false
	}
	client, blocked := a.throttled(w, r)
	if blocked {
		return acct, false, false
	}
	if bcrypt.CompareHashAndPassword([]byte(acct.PasswordHash), []byte(password)) != nil {
		a.recordAccount(r, "account_refused", acct.Username, refused, false)
		writeError(w, http.StatusForbidden, "the current password is wrong")
		return acct, false, false
	}
	a.passed(client)
	return acct, fromConfig, true
}

// handleSetup is POST /api/setup {username, password, confirm}: create the
// admin account on first run (decision 0027). Only while none exists; it logs
// the browser in and answers with the account's recovery code.
func (a *auth) handleSetup(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword || a.cfg.Accounts == nil {
		writeError(w, http.StatusBadRequest, "account setup is not available (server.auth is "+a.cfg.Mode+")")
		return
	}
	if !fromNearby(r) { // decision 0131: the first visitor, but not one from the internet
		writeError(w, http.StatusForbidden, "create the admin account from your own network; to set it from outside, put server.admin_password_hash in config.yaml on the Rackward host (make one with `rackward hash-password`) and restart Rackward")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if !accountBody(w, r, &body) {
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if !reUsername.MatchString(body.Username) {
		writeError(w, http.StatusBadRequest, reUsernameRule)
		return
	}
	if msg := checkNewPassword(body.Password, body.Confirm); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	const taken = "an admin account already exists: log in"
	if !a.setupNeeded(r.Context()) {
		writeError(w, http.StatusConflict, taken)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not hash the password")
		return
	}
	code, codeHash, err := newRecoveryCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make a recovery code")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	acct := store.Account{Username: body.Username, PasswordHash: string(hash), RecoveryHash: codeHash}
	switch err := a.cfg.Accounts.CreateAccount(ctx, acct); {
	case errors.Is(err, store.ErrExists):
		writeError(w, http.StatusConflict, taken)
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	a.acctMu.Lock()
	a.acct = &acct
	a.acctMu.Unlock()
	a.recordAccount(r, "account_created", acct.Username, "Admin account created", true)
	a.signedIn(w, r, acct, false, code)
}

// signedIn starts this browser's session and answers with it.
func (a *auth) signedIn(w http.ResponseWriter, r *http.Request, acct store.Account, fromConfig bool, code string) {
	if err := a.setCookie(w, r, acct); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create a session")
		return
	}
	writeJSON(w, http.StatusOK, accountResult{sessionInfo: sessionInfo{Mode: a.cfg.Mode, Authenticated: true,
		User: acct.Username, Account: accountPlace(fromConfig), Recovery: acct.RecoveryHash != "", UI: a.ui}, RecoveryCode: code})
}

// handlePassword is POST /api/account/password {current, password?, confirm?,
// username?}: change the account. A new password logs out every other browser.
// A password set in the config is replaced by the one kept in the app.
func (a *auth) handlePassword(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword {
		writeError(w, http.StatusBadRequest, "password login is not enabled")
		return
	}
	var body struct {
		Current  string `json:"current"`
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
		Username string `json:"username"`
	}
	if !accountBody(w, r, &body) {
		return
	}
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	acct, fromConfig, ok := a.current(w, r, body.Current, "Account change refused: wrong current password")
	if !ok {
		return
	}
	next := acct
	if u := strings.TrimSpace(body.Username); u != "" {
		if !reUsername.MatchString(u) {
			writeError(w, http.StatusBadRequest, reUsernameRule)
			return
		}
		next.Username = u
	}
	if body.Password != "" {
		if msg := checkNewPassword(body.Password, body.Confirm); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not hash the password")
			return
		}
		next.PasswordHash = string(hash)
	}
	if next != acct { // nothing to change leaves a config password where it is
		if err := a.save(r.Context(), next, fromConfig); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the account")
			return
		}
	}
	if body.Password != "" { // log out every other browser
		keep := ""
		if c, err := r.Cookie(sessionCookie); err == nil {
			keep = c.Value
		}
		a.endOtherSessions(keep, credential(next))
	}
	a.recordAccount(r, "account_changed", next.Username, "Admin account changed", true)
	writeJSON(w, http.StatusOK, a.info(r))
}

// handleRecovery is POST /api/account/recovery {current}: make a new recovery
// code, replacing any earlier one.
func (a *auth) handleRecovery(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword {
		writeError(w, http.StatusBadRequest, "password login is not enabled")
		return
	}
	var body struct {
		Current string `json:"current"`
	}
	if !accountBody(w, r, &body) {
		return
	}
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	acct, fromConfig, ok := a.current(w, r, body.Current, "New recovery code refused: wrong current password")
	if !ok {
		return
	}
	code, hash, err := newRecoveryCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make a recovery code")
		return
	}
	acct.RecoveryHash = hash
	if err := a.save(r.Context(), acct, fromConfig); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	a.recordAccount(r, "recovery_code_created", acct.Username, "New password recovery code made", true)
	writeJSON(w, http.StatusOK, accountResult{sessionInfo: a.info(r), RecoveryCode: code})
}

// handleReset is POST /api/account/reset {username, code, password, confirm}:
// set a new password with the recovery code, without being logged in. The code
// works once: the answer carries its replacement. Every other browser is
// logged out and this one is logged in.
func (a *auth) handleReset(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword {
		writeError(w, http.StatusBadRequest, "password login is not enabled")
		return
	}
	var body struct {
		Username string `json:"username"`
		Code     string `json:"code"`
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if !accountBody(w, r, &body) {
		return
	}
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	// Checked first, so a typo in the new password doesn't cost an attempt.
	if msg := checkNewPassword(body.Password, body.Confirm); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	client, blocked := a.throttled(w, r)
	if blocked {
		return
	}
	acct, fromConfig, ok := a.account(r.Context())
	match := ok && acct.RecoveryHash != "" &&
		subtle.ConstantTimeCompare([]byte(recoveryHash(body.Code)), []byte(acct.RecoveryHash)) == 1
	if !match || !strings.EqualFold(strings.TrimSpace(body.Username), acct.Username) {
		a.recordAccount(r, "password_reset_failed", "admin", "Password reset refused: wrong username or recovery code", false)
		writeError(w, http.StatusForbidden, "wrong username or recovery code")
		return
	}
	a.passed(client)
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not hash the password")
		return
	}
	code, codeHash, err := newRecoveryCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make a recovery code")
		return
	}
	acct.PasswordHash, acct.RecoveryHash = string(hash), codeHash
	if err := a.save(r.Context(), acct, fromConfig); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	a.endOtherSessions("", "")
	a.recordAccount(r, "password_reset", acct.Username, "Password reset with the recovery code", true)
	a.signedIn(w, r, acct, false, code)
}
