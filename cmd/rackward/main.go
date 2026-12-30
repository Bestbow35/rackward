// Command rackward discovers a homelab and charts its physical topology.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	rackward "github.com/Bestbow35/rackward"
	gearfiles "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/actions"
	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/appver"
	"github.com/Bestbow35/rackward/internal/assets"
	"github.com/Bestbow35/rackward/internal/checkins"
	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/container"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/feeds"
	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/logs"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/power"
	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
	"github.com/Bestbow35/rackward/web"
)

// Set at build time via -ldflags "-X main.version=... -X main.commit=... -X main.date=...".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

const usage = `Usage: rackward <command> [flags]

Commands:
  serve     Run the server (web UI + API); 'serve --demo' runs a built-in fake lab,
            'serve --demo --login' the same with a login and a view-only user
  probe     Run one collector and print its normalized snapshot as JSON
  links     Run every collector, correlate, and print the port-to-device table
  cycle     Run one collection cycle into the database and print its events
  checks    Discover services on guests, run every check once, print the results
  events    Print recent events from the database
  dr        Write the disaster-recovery document (Markdown, or -pdf) from the database
  alerts    Alerts: 'alerts list' (incidents), 'alerts test <target>'
  media     Read the media apps once and print what was read (JSON)
  mcp       Relay an MCP client on stdio to a Rackward's read-only /mcp (-url, -token-file)
  hash-password  Hash an admin password for server.admin_password_hash
  reset-login    Remove the account or password set in the app (forgot the password)
  check-config   Validate a config file the way serve reads it
  catalog   Faceplate catalog: 'catalog info', 'catalog update'
  rollback  Put back the version (and database) from before the last upgrade
  container Run the server in a container, and put the version before it back when an update
            doesn't start; 'container retry', 'container restore'
  version   Print version information
  licenses  Print Rackward's license and those of the software built into it

Run 'rackward <command> -h' for command flags.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	store.Version = version // recorded with a pre-upgrade copy of the database
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		return serve(ctx, args[1:], stderr)
	case "--demo", "-demo", "demo":
		return serve(ctx, append([]string{"-demo"}, args[1:]...), stderr)
	case "probe":
		return probe(ctx, args[1:], stdout, stderr)
	case "links":
		return links(ctx, args[1:], stdout, stderr)
	case "cycle":
		return cycle(ctx, args[1:], stdout, stderr)
	case "events":
		return events(ctx, args[1:], stdout, stderr)
	case "dr":
		return dr(ctx, args[1:], stdout, stderr)
	case "checks":
		return checksCmd(ctx, args[1:], stdout, stderr)
	case "mcp":
		return mcpCmd(ctx, args[1:], stdout, stderr)
	case "alerts":
		return alertsCmd(ctx, args[1:], stdout, stderr)
	case "media":
		return mediaCmd(ctx, args[1:], stdout, stderr)
	case "catalog":
		return catalogCmd(ctx, args[1:], stdout, stderr)
	case "check-config":
		return checkConfig(args[1:], stdout, stderr)
	case "hash-password":
		return hashPassword(args[1:], os.Stdin, stdout, stderr)
	case "reset-login":
		return resetLogin(ctx, args[1:], stdout, stderr)
	case "rollback":
		return rollback(ctx, args[1:], os.Stdin, stdout, stderr)
	case "container":
		return containerCmd(ctx, args[1:], stdout, stderr)
	case rollbackDBCommand:
		return rollbackDatabase(ctx, args[1:], stdout, stderr)
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "rackward %s (built %s, database schema %d)\n", version, date, store.LatestSchema())
		return 0
	case "licenses":
		fmt.Fprint(stdout, rackward.License, "\n", rackward.ThirdPartyNotices)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "rackward: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func serve(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "path to config file (env RACKWARD_CONFIG)")
	demoMode := fs.Bool("demo", false, "run a built-in fake lab: no config, no login, nothing on your network is contacted")
	listen := fs.String("listen", "", "listen address (overrides server.listen; demo default 127.0.0.1:8080)")
	dataDir := fs.String("data", "", "demo only: keep the demo database in this directory (default: a temporary one, removed on exit)")
	login := fs.Bool("login", false, "demo only: start with a login and a view-only user; both passwords are in the log")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *demoMode {
		return serveDemo(ctx, *listen, *dataDir, *login, stderr)
	}
	if *login {
		fmt.Fprintln(stderr, "rackward serve: -login is for -demo; set server.auth in the config")
		return 2
	}
	if *dataDir != "" {
		fmt.Fprintln(stderr, "rackward serve: -data is for -demo; set storage.path in the config")
		return 2
	}

	res, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "rackward: %s: %v\n", *configPath, err)
		return 1
	}
	cfg := res.Config
	if *listen != "" {
		cfg.Server.Listen = *listen
	}
	log := newLogger(cfg.Log, stderr)
	for _, w := range res.Warnings {
		log.Warn("config: " + w)
	}

	if err := runServer(ctx, cfg, nil, log); err != nil {
		log.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

// serveDemo runs the server on the built-in fake lab (M9): its own config and
// a throwaway database, no login (unless asked for), and no network access
// beyond the listener.
func serveDemo(ctx context.Context, listen, dataDir string, login bool, stderr io.Writer) int {
	dir := dataDir
	if dir == "" {
		tmp, err := os.MkdirTemp("", "rackward-demo-")
		if err != nil {
			fmt.Fprintf(stderr, "rackward demo: %v\n", err)
			return 1
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		dir = tmp
	} else if err := os.MkdirAll(dir, 0o750); err != nil {
		fmt.Fprintf(stderr, "rackward demo: %v\n", err)
		return 1
	}
	cfg, err := demo.Config(dir)
	if err != nil {
		fmt.Fprintf(stderr, "rackward demo: %v\n", err)
		return 1
	}
	if listen != "" {
		cfg.Server.Listen = listen
	}
	log := newLogger(cfg.Log, stderr)
	log.Info("demo mode: a built-in fake lab; nothing on your network is contacted",
		"data", dir, "script", demo.Period.String()+" loop")
	if login {
		password, hash, err := demo.NewPassword()
		if err != nil {
			fmt.Fprintf(stderr, "rackward demo: %v\n", err)
			return 1
		}
		cfg.Server.Auth, cfg.Server.AdminPasswordHash = config.AuthPassword, hash
		log.Info("demo login: the admin (leave the username blank or use the saved name)", "password", password)
	}
	if err := runServer(ctx, cfg, demo.New(nil), log); err != nil {
		log.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

// runServer runs everything `serve` runs. With lab set (demo mode), the
// collectors, service checks and discovery come from the fake lab instead of
// the network, and sources can't be added in the UI.
func runServer(ctx context.Context, cfg *config.Config, lab *demo.Lab, log *slog.Logger) error {
	log.Info("starting rackward", "version", version, "commit", commit, "demo", lab != nil)

	// The port first: when another program has it, nothing has been started or
	// migrated yet (decision 0131). Requests wait until the server is ready.
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.Server.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Server.Listen, err)
	}
	defer func() { _ = ln.Close() }()

	st, err := store.Open(ctx, cfg.Storage.Path, log)
	if err != nil {
		return err
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Warn("closing database", "err", err)
		}
	}()

	srcs, err := newSources(cfg, st, log)
	if err != nil {
		return err
	}
	broker := api.NewBroker()
	ctx, stopLoops := context.WithCancel(ctx)
	defer stopLoops()

	// The log catalog (decision 0021). Its writer outlives every loop that
	// records into it and stops just before the database closes.
	logWriter := &logs.Writer{Store: st, Log: log}
	logWriter.Publish = func(es []model.LogEntry) { broker.PublishLogs(es, logWriter.Name) }
	wctx, wcancel := context.WithCancel(context.WithoutCancel(ctx))
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		_ = safe.Loop(wctx, log, "log writer", func(ctx context.Context) error { logWriter.Run(ctx); return nil })
	}()
	defer func() {
		logWriter.Record(systemEntry("rackward_stopped", "Rackward stopped"))
		wcancel()
		<-writerDone
	}()
	logWriter.Record(systemEntry("rackward_started", "Rackward "+version+" started"))
	// Every loop below runs in bg. However runServer returns, they are stopped
	// and waited for, before the log's writer ends and the database closes.
	bg := &background{ctx: ctx, log: log}
	defer func() {
		stopLoops()
		bg.wg.Wait()
	}()
	alerts, err := newAlertLoop(cfg, st, log)
	if err != nil {
		return err
	}
	if alerts.Box, err = loadBox(cfg); err != nil {
		return err
	}
	if err := useMaskKey(cfg); err != nil {
		return err
	}
	alerts.TargetStore, alerts.RuleStore, alerts.ChoiceStore = st, st, st
	if lab != nil {
		if _, chosen, err := alerts.Choices(ctx); err == nil && !chosen {
			if err := alerts.Choose(ctx, alert.Recommended()); err != nil {
				log.Warn("demo: alert choices", "err", err)
			}
		}
	}
	sched := newScheduler(cfg, st, nil, log)
	sched.HealthEvery = cfg.Schedule.Health // disks, pools, storage, backups (M7)
	sched.Sources = srcs.Collectors         // sources added in the UI apply on the next cycle (0015)
	srcs.Changed = sched.Trigger
	checkLoop := newCheckLoop(cfg, st, log)
	var sourceSetup api.SourceSetup = srcs
	var collectorList []api.CollectorInfo
	if lab != nil {
		sched.Collectors, sched.Sources, sourceSetup = lab.Collectors(), nil, nil
		for _, c := range sched.Collectors {
			collectorList = append(collectorList, api.CollectorInfo{Name: c.Name(), Kind: c.Kind()})
		}
		checkLoop.Discoverer, checkLoop.RunCheck = lab, lab.RunCheck
	}
	logLoop := newLogLoop(cfg, st, logWriter, log)
	if cfg.Logs.ReadSourcesOn() {
		logLoop.Sources = srcs.Collectors
		if lab != nil {
			labCollectors := sched.Collectors
			logLoop.Sources = func(context.Context) ([]collector.Collector, error) { return labCollectors, nil }
		}
	}
	// Saved events go to the live stream, the alert engine (M6) and the log (0021).
	sched.Publish = func(evs []model.Event) { broker.PublishEvents(evs); alerts.Events(evs); logLoop.EventsSaved() }
	logLoop.Publish = sched.Publish // login_failures (decision 0081), port_flapping, source_failing (0122)
	// Updates (M19, decision 0034): online lookups only when switched on; none in the demo.
	upSettings := &feeds.Settings{Store: st, OnlineDefault: cfg.Updates.Online, RackwardDefault: cfg.Updates.RackwardReleases}
	if lab != nil {
		upSettings.OnlineDefault, upSettings.RackwardDefault = false, false
	}
	news := &feeds.News{Store: st, Settings: upSettings, Publish: sched.Publish, Log: log} // decision 0122
	// Assets (M24, decision 0039): warranties announced (warranty_ending) at
	// start, hourly and soon after an asset is saved.
	assetWatch := &assets.Watch{Store: st, Every: time.Hour, Publish: sched.Publish, Log: log}
	// Scripts' check-in links and restore-test reminders (decision 0157).
	checkInWatch := &checkins.Watch{Store: st, Publish: sched.Publish, Log: log}
	var seedOnce sync.Once
	loops := &api.LoopStats{} // for /metrics (M28)
	sched.Done = func(c *scheduler.Cycle) {
		loops.CycleDone(c.Started, c.Took)
		if lab != nil {
			seedOnce.Do(func() {
				seedDemoPower(ctx, st, log)
				if err := demo.SeedNotes(ctx, st, time.Now()); err != nil {
					log.Warn("demo: notes", "err", err)
				}
				if err := demo.SeedFloor(ctx, st); err != nil {
					log.Warn("demo: floor plan", "err", err)
				}
				if err := demo.SeedAssets(ctx, st, time.Now()); err != nil {
					log.Warn("demo: assets", "err", err)
				}
				if err := demo.SeedIPRecords(ctx, st, time.Now()); err != nil {
					log.Warn("demo: address records", "err", err)
				}
				if err := demo.SeedCheckIns(ctx, st, time.Now()); err != nil {
					log.Warn("demo: check-ins", "err", err)
				}
				assetWatch.Trigger()
			})
		}
		broker.PublishCycle(c)
		alerts.CycleDone(c.Started)
		logWriter.Refresh()
		logLoop.CycleDone(c.Runs)
		news.Look(ctx)
	}
	// The start page (M10, decision 0024): pages and icons of web services.
	homeSet := api.HomeSetup{Identify: cfg.Services.IdentifyOn(), Gateway: hostGateway}
	if lab == nil {
		homeSet.Sources = homeSources(srcs)
	} else {
		homeSet.Gateway = lab.Gateway // decision 0107: the demo contacts nothing
	}
	var homeLoop *home.Loop
	var seedWidgets func() // the demo: widgets on the cards it recognises (set below)
	if homeSet.Identify {
		homeLoop = newHomeLoop(st, log)
		homeLoop.Sources = homeSet.Sources
		if lab != nil {
			homeLoop.Reader, homeLoop.LinkReader = lab, lab
		}
		homeLoop.Changed = func() {
			broker.PublishHome()
			if seedWidgets != nil {
				seedWidgets()
			}
		}
		homeSet.Refresh, homeSet.Trigger, homeSet.LinkReader = homeLoop.Refresh, homeLoop.Trigger, homeLoop.LinkReader
	}
	checkLoop.Publish = sched.Publish
	checkLoop.Done = func(r *scheduler.Round) {
		loops.RoundDone(r.At, r.Took)
		broker.PublishChecks(r)
		alerts.ChecksDone()
		if homeLoop != nil {
			homeLoop.Trigger() // a newly found service is named within seconds
		}
	}
	alerts.Trigger, alerts.Recheck, alerts.Changed = sched.Trigger, checkLoop.Recheck, broker.PublishAlerts

	if err := alerts.Begin(ctx); err != nil { // before anything saves an event
		log.Warn("alerts: where they stopped isn't known yet; trying again", "err", err)
	}
	bg.run("discovery", sched.Run)

	if cfg.Services.ChecksOn() {
		bg.run("service checks", checkLoop.Run)
	} else {
		// services.checks: false (M30): nothing is probed or checked; what was
		// found before stays listed, paused.
		alerts.Recheck = nil // optional: no check loop to ask
		n, err := checkLoop.PauseAll(ctx)
		if err != nil {
			log.Warn("service checks are off: could not pause the stored checks", "err", err)
		}
		log.Info("service checks are off (services.checks: false): no checks, no discovery probes, no page reads", "paused", n)
	}

	catalog, err := newCatalog(cfg, st, log)
	if err != nil {
		return err
	}
	if lab != nil {
		catalog.Transport = lab.MediaTransport()
	}
	mediaLoop := newMediaLoop(cfg, catalog, st, log)
	mediaLoop.Publish = sched.Publish
	mediaLoop.Done = func(m *store.MediaState) { broker.PublishMedia(m); alerts.ChecksDone() }
	catalog.Changed, catalog.Viewed, catalog.Every = mediaLoop.Trigger, mediaLoop.Viewed, mediaLoop.Interval
	if cfg.Services.ChecksOn() {
		catalog.Rediscover = checkLoop.Rediscover
	}
	// Home's widgets (M32, decision 0065): read at their own pace, values
	// kept in memory and sent to open pages.
	widgetSet := newWidgets(st, alerts.Box, srcs, catalog, lab, broker.PublishWidgets, log)
	bg.run("widgets", widgetSet.Loop.Run)
	if lab != nil {
		if cfg.Server.Auth == config.AuthPassword { // -login (decision 0145)
			password, hash, err := demo.NewPassword()
			if err == nil {
				err = demo.SeedViewer(ctx, st, hash, time.Now())
			}
			if err != nil {
				return fmt.Errorf("demo login: %w", err)
			}
			log.Info("demo login: a view-only user", "username", demo.Viewer, "password", password)
		}
		if err := demo.SeedHomeLayout(ctx, st, widgetSet.Manager); err != nil {
			log.Warn("demo: home layout", "err", err)
		}
		var seedMu sync.Mutex
		seedWidgets = func() {
			seedMu.Lock()
			defer seedMu.Unlock()
			if n, err := demo.SeedWidgets(ctx, st, widgetSet.Manager); err != nil {
				log.Warn("demo: widgets", "err", err)
			} else if n > 0 {
				broker.PublishHome()
			}
		}
	}
	bg.run("media", mediaLoop.Run)

	// What the web apps the start page recognises run (decision 0147).
	var appLoop *appver.Loop
	if homeLoop != nil {
		appLoop = &appver.Loop{Store: st, Get: home.NewHTTPReader(0), Logins: widgetSet.Manager, Log: log, Publish: sched.Publish,
			Changed: broker.PublishUpdates}
		if lab != nil {
			appLoop.Get = lab
		}
		homeChanged := homeLoop.Changed
		homeLoop.Changed = func() { homeChanged(); appLoop.Trigger() }
		bg.run("home", homeLoop.Run)
	}

	bg.run("logs", logLoop.Run)
	syslogErr := startSyslog(ctx, cfg, lab != nil, logWriter, log)

	bg.run("alerts", alerts.Run)

	upSet := api.UpdatesSetup{Store: st, Settings: upSettings, CVEs: cfg.Updates.CVEsOn(), Changelog: rackward.Changelog,
		Schema: st.SchemaVersion(), DBPath: cfg.Storage.Path}
	if lab == nil {
		feedLoop := &feeds.Loop{Store: st, Settings: upSettings, CVEs: cfg.Updates.CVEsOn(), Every: cfg.Updates.Interval, Log: log,
			Fetch: &feeds.Fetcher{GitHubToken: cfg.Updates.GitHubToken, NVDKey: cfg.Updates.NVDAPIKey}, Changed: func() { broker.PublishUpdates(); news.Look(ctx) }}
		upSet.Loop = feedLoop
		// A newer Rackward also goes to the alert targets (decision 0047).
		feedLoop.Version = version
		feedLoop.Announce = func(ctx context.Context, r updates.Release) (int, int) {
			title, body := alert.ReleaseMessage(version, r.Version, len(r.Between), r.URL, cfg.Server.BaseURL)
			targets, sent := alerts.Broadcast(ctx, title, body)
			if sent > 0 {
				logWriter.Record(systemEntry("rackward_release", fmt.Sprintf("%s; sent to %d of %d alert targets", title, sent, targets)))
			}
			return targets, sent
		}
		bg.run("online lookups", feedLoop.Run)
		if appLoop != nil {
			appLoop.Changed = func() { broker.PublishUpdates(); news.Look(ctx); feedLoop.Wake() }
		}
	}
	if appLoop != nil {
		upSet.Apps = appLoop.Refresh
		bg.run("app versions", appLoop.Run)
	}

	// Power (M21, decision 0036): UPSes asked every power.watch; a change scans now.
	powerSources := srcs.Collectors
	if lab != nil {
		labCollectors := sched.Collectors
		powerSources = func(context.Context) ([]collector.Collector, error) { return labCollectors, nil }
	}
	powerSet := api.PowerSetup{PricePerKWh: cfg.Power.PricePerKWh, Currency: cfg.Power.Currency,
		Sources: func(ctx context.Context) int { return countPowerSources(ctx, powerSources) }}
	if every := cfg.Power.WatchEvery(); every > 0 {
		watch := &power.Watch{Sources: powerSources, Every: every, Trigger: sched.Trigger, Log: log}
		bg.run("ups watch", watch.Run)
	}

	bg.run("warranties", assetWatch.Run)
	bg.run("check-ins", checkInWatch.Run)

	authCfg, err := apiAuth(cfg.Server)
	if err != nil {
		return err
	}
	authCfg.Demo = lab != nil
	authCfg.Accounts = st
	authCfg.Tokens = st
	authCfg.Users = st
	authCfg.SignIn, authCfg.Box = st, alerts.Box
	authCfg.Sessions = st
	authCfg.MetricsPublic = cfg.Metrics.Public
	if api.SetupNeeded(ctx, authCfg) {
		where := cfg.Server.BaseURL
		if where == "" {
			where = "http://" + cfg.Server.Listen
		}
		log.Warn("no admin account yet: open the web page and create it (the first visitor does)", "url", where)
	}
	lib, err := gear.Load(gearfiles.FS)
	if err != nil {
		return fmt.Errorf("gear library: %w", err)
	}
	if err := api.LoadOwnGear(ctx, st, lib); err != nil {
		log.Warn("your own gear could not be read", "err", err)
	}
	fp, err := newResolver(cfg, st, lib, log)
	if err != nil {
		return fmt.Errorf("faceplates: %w", err)
	}
	lib.NetBox = func(slug string) *gear.Gear {
		g, _ := gear.FromCatalog(fp.Catalog.BySlug(slug)) // nil when there is none
		return g
	}
	// Opt-in actions (M26, decision 0023): off unless config.yaml turns them
	// on, and updating Rackward itself unless its helper is installed (0164);
	// never in the demo.
	var runner api.ActionRunner
	if lab == nil {
		var files actions.UpgradeFiles // zero: install.sh's
		turnOff := "install.sh --no-allow-upgrades turns it off"
		if os.Getenv(container.Env) != "" { // decision 0168
			files = actions.UpgradeFiles{Container: true, Helper: os.Getenv(container.HelperEnv),
				Request: container.RequestFile(cfg.Storage.Path), Result: container.ResultFile(cfg.Storage.Path)}
			turnOff = updatesEnv + " in the container's settings turned it on"
		}
		r := actions.New(cfg.Actions, actions.Options{Version: version, Log: log, Upgrade: files})
		runner = r
		if st := r.Upgrades().State; st != "" && st != actions.UpgradeOff && cfg.Server.Auth != config.AuthNone {
			log.Warn("any admin can update Rackward to a newer official release (" + turnOff + ")")
		}
		bg.run("upgrade result", func(ctx context.Context) error {
			watchUpgrade(ctx, r.CheckUpgrade, 5*time.Second, logWriter.Record)
			return nil
		})
	}
	handler := api.New(api.Deps{
		Log:     log,
		Store:   st,
		Data:    st,
		Web:     web.Dist(),
		Build:   api.BuildInfo{Version: version, Commit: commit, Date: date},
		Auth:    authCfg,
		Broker:  broker,
		Trigger: sched.Trigger,
		// services.checks: false (M30): the pages say why nothing is checked.
		ChecksOff:   !cfg.Services.ChecksOn(),
		DiscoverOff: !cfg.Services.DiscoverOn(),
		Scan:        sched.Scan,

		Collectors: collectorList,

		Faceplates: fp, Gear: lib,

		Media:         catalog,
		Sources:       sourceSetup,
		Alerts:        alerts,
		AlertSettings: api.AlertSettingsFrom(alerts.Rules, alerts.GroupWait, alerts.RecoveryWait),

		Logs:     st,
		LogSetup: logSetup(cfg, lab != nil, logLoop, syslogErr),
		Audit:    logWriter.Record,

		Home:     homeSet,
		Widgets:  widgetSet,
		Health:   cfg.Health,
		Updates:  upSet,
		Power:    powerSet,
		Assets:   api.AssetsSetup{Changed: assetWatch.Trigger},
		CheckIns: checkInWatch,
		BaseURL:  cfg.Server.BaseURL,
		Actions:  runner,
		Loops:    loops,
	})
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Long enough for a big download over a slow line; the live and camera
		// streams set their own deadline before each write (decision 0131).
		WriteTimeout: 30 * time.Minute,
		BaseContext:  func(net.Listener) context.Context { return ctx },
		ErrorLog:     slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	log.Info("listening", "addr", ln.Addr().String(), "database", cfg.Storage.Path, "auth", cfg.Server.Auth)

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("stopped")
	return nil
}

// background is the server's loops: each one is started again if a bug stops
// it (internal/safe), and runServer waits for all of them.
type background struct {
	ctx context.Context
	log *slog.Logger
	wg  sync.WaitGroup
}

func (b *background) run(name string, loop func(context.Context) error) {
	b.wg.Go(func() { _ = safe.Loop(b.ctx, b.log, name, loop) })
}

// watchUpgrade logs what the upgrade helper said (install.sh
// --allow-upgrades): it writes the result once the new version, or the old one
// put back, is running.
func watchUpgrade(ctx context.Context, check func(time.Time) (string, bool, bool), every time.Duration, record func(model.LogEntry)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if msg, ok, found := check(time.Now()); found {
			e := systemEntry("rackward_upgrade", msg)
			e.Category = model.LogConfig
			if ok {
				e.Outcome = model.OutcomeSuccess
			} else {
				e.Severity, e.Outcome = model.SevError, model.OutcomeFailure
			}
			record(e)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// seedDemoPower says what the demo's UPS, PDU and plug power (M21), once,
// on a demo database that has no feeds yet: as a user would on the Power page.
func seedDemoPower(ctx context.Context, st *store.Store, log *slog.Logger) {
	if err := demo.SeedPower(ctx, st); err != nil {
		log.Warn("demo: power feeds", "err", err)
	}
}

// countPowerSources counts the sources that can read power: UPSes (NUT,
// SNMP), PDUs, plugs and server controllers.
func countPowerSources(ctx context.Context, list func(context.Context) ([]collector.Collector, error)) int {
	cs, err := list(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range cs {
		switch c.Kind() {
		case "nut", "smartplug", "redfish", "ilo", "storwize", "snmp":
			n++
		}
	}
	return n
}

func newLogger(c config.Log, w io.Writer) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(c.Level)) // validated by config
	opts := &slog.HandlerOptions{Level: level}
	if c.Format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}
