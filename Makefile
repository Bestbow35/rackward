# Rackward — build with the local Go toolchain and local Node.

GO      ?= go
BINARY  ?= rackward
CONFIG  ?= config.yaml

# The version a build carries is the VERSION file's (the release workflow passes the tag instead);
# the commit says exactly which source it was ("-dirty": with uncommitted changes).
VERSION ?= v$(shell cat VERSION)
COMMIT  ?= $(shell git describe --always --dirty --exclude '*' 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.DEFAULT_GOAL := build
.PHONY: build web web-dev test test-race test-race-api test-race-store test-race-rest lint vet fmt dev demo dist clean help gate gate-snmp map-check ports-check fixtures check-fixtures catalog icons widgets-doc \
	notices check-notices vuln vuln-go vuln-web upgrade-fixture

# NetBox devicetype-library commit the embedded port catalog is built from (decision 0003).
# Bump deliberately (at least once per release), then run `make catalog` and commit the result.
CATALOG_REF ?= 87aa47037687e5d9efa192f6fec44759c13788d2

# homarr-labs/dashboard-icons commit the bundled app icons come from (decision 0065, Apache-2.0).
# Bump deliberately, then run `make icons` and commit internal/icons/bundled.
ICONS_REF ?= a3b1928ca23eb004d33577c7473474aeb0d58bef
ICONS_TMP ?= $(or $(TMPDIR),/tmp)/rackward-icons

## build: build the web UI and a single static binary (./rackward)
build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BINARY) ./cmd/rackward

## web: build the React app into web/dist (embedded by go:embed); local Node + npm
web:
	cd web && npm ci --no-audit --no-fund && npm run build

## dist: release files in dist/ — static binaries for linux amd64 + arm64, the install scripts,
##       the systemd unit, CHANGELOG.md, LICENSE, THIRD_PARTY_NOTICES.txt and SHA256SUMS
##       (the release workflow uploads exactly these)
DIST_ARCHES ?= amd64 arm64
dist: web
	rm -rf dist && mkdir -p dist
	for a in $(DIST_ARCHES); do \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$a $(GO) build -trimpath -ldflags '$(LDFLAGS)' \
			-o dist/rackward-linux-$$a ./cmd/rackward || exit 1; \
	done
	cp deploy/install.sh deploy/proxmox-lxc.sh deploy/rackward.service CHANGELOG.md LICENSE THIRD_PARTY_NOTICES.txt dist/
	cd dist && sha256sum rackward-linux-* install.sh proxmox-lxc.sh rackward.service CHANGELOG.md \
		LICENSE THIRD_PARTY_NOTICES.txt > SHA256SUMS

## notices: rewrite THIRD_PARTY_NOTICES.txt, the licenses of the software built into the binary
##          (after adding or updating a dependency; needs web/node_modules; the output is committed)
notices:
	$(GO) run ./tools/notices

## check-notices: fail if THIRD_PARTY_NOTICES.txt doesn't match the dependencies
check-notices:
	$(GO) run ./tools/notices -check

# The scanner's version: bump it deliberately, like the other pins.
GOVULNCHECK ?= v1.10.0

## vuln: scan the Go modules and web packages for known vulnerabilities (needs network)
vuln: vuln-go vuln-web

vuln-go:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK) ./...

vuln-web:
	cd web && npm audit

## demo: run the built-in fake lab on http://127.0.0.1:8080 (no config, no login)
demo: build
	./$(BINARY) serve --demo

## web-dev: Vite dev server with hot reload on :5173, proxying /api to `make dev` (:8080)
web-dev:
	cd web && npm run dev

## test: run all Go tests
test:
	$(GO) test ./...

## web-test: the React app's unit tests (layout maths); needs `make web` once for node_modules
web-test:
	cd web && npm test

## test-race: run tests with the race detector (needs a C compiler); Go's 10-minute limit
##            per package is too short for internal/api on the CI runner
test-race: test-race-api test-race-store test-race-rest

## test-race-api, -store, -rest: the same in three parts, for CI to run side by side
test-race-api test-race-store:
	CGO_ENABLED=1 $(GO) test -race -timeout 30m ./internal/$(@:test-race-%=%)
test-race-rest:
	CGO_ENABLED=1 $(GO) test -race -timeout 30m $$($(GO) list ./... | grep -vE '/internal/(api|store)$$')

## lint: golangci-lint (see .golangci.yml)
lint:
	golangci-lint run ./...

## vet: go vet
vet:
	$(GO) vet ./...

## fmt: format all Go code
fmt:
	$(GO) fmt ./...

## dev: run the server against $(CONFIG), loading secrets from lab/secrets.env if present.
##      For UI work also run `make web-dev` and open http://localhost:5173
dev: web
	@set -a; [ -f lab/secrets.env ] && . ./lab/secrets.env; set +a; \
		$(GO) run ./cmd/rackward serve -config $(CONFIG)

## gate: the M1 gate against the live lab — run every collector, save the
##       snapshots (lab/snapshots/) and links (lab/links.json), grade them
##       against lab/expected-topology.yaml. All of it stays in gitignored lab/.
gate: build
	@set -a; [ -f lab/secrets.env ] && . ./lab/secrets.env; set +a; \
		./$(BINARY) links -config $(CONFIG) -save lab/snapshots && \
		./$(BINARY) links -snapshots lab/snapshots -json > lab/links.json
	$(GO) test ./internal/gate -run 'TestLabGate' -count=1 -v

## gate-snmp: the M8 check — the same gate with the MikroTik switch read over SNMP alone
##            (SNMP_CONFIG: config.yaml with its swos source off and its snmp source on).
SNMP_CONFIG ?= lab/config-snmp.yaml
gate-snmp: build
	@set -a; [ -f lab/secrets.env ] && . ./lab/secrets.env; set +a; \
		./$(BINARY) links -config $(SNMP_CONFIG) -save lab/snapshots-snmp && \
		./$(BINARY) links -snapshots lab/snapshots-snmp -json > lab/links-snmp.json
	RACKWARD_GATE_LINKS=../../lab/links-snmp.json $(GO) test ./internal/gate -run 'TestLabGate' -count=1 -v

## map-check: grade the map a running `rackward serve` shows (M3) against lab/expected-topology.yaml.
##            RACKWARD_MAP_URL (default http://127.0.0.1:8080), RACKWARD_MAP_PASSWORD for auth: password
map-check:
	RACKWARD_MAP_URL=$${RACKWARD_MAP_URL:-http://127.0.0.1:8080} \
		$(GO) test ./internal/gate -run 'TestLabMap' -count=1 -v

## ports-check: check the faceplates and port pages a running `rackward serve` shows (M4) against
##              lab/expected-topology.yaml. Same env vars as map-check.
ports-check:
	RACKWARD_MAP_URL=$${RACKWARD_MAP_URL:-http://127.0.0.1:8080} \
		$(GO) test ./internal/gate -run 'TestLabPorts' -count=1 -v

## catalog: regenerate the embedded port catalog at CATALOG_REF (needs git + network; output is committed)
catalog:
	$(GO) run ./internal/faceplate/catalog/gen -ref $(CATALOG_REF)

## icons: regenerate internal/icons/bundled at ICONS_REF, only the recognised apps' icons (needs git + network; committed)
icons:
	rm -rf $(ICONS_TMP) && git init -q $(ICONS_TMP)
	git -C $(ICONS_TMP) fetch -q --depth 1 --filter=blob:none https://github.com/homarr-labs/dashboard-icons $(ICONS_REF)
	git -C $(ICONS_TMP) checkout -q FETCH_HEAD -- metadata.json
	$(GO) run ./tools/icons -src $(ICONS_TMP) -paths > $(ICONS_TMP)/want.txt
	git -C $(ICONS_TMP) ls-tree -r --name-only FETCH_HEAD | grep -Fxf - $(ICONS_TMP)/want.txt > $(ICONS_TMP)/have.txt
	git -C $(ICONS_TMP) checkout -q FETCH_HEAD -- $$(cat $(ICONS_TMP)/have.txt)
	$(GO) run ./tools/icons -src $(ICONS_TMP)
	rm -rf $(ICONS_TMP)

## widgets-doc: regenerate docs/widgets.md from the widget catalog (a test fails when it's out of date)
widgets-doc:
	$(GO) run ./tools/widgetsdoc > docs/widgets.md

## fixtures: scrub raw lab captures (testdata/*/raw/lab, gitignored) into committed fixtures
fixtures:
	$(GO) run ./tools/scrub -kind swos    -in testdata/swos/raw/lab    -out testdata/swos/2.18
	$(GO) run ./tools/scrub -kind proxmox -in testdata/proxmox/raw/lab -out testdata/proxmox/9.2
	$(GO) run ./tools/scrub -kind unifi   -in testdata/unifi/raw/lab   -out testdata/unifi/unifi-os
	$(GO) run ./tools/scrub -kind openwrt -in testdata/openwrt/raw/lab -out testdata/openwrt/24.10
	$(GO) run ./tools/scrub -key lab/expected-topology.yaml -out testdata/gate/expected-topology.yaml
	$(GO) run ./tools/scrub -check testdata

## check-fixtures: grep every committed fixture for real values (needs lab/scrub-map.json)
check-fixtures:
	$(GO) run ./tools/scrub -check testdata

## upgrade-fixture: at each release, save this version's demo database for the upgrade test
##                  (testdata/store/synthetic-releases/README.md); commit the file with the release
UPGRADE_FIXTURE ?= testdata/store/synthetic-releases/$(VERSION).db.gz
upgrade-fixture: build
	@command -v sqlite3 >/dev/null || { echo "upgrade-fixture needs the sqlite3 command"; exit 1; }
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
		echo "running the demo lab for 100 s ..." && \
		{ timeout -s INT 100 ./$(BINARY) serve --demo -listen 127.0.0.1:0 -data "$$tmp/data" >"$$tmp/log" 2>&1; \
		  [ $$? -eq 124 ] || { cat "$$tmp/log"; exit 1; }; } && \
		sqlite3 "$$tmp/data/rackward.db" "VACUUM INTO '$$tmp/fixture.db'" && \
		gzip -9 -n -c "$$tmp/fixture.db" > $(UPGRADE_FIXTURE) && \
		echo "wrote $(UPGRADE_FIXTURE)"

## clean: remove build output (keeps web/dist/.gitkeep)
clean:
	rm -f $(BINARY)
	find web/dist -mindepth 1 ! -name .gitkeep -delete 2>/dev/null || true

## help: list targets
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## /  /'
