package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// bearerSession reads paths with a token got from a login, kept in the
// client's session and renewed once when the app refuses it (Booklore,
// BookOrbit, Kavita, Dispatcharr). login returns the new token.
func bearerSession(ctx context.Context, c *Client, login func() (string, error), paths map[string]string) (Docs, error) {
	read := func() (Docs, error) {
		docs := Docs{}
		for name, p := range paths {
			v, err := c.GetJSON(ctx, p, map[string]string{"Authorization": "Bearer " + c.Session["token"]})
			if err != nil {
				return nil, err
			}
			docs[name] = v
		}
		return docs, nil
	}
	renew := func() error {
		tok, err := login()
		if err != nil {
			return err
		}
		if tok == "" {
			return errors.New("the login gave no token: check the username and password")
		}
		c.Session["token"] = tok
		return nil
	}
	if c.Session["token"] == "" {
		if err := renew(); err != nil {
			return nil, err
		}
	}
	docs, err := read()
	var se *httpx.StatusError
	if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
		if err := renew(); err != nil {
			return nil, err
		}
		docs, err = read()
	}
	return docs, err
}

// loginToken posts a JSON login and reads the token at key in the answer.
func loginToken(ctx context.Context, c *Client, path string, body any, key string) (string, error) {
	v, _, err := c.PostJSON(ctx, path, body, nil)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden || se.Code == http.StatusBadRequest) {
			return "", errors.New("the login was refused: check the username and password")
		}
		return "", err
	}
	tok, _ := get(Docs{"v": v}, "v", key).(string)
	return tok, nil
}
