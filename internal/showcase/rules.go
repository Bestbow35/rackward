package showcase

// What becomes of every text the UI gets (decision 0132). A field that has no
// rule is left out: a new one stays hidden until somebody decides here, and
// TestEveryFieldIsDecided names it.

type class uint8

const (
	isDrop   class = iota // left out
	isKeep                // Rackward's own words, times, figures, products
	isModel               // a maker or model: kept, or left out with Options.Models off
	isName                // a device
	isOwn                 // what people named: numbered by its noun
	isText                // a sentence Rackward wrote, with names and addresses in it
	isLead                // the same, cut where another program's words begin (": ")
	isSaid                // another program's words
	isAddr                // an address, a range, a network
	isMac                 // a hardware address
	isSerial              // a serial number
	isLink                // a web address people don't read
	isPlace               // a web address, or host and port, that is shown
	isHost                // a domain or host name
	isId                  // an inventory ID
	isKey                 // a key only the program reads
	isPort                // a port's or interface's name
	isPath                // a folder
	isTitle               // a film, a series, an album
	isValue               // a figure on a card
	isIcon                // a picture's address: only the ones built in
	isInHere              // a link inside Rackward
	isFixed               // always the noun
	isRackU               // "Rack · U12"
	isLabel               // what a figure on a card is called: Rackward's own word, or typed by the owner
	isImage               // a container image: its own name, not whose it is
	isAny                 // could be any of these: found out by its looks
)

type rule struct {
	is   class
	noun string
}

var (
	rKeep  = rule{is: isKeep}
	rModel = rule{is: isModel}
	rName  = rule{is: isName}
	rText  = rule{is: isText}
	rAddr  = rule{is: isAddr}
	rKey   = rule{is: isKey}
	rID    = rule{is: isId}
	rPort  = rule{is: isPort}
	rPath  = rule{is: isPath}
	rTitle = rule{is: isTitle}
	rAny   = rule{is: isAny}
	rDrop  = rule{is: isDrop}
	rValue = rule{is: isValue}
	rSaid  = rule{is: isSaid}
)

func named(noun string) rule { return rule{is: isOwn, noun: noun} }

// same gives several keys one rule.
func same(m map[string]rule, r rule, keys ...string) {
	for _, k := range keys {
		m[k] = r
	}
}

// rules is looked up from the narrowest to the widest: "route:parent.key",
// "parent.key", "route:key", "key". A route in open is public as a whole.
var rules = func() map[string]rule {
	m := map[string]rule{}
	same(m, rKeep,
		// what things are
		"kind", "reported_kind", "kinds", "status", "state", "role", "type", "level", "severity", "protocol", "use", "band", "quality", "basis",
		"material", "materials", "color", "colors", "color_style", "layout", "side", "depth", "media", "preset", "look", "order", "gear",
		"format", "tone", "stage", "stages", "result", "unit", "units", "window", "mode", "by", "matched_by", "matched", "health", "from",
		"category", "categories", "currency", "style", "header_style", "status_style", "card_size", "card_blur", "wallpaper", "bg_scope",
		"target_kind", "address_kind", "device_kind", "guest_kind", "kind_label", "proxy_label", "topic", "topic_label", "eol_state",
		"warranty", "smart", "fs", "blocking", "flags", "test_result", "function", "severities", "arch", "tag", "slug", "socket",
		"icons", "help", "missing", "nav", "default_page", "rule_kind", "name_pattern", "swos", "early_of", "guest_status", "icon_choice",
		"racks.form", "items.mount", "items.across", "items.cols", "items.edge", // a media box, and how its gear sits
		"width", "fit", "align", "size", "columns", "content", "manual_fields", "volume", "volume_size", "used", "errors", "progress", "anchor", "ignored",
		// versions and what is said about them in public
		"version", "latest", "fixed", "os", "host_os", "os_version", "product", "notes",
		// times
		"ts", "at", "now", "since", "today", "date", "hour", "start", "end", "due_at", "last_ts", "last_run", "next_run", "last_success",
		"last_scrub", "last_checked", "last_cycle", "last_seen", "first_seen", "read_at", "tried_at", "ended_at", "started_at", "started", "checked",
		"checked_at", "created_at", "updated_at", "opened_at", "cleared_at", "resolved_at", "recovered_at", "sent_at", "reviewed_at",
		"requested_at", "available_at", "base_at", "commit_date", "not_after", "not_before", "expires", "until", "warranty_until", "eol",
		"purchased", "replaced", "removed_at", "schedule", "last_status", "last_detail", "uptime", "max_age", "full_at", "full_in", "full_why",
	)
	same(m, rModel, "vendor", "manufacturer", "model", "model_name", "model_code", "part", "part_number", "sku", "input", "hint_file")
	same(m, rName, "device_name", "host_name", "router_name", "switch_name", "remote_name", "peer_name", "ap_name", "hostname", "reported_name",
		"system_name", "host", "node", "suppressed_by_name")
	same(m, rID, "id", "device_id", "host_id", "host_device_id", "router_id", "proxy_id", "peer_id", "ap_id", "parent_id", "link_id", "ap",
		"unit_id", "area_id")
	same(m, rKey, "key", "keys", "tile", "members", "subject", "feed", "via", "ups", "cause", "suppressed_by", "group_key", "dedupe")
	same(m, rText, "summary", "reasons", "reason", "evidence", "detail", "text", "why", "what", "label", "hint", "problem", "warning", "off", "missing_text",
		"scan", "sub", "note")
	same(m, rAddr, "ip", "ips", "mgmt_ip", "address", "addresses", "cidr", "subnet", "subnets", "gateway", "next_free", "self", "int_ip",
		"target_ip", "peer", "endpoint", "dhcp_start", "dhcp_end", "upstreams", "allowed_ips", "ext_ip")
	same(m, rule{is: isMac}, "mac", "macs", "bssid")
	same(m, rule{is: isSerial}, "serial", "serials", "asset_tag")
	same(m, rule{is: isLink}, "url", "link", "manager_url", "public_url")
	same(m, rule{is: isPlace}, "backend", "target", "server")
	same(m, rPort, "interface", "iface", "bond", "bond_parent", "bridge", "aliases", "display", "a_port", "b_port", "ext_port", "int_port",
		"peer_port", "rack_port", "port", "extra", "outlet", "tunnel")
	same(m, rPath, "path", "download_path", "manager_path", "areas", "volume_path")
	same(m, rule{is: isIcon}, "icon", "icon_dark", "icon_url", "icon_light")
	same(m, rule{is: isInHere}, "href")
	same(m, named("source"), "source", "sources", "origin", "system")
	same(m, named("App"), "app", "stage_app", "to", "manager", "plex", "arrs", "app_name", "service", "proxy")
	m["detail.queues"] = named("Queue") // a printer's, as people named them
	same(m, named("storage"), "dest", "storage", "store", "repository", "datastore")
	same(m, named("pool"), "pool", "pools")
	same(m, named("Wi-Fi"), "ssid", "ssids")
	same(m, named("Network"), "network", "vlan_name")
	same(m, named("Rack"), "rack")
	same(m, named("person"), "user", "username", "requested_by", "created_by", "updated_by", "owner")
	m["name"] = named("Item")
	m["title"] = rTitle
	m["value"] = rValue
	m["issuer"] = rKeep
	m["location"] = rule{is: isRackU, noun: "Place"}
	m["exit"] = rAny
	m["where"] = rAny
	m["tabs"], m["tab"] = named("Tab"), named("Tab")
	m["group"], m["groups"], m["parent"] = named("Group"), named("Group"), named("Group")

	// the map
	same(m, rName, "nodes.name", "bmc.name", "bmc_of.name", "devices.name", "untracked.name", "switches.name", "guests.name", "choices.name", "no_ups.name",
		"meters.name", "clients.name", "unchecked.name", "devices/{id}/ports:name")
	m["wifi_groups.name"] = named("Wi-Fi group")
	same(m, rPort, "a.label", "b.label", "local.label", "remote.label", "ports.label", "ports.name", "ports.title", "groups.label", "layout.label",
		"end.port", "hops.port")
	m["jacks.jack"], m["jacks.floor"] = named("Jack"), named("Floor")
	m["evidence"] = rText
	same(m, rDrop, "before.name", "after.ip", "before.ip")
	m["events:summary"] = rText

	// racks: an item goes by its device, or by what it is
	m["racks.name"] = named("Rack")
	m["racks:items.label"] = named("Item")
	m["rooms.name"], m["rooms.group"] = named("Room"), named("Group")
	m["items.spot"] = rDrop // what somebody typed about their home
	m["racks:cables.label"] = named("Cable")
	m["racks:parts"] = rKeep

	// a model, as the catalog has it: public
	for _, p := range []string{"match", "layout", "dom", "catalog"} {
		m[p+".name"], m[p+".model"], m[p+".vendor"] = rModel, rModel, rModel
	}
	same(m, rKeep, "match.slug", "layout.name", "faceplate.source", "links.source", "unattached.source", "parts.source", "agent", "calls", "catalog.repo", "catalog.commit",
		"catalog.generated_by", "catalog.unifi_url", "catalog.unifi_version", "faceplates:source", "levels.name", "topics.id", "topics.label", "topics.name",
		"categories.id", "categories.label", "categories.name")

	// Home
	m["tiles.name"] = named("App")
	m["tiles.category"], m["home:groups.name"], m["groups.icon"] = named("Group"), named("Group"), rKeep
	m["home:categories"] = named("Group")
	m["layouts.name"], m["layouts.slug"], m["home:layout"] = named("Layout"), rKey, rKey
	m["look.title"] = rule{is: isFixed, noun: "Homelab"}
	m["look.target"] = rKeep
	m["tiles.icon_key"], m["tiles.icon_hash"] = rDrop, rDrop
	m["tiles.address"], m["also.url"], m["also.label"] = rule{is: isPlace}, rule{is: isLink}, rText
	m["guest.host"] = rName
	m["widgets.name"], m["widget.name"] = rKeep, rKeep
	m["widgets.error"] = rSaid
	same(m, rule{is: isLabel}, "blocks.label", "facts.label", "stats.label", "value.label")
	m["value.place"], m["value.zone"], m["value.link"], m["value.src"] = rule{is: isFixed, noun: "Hometown"}, rKeep, rDrop, rDrop
	m["value.name"], m["value.sub"], m["value.text"], m["days.text"] = named("Item"), rValue, rValue, rValue
	m["bookmarks.name"], m["bookmarks.abbr"] = named("Link"), rDrop
	m["info.text"] = rDrop
	m["blocks.key"], m["facts.key"] = rKeep, rKeep

	// problems: Rackward's own are sentences, an app's message is the app's
	m["attention.title"], m["problems.title"], m["attention.text"], m["problems.text"] = rText, rText, rText, rText
	m["attention.where"], m["problems.where"] = rAny, rAny

	// media
	m["apps.name"] = named("App")
	m["issues.message"], m["issues.source"] = rSaid, rKeep
	m["requests.reason"], m["requests.detail"] = rule{is: isLead}, rule{is: isLead}
	m["edges.from"], m["edges.to"], m["edges.detail"] = named("App"), named("App"), rText
	m["sections.title"], m["sections.id"], m["comparisons.sections"], m["sections.name"] = named("Library"), rKey, named("Library"), named("Library")
	m["picks.key"], m["picks.why"] = rKey, rText
	m["areas.name"], m["areas.path"] = rPath, rPath
	for _, k := range []string{"movies", "tv", "music", "books", "downloads"} {
		m["apps."+k] = rPath
	}
	same(m, rPath, "mounts.source", "mounts.target")

	// services, health, backups, updates
	m["services.name"], m["unchecked.reason"] = named("Service"), rText
	m["service_name"], m["removed.name"] = named("Service"), named("Service")
	m["bars.start"] = rKeep
	m["health:items.name"], m["health:items.summary"] = rAny, rText
	m["health:detail.serial"] = rule{is: isSerial}
	m["health:detail.guest"], m["health:detail.dev"], m["health:detail.fs_name"] = rKeep, rKeep, rKeep
	m["health:detail.address"], m["health:detail.interface"] = rAddr, rPort
	m["jobs.id"], m["jobs.name"], m["jobs.targets"], m["job"] = rKey, rText, rPath, rKey
	m["backups:items.name"], m["backups:items.target"], m["backups:others.name"], m["backups:others.target"] = rAny, rPath, rAny, rPath
	m["exclude"] = rDrop
	m["check_ins.name"], m["restores.name"] = rAny, rAny // often a device's own name, which can be ordinary words ("nas-01")
	same(m, rKeep, "check_ins.every_min", "check_ins.late_min", "check_ins.created", "check_ins.last_at", "check_ins.last_ok",
		"restores.tested", "restores.due")
	m["restores.by"], m["restores.note"], m["check_ins.id"] = rDrop, rDrop, rKeep
	m["updates:items.name"], m["updates:recent.subject"] = named("App"), rKey
	m["unread.name"], m["unread.error"] = named("App"), rText
	// Folders, projects and namespaces are often the owner's own words: the steps stay general.
	same(m, rDrop, "install.dir", "install.files", "install.project", "install.service", "install.namespace", "install.workload", "install.container",
		"install.release")
	m["install.k3s"] = rKeep
	m["updates:items.url"], m["cves.id"], m["cves.summary"] = rKeep, rKeep, rKeep
	m["after.name"], m["before.version"], m["after.version"] = named("App"), rKeep, rKeep

	// a private network's machines: a phone's name is often its owner's
	m["machines.name"], m["machines.hostname"], m["machines.owner"], m["machines.tags"] = rName, rName, named("person"), rDrop
	m["machines.routes"], m["machines.waiting"], m["private.label"] = rAddr, rAddr, rText
	same(m, rKeep, "machines.key_expires")

	// what CrowdSec blocks
	m["blocked.value"], m["blocked.scenario"], m["causes.scenario"], m["lists.scenario"] = rAddr, rText, rText, named("List")
	same(m, rKeep, "blocked.id", "blocked.scope")

	// addresses, domains, what the internet reaches
	m["subnets.name"], m["vlans.name"], m["networks.name"], m["networks.parent"] = named("Network"), named("Network"), named("Network"), rPort
	m["ipam:pools.start"], m["ipam:pools.end"], m["ipam:free.start"], m["ipam:free.end"] = rAddr, rAddr, rAddr, rAddr
	m["ipam:subnets.sources"], m["ipam:subnets.also"], m["ipam:subnets.reported"] = rText, rText, named("Network")
	m["ipam:record.name"], m["ipam:record.match"] = named("Item"), rKeep
	m["ipam:record.description"], m["ipam:record.contact"], m["ipam:record.updated_by"] = rDrop, rDrop, rDrop
	m["forwards.name"], m["forwards.source"] = named("Forward"), named("source")
	m["routes.host"], m["exposure:items.host"] = rule{is: isHost}, rule{is: isHost}
	m["exposure:items.label"], m["exposure:chain.label"], m["routes:chain.label"] = rText, rText, rText
	m["routes.name"] = named("Tunnel")
	m["routes.login"], m["exposure:items.login"], m["routes.protocol"] = rKeep, rKeep, rKeep
	m["chain.detail"], m["exposure:items.via"], m["exposure:off"] = rAny, rText, rText
	m["exposure:accepted.note"], m["exposure:accepted.by"] = rDrop, rDrop
	m["health:accepted.note"], m["health:accepted.by"], m["health:was"] = rDrop, rDrop, rKeep
	m["conflicts.reason"] = rText
	m["records.name"], m["records.value"] = rule{is: isHost}, rAddr
	m["guest_id"], m["image"] = rAny, rule{is: isImage}
	same(m, rDrop, "image_digest", "hash", "config", "sections", "description")
	m["events:after.error"], m["events:after.failed"] = rSaid, rText
	m["warned_for"], m["provider"], m["value.hours"], m["value.wind"] = rKeep, rKeep, rValue, rValue

	// power
	m["ups.name"], m["power:name"] = named("UPS"), rName
	m["power:racks.name"] = named("Rack")
	m["ups.clients"], m["shutdown.targets"] = rName, rName
	m["power:source"], m["power:via"] = named("source"), rText

	// alerts: what is sent where
	m["alerts:targets.name"], m["alerts:rules.name"], m["alerts:rule"], m["alerts:notify"] = named("Target"), named("Rule"), named("Rule"), named("Target")
	m["alerts:incidents.title"], m["alerts:incidents.cause"], m["alerts:alerts.summary"] = rText, rText, rText
	m["alerts:incidents.acked_by"] = rDrop
	m["notifications.target"], m["notifications.title"], m["notifications.body"], m["notifications.error"] = named("Target"), rText, rDrop, rSaid
	m["tests.target"], m["tests.title"], m["tests.body"], m["tests.error"] = named("Target"), rText, rDrop, rSaid
	m["targets.service"], m["targets.url"], m["targets.redacted"] = rKeep, rDrop, rDrop
	m["alerts:service"], m["alerts:device"] = rDrop, rDrop

	// assets
	m["assets:items.name"], m["assets:bins.name"], m["assets:locations.name"] = named("Item"), named("Box"), named("Place")
	m["assets:bin"], m["seller"] = named("Box"), named("Shop")
	m["assets:items.notes"], m["assets:notes"] = rDrop, rDrop
	m["order_number"], m["invoice"] = rDrop, rDrop
	m["eol_accepted.note"], m["eol_accepted.by"] = rDrop, rDrop
	m["eol_accepted.for"], m["eol_accepted.review"], m["eol_lapsed"] = rKeep, rKeep, rKeep
	return m
}()

// open are the routes that answer the same for everybody: hardware as its makers sell it.
var open = map[string]bool{"gear": true}

// zeroed are figures that say where somebody lives.
var zeroed = map[string]bool{"latitude": true, "longitude": true, "lat": true, "lon": true, "lng": true}
