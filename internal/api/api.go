// Package api serves the REST API, SSE stream (M3+) and the embedded web UI.
package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/mcp"
	"github.com/Bestbow35/rackward/internal/model"
)

// Pinger is the slice of the store that /healthz needs.
type Pinger interface {
	Ping(ctx context.Context) error
}

// BuildInfo is what the About page shows.
type BuildInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Deps are everything the HTTP layer needs.
type Deps struct {
	Log   *slog.Logger
	Store Pinger
	Data  Data  // inventory reads + map layout; nil = /api answers 503
	Web   fs.FS // built frontend; must contain index.html to serve the UI
	Build BuildInfo
	Auth  AuthConfig
	// Broker feeds /api/stream; nil = a broker nobody publishes to.
	Broker *Broker
	// Trigger queues a collection cycle (POST /api/scan); nil = 503.
	Trigger func()
	// Scan, if set, is what POST /api/scan queues instead of Trigger: the
	// cycles a person's "Scan now" should run (the scheduler's Scan).
	Scan func()
	// Collectors are the enabled collectors (GET /api/collectors).
	Collectors []CollectorInfo
	// Faceplates resolves front panels (M4); nil = the ports endpoints answer 503.
	Faceplates *faceplate.Resolver
	// Gear is the gear library (decision 0119); nil = /api/gear answers 503.
	Gear *gear.Library
	// Alerts is the alert loop (M6): test sends and the target list. nil =
	// history only, POST /api/alerts/test answers 503.
	Alerts        Alerter
	AlertSettings AlertSettings
	// Media is the media app catalog (in-app setup, decision 0014); nil = the
	// setup endpoints answer 503.
	Media MediaSetup
	// Sources is the collector catalog (in-app setup, decision 0015). When set,
	// /api/collectors lists it instead of Collectors.
	Sources SourceSetup
	// Logs is the log catalog (decision 0021); nil = /api/logs answers 503.
	Logs LogData
	// LogSetup describes the syslog listener and the sources that read logs.
	LogSetup func(ctx context.Context) LogSetup
	// Audit records sign-ins and API writes in the log; nil = not recorded.
	Audit func(model.LogEntry)
	// Home links the start page (M10) to the sources and the home loop.
	Home HomeSetup
	// Widgets are Home's live numbers (M32); a zero value = none.
	Widgets WidgetSetup
	// Health are the thresholds (config health:): backup_max_age and storage
	// use grade the Backups page (M18). Zero = the defaults.
	Health config.Health
	// Updates links the Updates and About pages (M19); zero = only the
	// version is shown.
	Updates UpdatesSetup
	// Power holds the Power page's defaults (M21).
	Power PowerSetup
	// CheckIns notes the calls of scripts' check-in links (decision 0157); nil
	// = every link is a 404.
	CheckIns CheckInHits
	// Assets links the Assets page to the warranty watch (M24).
	Assets AssetsSetup
	// BaseURL is server.base_url: the address label QR codes link to (M24);
	// "" = the address the browser uses.
	BaseURL string
	// Actions offers and runs the opt-in actions (M26); nil = none exist.
	Actions ActionRunner
	// Loops receives the scheduler loops' timings for /metrics (M28); nil =
	// those series are left out.
	Loops *LoopStats
	// ChecksOff: services.checks is false (M30). The Services list and the
	// device page say so.
	ChecksOff bool
	// DiscoverOff: services.discover is false: nothing looks for services, so
	// nothing is said about ports that don't answer.
	DiscoverOff bool
}

// fallbackPage is served if the binary was built without `make web`.
const fallbackPage = `<!doctype html><html lang="en"><meta charset="utf-8">
<title>Rackward</title><body style="font-family:system-ui;margin:3rem">
<h1>Rackward</h1><p>The web UI was not built into this binary. Run <code>make build</code>.</p>
<p><a href="/healthz">/healthz</a></p></body></html>`

type server struct {
	log      *slog.Logger
	data     Data
	auth     *auth
	broker   *Broker
	trigger  func()
	scanNow  func() // POST /api/scan; the trigger when nil
	fp       *faceplate.Resolver
	gear     *gear.Library
	alerter  Alerter
	mediaSet MediaSetup
	sources  SourceSetup
	logs     LogData
	logSetup func(ctx context.Context) LogSetup
	homeSet  HomeSetup
	widgets  WidgetSetup
	resolver *nameResolver

	collectorList []CollectorInfo
	alertSettings AlertSettings
	rules         config.Health
	updatesSet    UpdatesSetup
	powerSet      PowerSetup
	assetsSet     AssetsSetup
	baseURL       string
	build         BuildInfo
	runner        ActionRunner
	loops         *LoopStats
	actionBusy    sync.Map // subject → true while an action on it runs
	checksOff     bool
	discoverOff   bool
	web           fs.FS // the UI, for the words it says itself (showcase)
	show          show
}

// New returns the root handler.
func New(d Deps) http.Handler {
	h, _ := build(d)
	return h
}

// build makes the root handler and lists every route pattern it registered
// (the token tests walk them).
func build(d Deps) (http.Handler, []string) {
	if d.Broker == nil {
		d.Broker = NewBroker()
	}
	if d.Web == nil {
		d.Web = fstest.MapFS{} // serves the fallback page
	}
	d.Log = quietGone(d.Log)
	s := &server{log: d.Log, data: d.Data, auth: newAuth(d.Auth), broker: d.Broker, trigger: d.Trigger, scanNow: d.Scan,
		collectorList: d.Collectors, fp: d.Faceplates, gear: d.Gear, alerter: d.Alerts, alertSettings: d.AlertSettings, mediaSet: d.Media, sources: d.Sources,
		logs: d.Logs, logSetup: d.LogSetup, homeSet: d.Home, widgets: d.Widgets, resolver: newResolver(), rules: d.Health,
		updatesSet: d.Updates, powerSet: d.Power, assetsSet: d.Assets, baseURL: strings.TrimRight(d.BaseURL, "/"), build: d.Build,
		runner: d.Actions, loops: d.Loops, checksOff: d.ChecksOff, discoverOff: d.DiscoverOff, web: d.Web}
	s.auth.audit = d.Audit
	s.auth.log = d.Log
	_, s.auth.ui = indexPage(d.Web)
	if err := s.auth.loadSessions(context.Background()); err != nil && d.Log != nil {
		d.Log.Warn("login sessions: could not read the kept ones; everyone signs in again", "err", err)
	}

	mux := http.NewServeMux()
	var patterns []string
	handle := func(pattern string, h http.HandlerFunc) {
		patterns = append(patterns, pattern)
		mux.HandleFunc(pattern, h)
	}
	handle("GET /healthz", d.healthz)
	for _, m := range []string{"GET ", "POST "} { // a script's check-in link (decision 0157)
		handle(m+checkInPath+"{secret}", d.checkIn)
		handle(m+checkInPath+"{secret}/{result}", d.checkIn)
	}

	handle("GET /api/session", s.auth.handleSession)
	handle("POST /api/login", s.auth.handleLogin)
	handle("POST /api/logout", s.auth.handleLogout)
	handle("POST /api/setup", s.auth.handleSetup)
	handle("POST /api/account/password", s.auth.handlePassword)
	handle("POST /api/account/recovery", s.auth.handleRecovery)
	handle("POST /api/account/reset", s.auth.handleReset)

	api := func(pattern string, h http.HandlerFunc) {
		if strings.Contains(pattern, " /api/home") { // decision 0109: ?layout=
			h = s.inLayout(h)
		}
		handle(pattern, func(w http.ResponseWriter, r *http.Request) {
			if s.data == nil {
				writeError(w, http.StatusServiceUnavailable, "no inventory store")
				return
			}
			h(w, r)
		})
	}
	api("GET /api/topology", s.topology)
	api("GET /api/routes", s.routes)
	api("GET /api/routers", s.routers)
	api("GET /api/private-nets", s.privateNets) // decision 0178
	api("GET /api/ipam", s.ipam)
	api("GET /api/ipam.csv", s.ipamCSV)
	api("POST /api/ip-records", s.addIPRecord)
	api("PUT /api/ip-records/{id}", s.putIPRecord)
	api("DELETE /api/ip-records/{id}", s.deleteIPRecord)
	api("PUT /api/ip-subnets", s.nameSubnet)
	api("PUT /api/subnet-vlans", s.putSubnetVLAN)
	api("GET /api/exposure", s.exposure)
	api("PUT /api/exposure/accepted", s.acceptExposure)
	api("GET /api/backups", s.backups)
	api("PUT /api/backups/ignored", s.ignoreBackup)
	api("POST /api/backups/checkins", s.addCheckIn)
	api("PUT /api/backups/checkins/{id}", s.putCheckIn)
	api("POST /api/backups/checkins/{id}/link", s.newCheckInLink)
	api("DELETE /api/backups/checkins/{id}", s.deleteCheckIn)
	api("PUT /api/backups/restores", s.putRestoreTest)
	api("PUT /api/backups/restores/reminder", s.putRestoreDays)
	api("GET /api/power", s.powerPage)
	api("PUT /api/power/settings", s.putPowerSettings)
	api("PUT /api/power/feeds", s.putPowerFeeds)
	api("GET /api/updates", s.updatesPage)
	api("PUT /api/updates/settings", s.putUpdateSettings)
	api("PUT /api/updates/ignored", s.ignoreUpdate)
	api("POST /api/updates/check", s.checkUpdates)
	api("GET /api/devices/{id}/versions", s.deviceVersions)
	api("GET /api/configs", s.configsPage)
	api("GET /api/configs/versions", s.configVersions)
	api("GET /api/configs/diff", s.configDiff)
	api("GET /api/configs/text", s.configText)
	api("GET /api/notes", s.noteList)
	api("GET /api/notes/targets", s.noteTargets)
	api("GET /api/notes/export.zip", s.noteExport)
	api("POST /api/notes", s.addNote)
	api("GET /api/notes/{id}", s.getNote)
	api("PUT /api/notes/{id}", s.putNote)
	api("POST /api/notes/{id}/reviewed", s.noteReviewed)
	api("GET /api/notes/{id}/changes", s.noteChanges)
	api("DELETE /api/notes/{id}", s.deleteNote)
	api("GET /api/notes/{id}/versions", s.noteVersions)
	api("GET /api/notes/{id}/versions/{v}", s.noteVersion)
	api("POST /api/notes/{id}/attachments", s.addAttachment)
	api("GET /api/attachments/{id}", s.attachment)
	api("DELETE /api/attachments/{id}", s.deleteAttachment)
	api("PUT /api/credentials/{subject}", s.putCredential)
	api("GET /api/impact", s.impact)
	api("GET /api/dr", s.drDoc(""))
	api("GET /api/dr.md", s.drDoc("md"))
	api("GET /api/dr.pdf", s.drDoc("pdf"))
	api("GET /api/assets", s.assetList)
	api("POST /api/assets", s.addAsset)
	api("PUT /api/assets/settings", s.putAssetSettings)
	api("PUT /api/assets/{id}", s.putAsset)
	api("DELETE /api/assets/{id}", s.deleteAsset)
	api("PUT /api/assets/{id}/eol-accepted", s.acceptAssetEOL)
	api("GET /api/portmap", s.portMap)
	api("GET /api/labels/options", s.labelOptions)
	api("POST /api/labels", s.labelLayout)
	api("POST /api/labels.pdf", s.labelPDF)
	handle("GET /d/{id}", deviceLink) // a label's QR code (M24)
	api("GET /api/summary", s.summary)
	handle("GET /metrics", s.metricsPage) // Prometheus (M28): a token with the metrics scope, or metrics.public
	handle("GET /api/tokens", s.tokenList)
	handle("POST /api/tokens", s.addToken)
	handle("DELETE /api/tokens/{id}", s.revokeToken)
	handle("GET /api/users", s.userList) // decision 0145
	handle("POST /api/users", s.addUser)
	handle("PUT /api/users/{id}", s.putUser)
	handle("DELETE /api/users/{id}", s.deleteUser)
	handle("GET /api/oidc/start", s.auth.handleSignInStart) // decision 0146
	handle("GET /api/oidc/callback", s.auth.handleSignInBack)
	handle("GET /api/sign-in-app", s.signInApp)
	handle("PUT /api/sign-in-app", s.putSignInApp)
	handle("DELETE /api/sign-in-app", s.deleteSignInApp)
	handle("POST /api/sign-in-app/check", s.checkSignInApp)
	api("GET /api/showcase", s.showcasePage)
	api("GET /api/showcase/card", s.showcaseCard)
	api("GET /api/showcase/data/{path...}", s.showcaseDataRoute(mux)) // decision 0132
	api("POST /api/showcase/check", s.checkShowcase)
	api("PUT /api/showcase/settings", s.putShowcaseSettings)
	api("POST /api/shares", s.addShare)
	api("POST /api/shares/{id}/refresh", s.refreshShare)
	api("DELETE /api/shares/{id}", s.deleteShare)
	// Public share links (M25): no login, a frozen scrubbed snapshot only.
	handle("GET /share/{token}", s.sharePage)
	handle("GET /share/{token}/{file}", s.shareFile)
	api("GET /api/actions", s.actionList)
	api("POST /api/actions", s.runAction)
	handle("GET /api/about", s.about)
	handle("POST /api/about/seen", s.aboutSeen)
	handle("POST /api/about/dismiss", s.aboutDismiss)
	handle("POST /api/about/check", s.aboutCheck)
	api("GET /api/dns", s.dnsServers)
	api("GET /api/home", s.home)
	api("GET /api/home/icon/{key}", s.homeIcon)
	api("PUT /api/home/tiles/{key}", s.putHomeTile)
	api("DELETE /api/home/tiles/{key}", s.deleteHomeTile)
	api("POST /api/home/links", s.addHomeLink)
	api("GET /api/home/places", s.findPlaces)
	api("POST /api/home/links/identify", s.identifyHomeLink)
	api("POST /api/setup/gateway", s.seeGateway) // decision 0107
	api("GET /api/home/tiles/{key}/source", s.homeTileSource)
	api("PUT /api/home/order", s.putHomeOrder)
	api("POST /api/home/refresh", s.refreshHome)
	api("PUT /api/home/watch", s.watchHome)
	api("GET /api/home/widget-defs", s.widgetDefs)
	api("GET /api/home/widgets", s.listWidgets)
	api("POST /api/home/widgets", s.addWidget)
	api("POST /api/home/widgets/test", s.testWidget)
	api("PUT /api/home/widgets/{id}", s.putWidget)
	api("DELETE /api/home/widgets/{id}", s.deleteWidget)
	api("GET /api/home/widgets/{id}/stream", s.widgetStream)
	api("PUT /api/home/groups/{name}", s.putHomeGroup)
	api("DELETE /api/home/groups/{name}", s.deleteHomeGroup)
	api("PUT /api/home/groups-order", s.putHomeGroupOrder)
	api("PUT /api/home/look", s.putHomeLook)
	api("GET /api/home/backdrop", s.homeBackdrop)
	api("GET /api/home/background", s.homeBackground)
	api("PUT /api/home/background", s.putHomeBackground)
	api("DELETE /api/home/background", s.deleteHomeBackground)
	api("POST /api/home/info", s.addHomeInfo)
	api("PUT /api/home/info/{id}", s.putHomeInfo)
	api("DELETE /api/home/info/{id}", s.deleteHomeInfo)
	api("PUT /api/home/info-order", s.putHomeInfoOrder)
	api("POST /api/home/bookmarks", s.addHomeBookmark)
	api("PUT /api/home/bookmarks/{id}", s.putHomeBookmark)
	api("DELETE /api/home/bookmarks/{id}", s.deleteHomeBookmark)
	api("PUT /api/home/bookmarks-order", s.putHomeBookmarkOrder)
	api("POST /api/home/import/preview", s.previewHomeImport)
	api("POST /api/home/import", s.applyHomeImport)
	api("GET /api/home/export", s.exportHome)
	api("GET /api/home/yaml", s.homeYAML)
	api("POST /api/home/yaml/check", s.checkHomeYAML)
	api("PUT /api/home/yaml", s.putHomeYAML)
	api("GET /api/home/versions", s.homeVersions) // decision 0105
	api("POST /api/home/versions", s.postHomeVersion)
	api("POST /api/home/arrange/check", s.checkHomeArrange) // decision 0106
	api("POST /api/home/arrange", s.applyHomeArrange)
	api("POST /api/home/arrange/offered", s.homeArrangeOffered)
	api("POST /api/home/versions/{id}/restore", s.restoreHomeVersion)
	api("POST /api/home/layouts", s.addHomeLayout) // decision 0109
	api("PUT /api/home/layouts/{slug}", s.putHomeLayout)
	api("DELETE /api/home/layouts/{slug}", s.deleteHomeLayout)
	api("PUT /api/home/layouts-order", s.putHomeLayoutOrder)
	api("GET /api/home/share", s.exportHomeShare) // decision 0110
	api("POST /api/home/share/check", s.checkHomeShare)
	api("POST /api/home/share", s.applyHomeShare)
	api("GET /api/home/icons/search", s.searchIcons)
	api("GET /api/home/icons/bundled/{app}", s.bundledIcon)
	api("GET /api/home/icons/upload/{key}/{variant}", s.uploadedIcon)
	api("PUT /api/home/icons/upload/{key}/{variant}", s.putUploadedIcon)
	api("DELETE /api/home/icons/upload/{key}/{variant}", s.deleteUploadedIcon)
	api("GET /api/settings", s.settings)
	api("PUT /api/settings", s.putSettings)
	api("GET /api/devices", s.devices)
	api("GET /api/devices.csv", s.deviceExport("csv")) // inventory export (M30)
	api("GET /api/devices.md", s.deviceExport("md"))
	api("GET /api/health", s.health)
	api("GET /api/devices/{id}", s.device)
	api("GET /api/events", s.events)
	api("GET /api/collectors", s.collectors)
	api("GET /api/stream", s.stream)
	api("PUT /api/layout", s.saveLayout)
	api("PUT /api/wifi-groups/{id}", s.putWiFiGroup)
	api("DELETE /api/wifi-groups/{id}", s.deleteWiFiGroup)
	api("PUT /api/wifi-groups/{id}/out", s.putWiFiGroupOut)
	api("GET /api/devices/{id}/ports", s.ports)
	api("GET /api/devices/{id}/faceplate.yaml", s.exportFaceplate)
	api("PUT /api/devices/{id}", s.putDevice)
	api("POST /api/devices", s.addDevice)
	api("DELETE /api/devices/{id}", s.deleteDevice)
	api("PUT /api/guests/fine-off", s.putFineOff)
	api("PUT /api/health/accepted", s.acceptHealth)
	api("PUT /api/devices/{id}/wifi", s.putDeviceWiFi)
	api("DELETE /api/devices/{id}/wifi", s.deleteDeviceWiFi)
	api("PUT /api/devices/{id}/nas-ports", s.putNASPorts)
	api("POST /api/links", s.addLink)
	api("DELETE /api/links/{id}", s.deleteLink)
	api("GET /api/suggestions", s.suggestionList)
	api("POST /api/suggestions/{id}/accept", s.acceptSuggestion)
	api("POST /api/suggestions/{id}/dismiss", s.dismissSuggestion(false))
	api("POST /api/suggestions/{id}/restore", s.dismissSuggestion(true))
	api("GET /api/racks", s.rackList)
	api("GET /api/cluster-graph", s.clusterGraph)
	api("POST /api/racks", s.addRack)
	api("PUT /api/racks/{id}", s.putRack)
	api("DELETE /api/racks/{id}", s.deleteRack)
	api("POST /api/rooms", s.addRoom)
	api("PUT /api/rooms/{id}", s.putRoom)
	api("DELETE /api/rooms/{id}", s.deleteRoom)
	api("POST /api/rack-items", s.addRackItem)
	api("PUT /api/rack-items/{id}", s.putRackItem)
	api("DELETE /api/rack-items/{id}", s.deleteRackItem)
	api("POST /api/rack-items/{id}/swap", s.swapRackItems)
	api("POST /api/racks/undo", s.undoRack)
	api("POST /api/rack-cables", s.addRackCable)
	api("PUT /api/rack-cables/{id}", s.putRackCable)
	api("DELETE /api/rack-cables/{id}", s.deleteRackCable)
	api("POST /api/rack-routes", s.addRackRoute)
	api("DELETE /api/rack-routes/{link}", s.deleteRackRoute)
	api("GET /api/floors", s.floorList)
	api("POST /api/floors", s.addFloor)
	api("PUT /api/floors/{id}", s.putFloor)
	api("DELETE /api/floors/{id}", s.deleteFloor)
	api("POST /api/floors/{id}/scale", s.scaleFloor)
	api("GET /api/floors/{id}/image", s.floorImage)
	api("PUT /api/floors/{id}/image", s.putFloorImage)
	api("DELETE /api/floors/{id}/image", s.deleteFloorImage)
	api("POST /api/floor-items", s.addFloorItem)
	api("PUT /api/floor-items/{id}", s.putFloorItem)
	api("DELETE /api/floor-items/{id}", s.deleteFloorItem)
	api("PUT /api/floor-items/{id}/ports/{port}", s.putJackPort)
	api("GET /api/bmcs", s.bmcList)
	api("PUT /api/bmcs/{device}", s.putBMC)
	api("DELETE /api/bmcs/{device}", s.deleteBMC)
	api("GET /api/faceplates", s.faceplateList)
	api("GET /api/faceplates/layouts", s.faceplateLayouts)
	api("GET /api/catalog/search", s.catalogSearch)
	api("GET /api/gear", s.gearList)
	api("GET /api/gear/nb/{slug}", s.gearNetBox)
	api("GET /api/gear/copy", s.gearCopy)
	api("POST /api/gear/preview", s.gearPreview)
	api("PUT /api/gear/my/{slug}", s.putGear)
	api("DELETE /api/gear/my/{slug}", s.deleteGear)
	api("GET /api/services", s.services)
	api("POST /api/services", s.addServicePort)
	api("DELETE /api/services/ports/{device}/{port}", s.removeServicePort)
	api("DELETE /api/services/removed/{device}/{port}", s.restoreService)
	api("GET /api/services/{id}", s.service)
	api("PUT /api/services/{id}", s.putService)
	api("DELETE /api/services/{id}", s.deleteService)
	api("GET /api/alerts", s.alerts)
	api("GET /api/alerts/{id}", s.alertByID)
	api("POST /api/alerts/test", s.alertTest)
	api("POST /api/alerts/{id}/ack", s.ackAlert)
	api("GET /api/media", s.media)
	api("GET /api/media/library", s.mediaLibrary)
	api("GET /api/media/folders", s.mediaFolders)
	api("PUT /api/media/library/settings", s.putMediaSettings)
	api("POST /api/media/library/read", s.readMediaLibrary)
	api("GET /api/media/apps", s.mediaApps)
	api("POST /api/media/apps", s.addMediaApp)
	api("PUT /api/media/apps/{name}", s.putMediaApp)
	api("DELETE /api/media/apps/{name}", s.deleteMediaApp)
	api("GET /api/media/apps/{name}/icon", s.mediaAppIcon)
	api("PUT /api/media/apps/{name}/icon", s.putMediaAppIcon)
	api("POST /api/media/test", s.testMediaApp)
	api("GET /api/media/suggestions", s.mediaSuggestions)
	api("PUT /api/media/suggestions/hidden", s.hideMediaSuggestion)
	api("GET /api/sources", s.sourceList)
	api("POST /api/sources", s.addSource)
	api("PUT /api/sources/{name}", s.putSource)
	api("DELETE /api/sources/{name}", s.deleteSource)
	api("POST /api/sources/test", s.testSource)
	api("POST /api/sources/certificate", s.sourceCertificate)
	api("PUT /api/alerts/targets/{name}", s.putTarget)
	api("DELETE /api/alerts/targets/{name}", s.deleteTarget)
	api("GET /api/alerts/choices", s.alertChoices)
	api("PUT /api/alerts/choices", s.putAlertChoices)
	api("PUT /api/alerts/rules/{name}", s.putRule)
	api("DELETE /api/alerts/rules/{name}", s.deleteRule)
	handle("POST /api/scan", s.scan)
	handle("GET /api/logs", s.logList)
	handle("GET /api/logs/summary", s.logSummary)
	handle("GET /api/logs/export", s.logExport)
	handle("GET /api/logs/setup", s.logSetupInfo)
	handle("GET /api/logs/{id}", s.logByID)

	// The read-only MCP server (M31, decision 0071): an mcp token, any method
	// (it answers POST and refuses the rest); its tools read the routes in
	// mcpRoutes from this mux.
	handle("/mcp", (&mcp.Server{Reader: mcpReader{mux: mux}, Version: d.Build.Version, Log: d.Log}).ServeHTTP)
	handle("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	// Registered without a method: "GET /" would conflict with "/api/" (neither is
	// more specific), so the UI handler checks the method itself.
	patterns = append(patterns, "/")
	mux.Handle("/", d.ui())

	// Cross-origin POST/PUT (CSRF) is refused before auth runs; the session
	// cookie is also SameSite=Strict.
	csrf := http.NewCrossOriginProtection()
	s.auth.route = func(r *http.Request) string {
		_, pattern := mux.Handler(r)
		return pattern
	}
	var frames func(context.Context) []string
	if s.widgets.Manager != nil {
		frames = s.widgets.Manager.FrameOrigins
	}
	return withLogging(d.Log, withSecurityHeaders(frames, s.auth.hostGuard(csrf.Handler(s.auth.middleware(s.auth.auditWrites(mux)))))), patterns
}

func (d Deps) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	status, code, dbState := "ok", http.StatusOK, "ok"
	if err := d.Store.Ping(ctx); err != nil {
		d.Log.Warn("healthz: database ping failed", "err", err)
		status, code, dbState = "degraded", http.StatusServiceUnavailable, "error"
	}
	// No version here: anyone can ask, and the About page has it (decision 0131).
	writeJSON(w, code, map[string]any{"status": status, "database": dbState})
}

// uiBuildMeta names the <meta> that carries the page's build ID.
const uiBuildMeta = "rackward-ui"

// indexPage returns the page to serve and the ID of the web build it belongs to:
// a hash of the built index.html, which names the bundle's hashed files, so it
// changes whenever the UI does. The ID goes into the page (a <meta>) and into
// every session answer and the stream's hello: a tab still showing an older
// build after an update sees the two differ and loads the new one (decision 0061).
// Without a built UI the ID is "" and nothing is stamped.
func indexPage(web fs.FS) (page []byte, id string) {
	index, err := fs.ReadFile(web, "index.html")
	if err != nil {
		return []byte(fallbackPage), ""
	}
	sum := sha256.Sum256(index)
	id = hex.EncodeToString(sum[:6])
	head := bytes.Index(index, []byte("<head>"))
	if head < 0 {
		return index, ""
	}
	head += len("<head>")
	meta := `<meta name="` + uiBuildMeta + `" content="` + id + `">`
	return slices.Concat(index[:head], []byte(meta), index[head:]), id
}

// ui serves static files from the embedded build, falling back to index.html
// for client-side routes (SPA). Missing assets with an extension are a real 404.
func (d Deps) ui() http.Handler {
	index, _ := indexPage(d.Web)
	files := http.FileServerFS(d.Web)

	serveIndex := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || name == "index.html" {
			serveIndex(w)
			return
		}
		if fi, err := fs.Stat(d.Web, name); err == nil && !fi.IsDir() && !strings.HasPrefix(path.Base(name), ".") {
			files.ServeHTTP(w, r)
			return
		}
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		serveIndex(w)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// withSecurityHeaders sets the headers every answer carries. frames lists
// the origins Home's embedded-page widgets show (M35): the CSP's frame-src
// allows those only (nil = none).
func withSecurityHeaders(frames func(context.Context) []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		// Only the showcase's own frame may be framed, and only by Rackward (decision 0132).
		frame, ancestors := "DENY", "'none'"
		if r.URL.Path == "/showcase-view" {
			frame, ancestors = "SAMEORIGIN", "'self'"
		}
		h.Set("X-Frame-Options", frame)
		h.Set("Referrer-Policy", "no-referrer")
		frameSrc := "'self'"
		if frames != nil && !strings.HasPrefix(r.URL.Path, "/api/") {
			for _, o := range frames(r.Context()) {
				frameSrc += " " + o // checked by widgets.FrameOrigin: scheme://host[:port], nothing else
			}
		}
		// React Flow positions nodes with inline styles, hence 'unsafe-inline' for styles only.
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data:; connect-src 'self'; frame-src "+frameSrc+"; frame-ancestors "+ancestors+"; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach Flush on the underlying writer (SSE in M3).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func withLogging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Debug("http", "method", r.Method, "path", logPath(r.URL.Path), "status", rec.status,
			"took", time.Since(start).Round(time.Microsecond))
	})
}
