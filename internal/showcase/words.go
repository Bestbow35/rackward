package showcase

// plainWords identify nobody: what networks, storage, folders and things are
// commonly called. A name made only of them (and of products, makers and
// models) stays as it is: "Guest", "local-zfs", "NFS_BackUp", "TV Shows".
// Words for a place in somebody's house are left out on purpose.
const plainWords = `
	lan wan vlan vpn dmz iot guest guests mgmt management admin oob core infra infrastructure default trusted untrusted
	server servers client clients network networks subnet internet uplink trunk native voip cameras security printers
	wireguard openvpn tailscale zerotier ipsec tun tap wg bridge gateway dns dhcp ntp proxy tunnel port ports
	http https tcp udp ssh smb nfs iscsi ftp sftp rdp vnc snmp api web webui ui app apps service services website
	pool tank data storage store local lvm thin zfs zpool rpool boot root rootfs main cache flash array vol volume volumes volume1
	volume2 dataset datasets share shares disk disks ssd hdd nvme sas sata fast slow big mnt media mount mounts srv opt var home0
	etc usr tmp dev config configs appdata docker containers container vm vms ct lxc kvm qemu guestfs iso isos images image vztmpl
	template templates snippets backup backups back up snapshot snapshots replication sync cloud offsite archive archives
	movies movie films film tv shows show series anime kids music audio audiobooks audiobook books book ebooks comics podcasts
	photos pictures videos video documents downloads download torrents torrent usenet complete incomplete completed temp
	tvshows radarr sonarr lidarr readarr
	games game software misc other public private shared users
	homelab lab infrastructure network monitoring media downloads productivity home iot files photos development
	overview general dashboard links bookmarks tools utilities system systems social news work docs documentation wiki
	calendar weather status glance at a needs attention coming clock search notes and the of on my in to for
	rack shelf panel patch blank cable management ups pdu battery kvm console drawer fan computer switch router ap nas
	server storage device unmanaged hardware spare spares cables parts drawer box bin closet basement
	wifi wi fi ghz ethernet eth sfp qsfp rj45 poe copper fiber dac bond lag nic bmc idrac ilo ipmi
	telegram discord slack email ntfy gotify pushover webhook logger matrix teams signal
	scan manual config ui demo release online file files source scrape docs unknown none auto
	custom format id sonarr radarr
	firmware os operating controller hub agent exporter node
	amazon ebay newegg shop store
	ac vac vdc usb usbc hdmi vga dvi displayport dp esata ps2 microsd sd com lpt serial mouse keyboard mic line audio video display in out
	otg con hid rps pwr power reset aux atx acp ioioi relay module card controller smartslot io i o e gig br optional daughter supply slot
	slots sfp28 qsfp28 pcie combo earth ground antenna phone fax dsl bnc spdif optical alarm sensor input output sync nmi uid emm lcc iom
	expansion node primary secondary main left right top bottom front rear side internet uplink link act led leds button
	www mail smtp imap auth sso id login remote connect cdn static assets git code status
	`

// labelWords are what the figures on Home's cards are called where no widget
// says it (internal/api). Anything else was typed by the owner.
const labelWords = `
	agenda month needs attention up down update version leases running failing stalled errored completed downloading getting details
	warmest used free queue problems requests indexers libraries playing processed processing episodes movies missing subtitles files
	failed today hours tracks artists albums authors books series shows on disk handled alerts problem problems
`

// valueWords are the words a figure on a card may hold besides digits.
const valueWords = `
	b kb mb gb tb pb kib mib gib tib bit kbit mbit gbit bps kbps mbps gbps s ms us min mins h hr d day days hour hours minute minutes
	second seconds week weeks month months year years ago now today tomorrow yesterday
	w kw wh kwh v a va hz mhz ghz rpm c f km mph kmh mm cm m percent
	up down online offline enabled disabled on off yes no true false ok idle active inactive paused running stopped connected
	disconnected healthy unhealthy degraded warning error errors failed success pending queued queue done finished ready
	open closed armed disarmed locked unlocked normal low high medium critical
	jan feb mar apr may jun jul aug sep oct nov dec january february march april june july august september october november december
	mon tue wed thu fri sat sun monday tuesday wednesday thursday friday saturday sunday am pm
	paused direct stream streaming transcoding transcode copy remux session sessions
	sky clear sunny cloudy partly mostly overcast rain rainy showers drizzle snow snowy sleet hail fog foggy mist thunder thunderstorm
	thunderstorms storm windy wind light heavy moderate freezing with slight chance feels like humidity and of to in
	digital physical release cinemas cinema premiere finale season episode special airing aired air
	movie movies series show shows episodes albums artists songs tracks books users streams playing download upload
	`
