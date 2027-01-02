package api

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Rackward's own audit trail (decision 0021): every sign-in (failed ones
// too), sign-out, and every change made through the API, with who and from
// where. Request bodies are never recorded (they can hold passwords and
// keys); the entry names the action and the thing it touched.

// auditAction describes a write for the log. "" verb = not recorded here
// (the change is already an event: devices and cables added by hand).
type auditAction struct {
	cat  model.LogCategory
	verb string
}

var auditActions = map[string]auditAction{
	"POST /api/login":                        {}, // recorded by the sign-in itself
	"POST /api/logout":                       {},
	"POST /api/setup":                        {}, // account changes write their own entries
	"POST /api/account/password":             {},
	"POST /api/account/recovery":             {},
	"POST /api/account/reset":                {},
	"PUT /api/layout":                        {model.LogConfig, "Rearranged the map"},
	"PUT /api/wifi-groups/{id}":              {model.LogConfig, "Changed the Wi-Fi group of {id}"},
	"DELETE /api/wifi-groups/{id}":           {model.LogConfig, "Removed the Wi-Fi group of {id}"},
	"PUT /api/wifi-groups/{id}/out":          {model.LogConfig, "Changed who is in the Wi-Fi group of {id}"},
	"POST /api/scan":                         {model.LogTask, "Started a scan"},
	"PUT /api/devices/{id}":                  {model.LogConfig, "Changed device {id}"},
	"POST /api/devices":                      {},
	"DELETE /api/devices/{id}":               {},
	"PUT /api/devices/{id}/wifi":             {model.LogConfig, "Set which access point {id} is on"},
	"DELETE /api/devices/{id}/wifi":          {model.LogConfig, "Removed the Wi-Fi connection of {id}"},
	"PUT /api/devices/{id}/nas-ports":        {model.LogConfig, "Changed the confirmed NAS ports of {id}"},
	"POST /api/links":                        {},
	"DELETE /api/links/{id}":                 {},
	"POST /api/suggestions/{id}/accept":      {},
	"POST /api/suggestions/{id}/dismiss":     {model.LogConfig, "Dismissed a suggested unmanaged switch"},
	"POST /api/suggestions/{id}/restore":     {model.LogConfig, "Restored a suggested unmanaged switch"},
	"POST /api/racks":                        {model.LogConfig, "Added a rack"},
	"PUT /api/racks/{id}":                    {model.LogConfig, "Changed rack {id}"},
	"DELETE /api/racks/{id}":                 {model.LogConfig, "Removed rack {id}"},
	"POST /api/rooms":                        {model.LogConfig, "Added a room"},
	"PUT /api/rooms/{id}":                    {model.LogConfig, "Changed room {id}"},
	"DELETE /api/rooms/{id}":                 {model.LogConfig, "Removed room {id}"},
	"POST /api/rack-items":                   {model.LogConfig, "Mounted hardware in a rack"},
	"PUT /api/power/settings":                {model.LogConfig, "Changed the power settings"},
	"PUT /api/power/feeds":                   {model.LogConfig, "Changed what a UPS, PDU or plug powers"},
	"PUT /api/rack-items/{id}":               {model.LogConfig, "Changed rack item {id}"},
	"DELETE /api/rack-items/{id}":            {model.LogConfig, "Removed rack item {id}"},
	"POST /api/rack-items/{id}/swap":         {model.LogConfig, "Swapped rack item {id} with another"},
	"POST /api/racks/undo":                   {model.LogConfig, "Undid the last rack change"},
	"POST /api/rack-cables":                  {model.LogConfig, "Added a patch cable"},
	"PUT /api/rack-cables/{id}":              {model.LogConfig, "Changed patch cable {id}"},
	"DELETE /api/rack-cables/{id}":           {model.LogConfig, "Removed patch cable {id}"},
	"POST /api/rack-routes":                  {model.LogConfig, "Added a cable route"},
	"DELETE /api/rack-routes/{link}":         {model.LogConfig, "Removed a cable route"},
	"POST /api/floors":                       {model.LogConfig, "Added a floor plan"},
	"PUT /api/floors/{id}":                   {model.LogConfig, "Changed floor plan {id}"},
	"DELETE /api/floors/{id}":                {model.LogConfig, "Removed floor plan {id}"},
	"POST /api/floors/{id}/scale":            {model.LogConfig, "Rescaled floor plan {id}"},
	"PUT /api/floors/{id}/image":             {model.LogConfig, "Set the image of floor plan {id}"},
	"DELETE /api/floors/{id}/image":          {model.LogConfig, "Removed the image of floor plan {id}"},
	"POST /api/floor-items":                  {model.LogConfig, "Placed something on a floor plan"},
	"PUT /api/floor-items/{id}":              {model.LogConfig, "Changed floor plan item {id}"},
	"DELETE /api/floor-items/{id}":           {model.LogConfig, "Removed floor plan item {id}"},
	"PUT /api/floor-items/{id}/ports/{port}": {model.LogConfig, "Wired port {port} of wall jack {id}"},
	"PUT /api/bmcs/{device}":                 {model.LogConfig, "Set a management controller"},
	"DELETE /api/bmcs/{device}":              {model.LogConfig, "Removed a management controller"},
	"PUT /api/services/{id}":                 {model.LogConfig, "Changed the check of service {id}"},
	"DELETE /api/services/{id}":              {model.LogConfig, "Removed service {id}"},
	"POST /api/alerts/test":                  {model.LogTask, "Sent a test alert"},
	"PUT /api/alerts/targets/{name}":         {model.LogConfig, "Set alert target {name}"},
	"DELETE /api/alerts/targets/{name}":      {model.LogConfig, "Removed alert target {name}"},
	"POST /api/media/apps":                   {model.LogConfig, "Added a media app"},
	"PUT /api/media/apps/{name}":             {model.LogConfig, "Changed media app {name}"},
	"DELETE /api/media/apps/{name}":          {model.LogConfig, "Removed media app {name}"},
	"PUT /api/media/apps/{name}/icon":        {model.LogConfig, "Changed the icon of media app {name}"},
	"POST /api/media/test":                   {model.LogTask, "Tested a media app"},
	"POST /api/sources":                      {model.LogConfig, "Added a source"},
	"PUT /api/sources/{name}":                {model.LogConfig, "Changed source {name}"},
	"DELETE /api/sources/{name}":             {model.LogConfig, "Removed source {name}"},
	"POST /api/sources/test":                 {model.LogTask, "Tested a source"},
	"POST /api/sources/certificate":          {}, // only looks at the certificate an address presents
	"PUT /api/home/tiles/{key}":              {model.LogConfig, "Changed start page tile {key}"},
	"DELETE /api/home/tiles/{key}":           {model.LogConfig, "Reset start page tile {key}"},
	"POST /api/home/links":                   {model.LogConfig, "Added a link to the start page"},
	"POST /api/home/links/identify":          {}, // only reads the page a pasted address opens
	"PUT /api/home/order":                    {model.LogConfig, "Rearranged the start page"},
	"POST /api/home/refresh":                 {model.LogTask, "Read the start page's apps again"},
	"PUT /api/settings":                      {model.LogConfig, "Changed the start page, the sidebar or the setup steps"},
	"POST /api/notes":                        {model.LogConfig, "Added a note"},
	"PUT /api/notes/{id}":                    {model.LogConfig, "Changed note {id}"},
	"POST /api/notes/{id}/reviewed":          {model.LogConfig, "Marked note {id} reviewed"},
	"DELETE /api/notes/{id}":                 {model.LogConfig, "Removed note {id}"},
	"POST /api/notes/{id}/attachments":       {model.LogConfig, "Attached a file to note {id}"},
	"DELETE /api/attachments/{id}":           {model.LogConfig, "Removed attachment {id}"},
	"PUT /api/credentials/{subject}":         {model.LogConfig, "Set where the credentials of {subject} are kept"},
	"POST /api/assets":                       {model.LogConfig, "Added an asset"},
	"PUT /api/assets/{id}":                   {model.LogConfig, "Changed asset {id}"},
	"DELETE /api/assets/{id}":                {model.LogConfig, "Removed asset {id}"},
	"PUT /api/assets/{id}/eol-accepted":      {model.LogConfig, "Changed whether the end of life of asset {id} is accepted"},
	"PUT /api/assets/settings":               {model.LogConfig, "Changed the asset settings"},
	"POST /api/ip-records":                   {model.LogConfig, "Wrote down an IP address"},
	"PUT /api/ip-records/{id}":               {model.LogConfig, "Changed IP address record {id}"},
	"DELETE /api/ip-records/{id}":            {model.LogConfig, "Removed IP address record {id}"},
	"PUT /api/ip-subnets":                    {model.LogConfig, "Changed the name of a subnet"},
	"PUT /api/subnet-vlans":                  {model.LogConfig, "Set the VLAN of a subnet"},
	"POST /api/actions":                      {}, // each action writes its own entry (M26)
	"POST /api/tokens":                       {}, // the token's own entries name it (M27)
	"DELETE /api/tokens/{id}":                {},
	"POST /api/users":                        {}, // each change of a user names them (decision 0145)
	"PUT /api/users/{id}":                    {},
	"DELETE /api/users/{id}":                 {},
	"PUT /api/sign-in-app":                   {}, // each change says what it was (decision 0146)
	"DELETE /api/sign-in-app":                {},
	"POST /api/sign-in-app/check":            {}, // only reads what the app says about itself
	"POST /api/labels":                       {}, // a preview: nothing changes
	"POST /api/labels.pdf":                   {},
	"PUT /api/showcase/settings":             {model.LogConfig, "Changed the public share link setting"},
	"POST /api/showcase/check":               {}, // only looks at a picture's text
	"POST /api/shares":                       {model.LogConfig, "Made a public share link"},
	"POST /api/shares/{id}/refresh":          {model.LogConfig, "Refreshed public share link {id}"},
	"DELETE /api/shares/{id}":                {model.LogConfig, "Revoked public share link {id}"},
	"POST /api/services":                     {model.LogConfig, "Added a port to check"},

	"DELETE /api/services/ports/{device}/{port}":   {model.LogConfig, "Removed port {port}, which was added by hand"},
	"DELETE /api/services/removed/{device}/{port}": {model.LogConfig, "Brought back the removed service at port {port}"},
	"PUT /api/exposure/accepted":                   {model.LogConfig, "Changed which exposures are accepted"},
	"PUT /api/guests/fine-off":                     {model.LogConfig, "Changed which devices may be off"},
	"PUT /api/health/accepted":                     {model.LogConfig, "Changed which health problems are fine as they are"},
	"PUT /api/backups/ignored":                     {model.LogConfig, "Changed what needs no backup"},
	"POST /api/backups/checkins":                   {model.LogConfig, "Added a check-in link for a script"},
	"PUT /api/backups/checkins/{id}":               {model.LogConfig, "Changed check-in {id}"},
	"POST /api/backups/checkins/{id}/link":         {model.LogConfig, "Made a new link for check-in {id}"},
	"DELETE /api/backups/checkins/{id}":            {model.LogConfig, "Removed check-in {id}"},
	"PUT /api/backups/restores":                    {model.LogConfig, "Wrote down a restore test"},
	"PUT /api/backups/restores/reminder":           {model.LogConfig, "Changed the reminder for restore tests"},
	"PUT /api/updates/ignored":                     {model.LogConfig, "Changed which updates are ignored"},
}

var pathParams = []string{"id", "name", "link", "device", "key", "subject", "port"}

func (a *auth) record(e model.LogEntry) {
	if a.audit == nil {
		return
	}
	e.Origin, e.App = model.OriginRackward, "rackward"
	if e.TS.IsZero() {
		e.TS = a.now().UTC()
	}
	a.audit(e)
}

func userAgent(r *http.Request) map[string]any {
	ua := r.UserAgent()
	if ua == "" {
		return nil
	}
	if len(ua) > 200 {
		ua = ua[:200]
	}
	return map[string]any{"user_agent": ua}
}

// signIn records a password sign-in attempt by actor: an account's name, or
// "unknown".
func (a *auth) signIn(r *http.Request, actor, action, msg string, ok bool) {
	e := model.LogEntry{Category: model.LogLogin, Action: action, Actor: actor, Remote: a.clientAddr(r),
		Message: msg, Attrs: userAgent(r), Severity: model.SevInfo, Outcome: model.OutcomeSuccess}
	if !ok {
		e.Severity, e.Outcome = model.SevWarning, model.OutcomeFailure
	}
	a.record(e)
}

// proxySeen records a proxy user's first request from an address in 12 hours
// as a sign-in (the proxy did the actual sign-in).
type proxySeen struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (a *auth) noteProxyUser(r *http.Request, user string) {
	if a.audit == nil {
		return
	}
	k := user + "|" + a.clientAddr(r)
	now := a.now()
	a.proxy.mu.Lock()
	if a.proxy.last == nil || len(a.proxy.last) > 4096 {
		a.proxy.last = map[string]time.Time{}
	}
	t, ok := a.proxy.last[k]
	a.proxy.last[k] = now
	a.proxy.mu.Unlock()
	if ok && now.Sub(t) < 12*time.Hour {
		return
	}
	a.record(model.LogEntry{Category: model.LogLogin, Action: "login", Actor: user, Remote: a.clientAddr(r),
		Severity: model.SevInfo, Outcome: model.OutcomeSuccess, Message: "Signed in through the reverse proxy", Attrs: userAgent(r)})
}

// auditWrites records every API write once it has been answered. It sits
// inside the auth middleware (the user is known) and outside the mux, which
// fills in r.Pattern and the path values.
func (a *auth) auditWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.audit == nil || r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions ||
			!strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		act, known := auditActions[r.Pattern]
		if known && act.verb == "" {
			return
		}
		if !known {
			if r.Pattern == "" || r.Pattern == "/api/" {
				return // no such endpoint (404)
			}
			act = auditAction{model.LogConfig, r.Method + " " + r.URL.Path}
		}
		msg := act.verb
		var subject, device string
		for _, p := range pathParams {
			v := r.PathValue(p)
			if v == "" {
				continue
			}
			if subject == "" {
				subject = v
			}
			if p == "device" || strings.HasPrefix(r.Pattern, "PUT /api/devices/") {
				device = v
			}
			msg = strings.ReplaceAll(msg, "{"+p+"}", v)
		}
		user, _ := r.Context().Value(sessionKey).(string)
		e := model.LogEntry{Category: act.cat, Action: "api_" + strings.ToLower(r.Method), Actor: user,
			Remote: a.clientAddr(r), Subject: subject, DeviceID: device, Severity: model.SevInfo,
			Outcome: model.OutcomeSuccess, Message: msg,
			Attrs: map[string]any{"status": rec.status, "method": r.Method, "path": r.URL.Path}}
		if rec.status >= 400 {
			e.Outcome, e.Message = model.OutcomeFailure, msg+" — refused ("+strconv.Itoa(rec.status)+")"
			if rec.status == http.StatusForbidden || rec.status == http.StatusUnauthorized {
				e.Severity = model.SevWarning
			} else {
				e.Severity = model.SevNotice
			}
		}
		a.record(e)
	})
}
