package tailscale

// LocalStatus is GET /localapi/v0/status from tailscaled over its Unix socket.
type LocalStatus struct {
	BackendState   string               `json:"BackendState"`
	MagicDNSSuffix string               `json:"MagicDNSSuffix"`
	CurrentTailnet *LocalTailnet        `json:"CurrentTailnet"`
	Self           *LocalPeer           `json:"Self"`
	Peer           map[string]*LocalPeer `json:"Peer"`
	User           map[string]*LocalUser `json:"User"`
}

type LocalTailnet struct {
	Name           string `json:"Name"`
	MagicDNSSuffix string `json:"MagicDNSSuffix"`
}

type LocalUser struct {
	ID          int64  `json:"ID"`
	LoginName   string `json:"LoginName"`
	DisplayName string `json:"DisplayName"`
}

type LocalPeer struct {
	ID             string   `json:"ID"`
	HostName       string   `json:"HostName"`
	DNSName        string   `json:"DNSName"`
	OS             string   `json:"OS"`
	UserID         int64    `json:"UserID"`
	TailscaleIPs   []string `json:"TailscaleIPs"`
	Online         bool     `json:"Online"`
	Active         bool     `json:"Active"`
	ExitNode       bool     `json:"ExitNode"`
	ExitNodeOption bool     `json:"ExitNodeOption"`
	Relay          string   `json:"Relay"`
	CurAddr        string   `json:"CurAddr"`
	LastSeen       string   `json:"LastSeen"`
	Tags           []string `json:"Tags"`
}

// CloudDevices is GET /api/v2/tailnet/{tailnet}/devices from api.tailscale.com.
type CloudDevices struct {
	Devices []CloudDevice `json:"devices"`
}

type CloudDevice struct {
	ID                   string   `json:"id"`
	NodeID               string   `json:"nodeId"`
	Name                 string   `json:"name"`
	Hostname             string   `json:"hostname"`
	OS                   string   `json:"os"`
	ClientVersion        string   `json:"clientVersion"`
	Addresses            []string `json:"addresses"`
	User                 string   `json:"user"`
	LastSeen             string   `json:"lastSeen"`
	ConnectedToControl   bool     `json:"connectedToControl"`
	IsExternal           bool     `json:"isExternal"`
	Tags                 []string `json:"tags"`
}
