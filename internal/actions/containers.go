package actions

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

const containerName = `[A-Za-z0-9][A-Za-z0-9_.-]*`

var reContainer = regexp.MustCompile("^" + containerName + "$")

// dockerHost restarts containers through one Docker API address.
type dockerHost struct{ c *client }

func newDocker(e config.ActionDocker, log *slog.Logger) (*dockerHost, error) {
	var decorate func(*http.Request)
	if e.Username != "" {
		auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(e.Username+":"+e.Password))
		decorate = func(r *http.Request) { r.Header.Set("Authorization", auth) }
	}
	c, err := newClient(clientOptions{target: e.ActionTarget, label: "docker", log: log, decorate: decorate, rules: []rule{
		allow(http.MethodGet, `/info`),
		allow(http.MethodGet, `/containers/`+containerName+`/json`),
		allow(http.MethodPost, `/containers/`+containerName+`/restart`),
	}})
	if err != nil {
		return nil, err
	}
	return &dockerHost{c: c}, nil
}

// portainerHost restarts containers through Portainer's Docker proxy.
type portainerHost struct{ c *client }

func newPortainer(e config.ActionPortainer, log *slog.Logger) (*portainerHost, error) {
	key := e.APIKey
	const env = `/api/endpoints/[0-9]+/docker`
	c, err := newClient(clientOptions{target: e.ActionTarget, label: "portainer", log: log,
		decorate: func(r *http.Request) { r.Header.Set("X-API-Key", key) }, rules: []rule{
			allow(http.MethodGet, `/api/endpoints`),
			allow(http.MethodGet, env+`/info`),
			allow(http.MethodGet, env+`/containers/`+containerName+`/json`),
			allow(http.MethodPost, env+`/containers/`+containerName+`/restart`),
		}})
	if err != nil {
		return nil, err
	}
	return &portainerHost{c: c}, nil
}

// offerContainer: restart for a container whose Docker or Portainer source has
// an action entry.
func (r *Runner) offerContainer(d *diff.Device, inv Inventory) []Action {
	if !d.Present || d.GuestKind != model.GuestContainer || !reContainer.MatchString(d.GuestID) {
		return nil
	}
	p := slices.IndexFunc(inv.Devices, func(x diff.Device) bool { return x.ID == d.ParentID })
	if p < 0 {
		return nil
	}
	host, name := inv.Devices[p], d.GuestID
	var via string
	var run func(ctx context.Context) (Result, error)
	for _, s := range d.Sources {
		if h := r.docker[s]; h != nil {
			via, run = "Docker "+s, func(ctx context.Context) (Result, error) { return restart(ctx, h.c, "", &host, name) }
			break
		}
		if h := r.portainer[s]; h != nil {
			via, run = "Portainer "+s, func(ctx context.Context) (Result, error) { return h.restart(ctx, &host, name) }
			break
		}
	}
	if run == nil {
		return nil
	}
	return []Action{{Kind: config.ActionKindContainerRestart, Verb: VerbRestart, Label: "Restart container", Target: nameOf(d), Via: via,
		Detail:  fmt.Sprintf("Container %s on %s is stopped (killed after 10 s) and started again.", name, nameOf(&host)),
		Affects: []string{d.ID}, run: run}}
}

// isHost: does this Docker engine run on the container's host? A name alone
// would restart a same-named container elsewhere.
func isHost(ctx context.Context, c *client, prefix string, host *diff.Device) (bool, string, error) {
	var info struct {
		Name string `json:"Name"`
	}
	if err := c.getJSON(ctx, prefix+"/info", nil, &info); err != nil {
		return false, "", err
	}
	return sameHost(info.Name, host.Hostname) || sameHost(info.Name, host.SourceName()), info.Name, nil
}

// restart checks the engine at prefix is the host, restarts the container and
// looks whether it runs.
func restart(ctx context.Context, c *client, prefix string, host *diff.Device, name string) (Result, error) {
	ok, engine, err := isHost(ctx, c, prefix, host)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, fmt.Errorf("the action's address answers as %q, not %q: nothing was done", engine, nameOf(host))
	}
	path := prefix + "/containers/" + name
	if _, _, err := c.do(ctx, request{method: http.MethodPost, path: path + "/restart", query: url.Values{"t": {"10"}}}); err != nil {
		return Result{}, err
	}
	var st struct {
		State struct {
			Status  string `json:"Status"`
			Running bool   `json:"Running"`
		} `json:"State"`
	}
	if err := c.getJSON(ctx, path+"/json", nil, &st); err != nil {
		return Result{Message: "restarted"}, nil // a proxy may allow the restart but not the look
	}
	if !st.State.Running {
		return Result{}, fmt.Errorf("restarted, but the container isn't running (%s): see its logs", strings.TrimSpace(st.State.Status))
	}
	return Result{Message: "restarted; it's running"}, nil
}

// restart finds the one environment that runs on host and restarts there.
func (p *portainerHost) restart(ctx context.Context, host *diff.Device, name string) (Result, error) {
	var envs []struct {
		ID int `json:"Id"`
	}
	if err := p.c.getJSON(ctx, "/api/endpoints", nil, &envs); err != nil {
		return Result{}, err
	}
	var found []string
	var last error
	for _, e := range envs {
		prefix := "/api/endpoints/" + strconv.Itoa(e.ID) + "/docker"
		ok, _, err := isHost(ctx, p.c, prefix, host)
		if err != nil {
			last = err // an environment that's down: another may be the one
			continue
		}
		if ok {
			found = append(found, prefix)
		}
	}
	switch {
	case len(found) == 1:
		return restart(ctx, p.c, found[0], host, name)
	case len(found) > 1:
		return Result{}, fmt.Errorf("%d Portainer environments call themselves %q: nothing was done", len(found), nameOf(host))
	case last != nil:
		return Result{}, fmt.Errorf("no environment answered as %q (%w)", nameOf(host), last)
	}
	return Result{}, fmt.Errorf("no Portainer environment runs on %q", nameOf(host))
}
