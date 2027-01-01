package logs

import (
	"unicode"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/model"
)

type eventClass struct {
	cat model.LogCategory
	sev model.Severity
}

var eventClasses = map[model.EventKind]eventClass{
	model.EventBaseline:     {model.LogSystem, model.SevInfo},
	model.EventDeviceNew:    {model.LogDevice, model.SevNotice},
	model.EventDeviceGone:   {model.LogDevice, model.SevWarning},
	model.EventDeviceBack:   {model.LogDevice, model.SevInfo},
	model.EventDeviceDown:   {model.LogDevice, model.SevWarning},
	model.EventDeviceUp:     {model.LogDevice, model.SevInfo},
	model.EventGuestStarted: {model.LogDevice, model.SevInfo},
	model.EventGuestStopped: {model.LogDevice, model.SevNotice},
	model.EventIPChanged:    {model.LogDevice, model.SevNotice},
	model.EventWiFiRoamed:   {model.LogDevice, model.SevInfo},

	model.EventIPConflict:        {model.LogDevice, model.SevWarning},
	model.EventIPConflictCleared: {model.LogDevice, model.SevInfo},
	model.EventOwnBlocked:        {model.LogDevice, model.SevWarning},
	model.EventOwnUnblocked:      {model.LogDevice, model.SevInfo},
	model.EventExposureNew:       {model.LogConfig, model.SevWarning},
	model.EventExposureGone:      {model.LogConfig, model.SevInfo},
	model.EventBackupFailed:      {model.LogHealth, model.SevWarning},
	model.EventBackupMissing:     {model.LogHealth, model.SevWarning},
	model.EventRestoreTestDue:    {model.LogHealth, model.SevNotice},    // decision 0157
	model.EventVersionChanged:    {model.LogConfig, model.SevNotice},    // an update (M19)
	model.EventConfigChanged:     {model.LogConfig, model.SevNotice},    // a setting changed (M20)
	model.EventWarrantyEnding:    {model.LogHealth, model.SevNotice},    // an asset's warranty (M24)
	model.EventLoginFailures:     {model.LogSecurity, model.SevWarning}, // decision 0081
	model.EventSourceFailing:     {model.LogSystem, model.SevError},     // decision 0122
	model.EventSourceAnswers:     {model.LogSystem, model.SevInfo},
	model.EventUpdateAvailable:   {model.LogConfig, model.SevInfo},
	model.EventSecurityIssue:     {model.LogSecurity, model.SevWarning},

	model.EventLinkUp:    {model.LogPort, model.SevInfo},
	model.EventLinkDown:  {model.LogPort, model.SevWarning},
	model.EventLinkMoved: {model.LogPort, model.SevNotice},
	model.EventPortUp:    {model.LogPort, model.SevInfo},
	model.EventPortDown:  {model.LogPort, model.SevNotice},
	model.EventPortSpeed: {model.LogPort, model.SevInfo}, // a slower speed is raised to warning below

	model.EventPortFlapping: {model.LogPort, model.SevWarning},

	model.EventServiceDown:           {model.LogService, model.SevError},
	model.EventServiceUp:             {model.LogService, model.SevInfo},
	model.EventMediaStageDown:        {model.LogService, model.SevError},
	model.EventMediaStageUp:          {model.LogService, model.SevInfo},
	model.EventMediaRequestStuck:     {model.LogService, model.SevWarning},
	model.EventMediaRequestUnstuck:   {model.LogService, model.SevInfo},
	model.EventMediaRequestAvailable: {model.LogService, model.SevInfo},

	model.EventHealthDegraded: {model.LogHealth, model.SevError},
	model.EventHealthWarning:  {model.LogHealth, model.SevWarning},
	model.EventHealthOK:       {model.LogHealth, model.SevInfo},
	model.EventUPSOnBattery:   {model.LogHealth, model.SevError}, // a power cut (M21)
	model.EventUPSOnMains:     {model.LogHealth, model.SevInfo},
	model.EventUPSLowBattery:  {model.LogHealth, model.SevCritical},
	model.EventUPSBatteryOK:   {model.LogHealth, model.SevInfo},

	model.EventDeviceAdded:   {model.LogConfig, model.SevInfo},
	model.EventDeviceRemoved: {model.LogConfig, model.SevInfo},
	model.EventLinkAdded:     {model.LogConfig, model.SevInfo},
	model.EventLinkRemoved:   {model.LogConfig, model.SevInfo},
}

// FromEvent is the log entry that mirrors a stored event.
func FromEvent(e model.Event) model.LogEntry {
	c, ok := eventClasses[e.Kind]
	if !ok {
		c = eventClass{model.LogSystem, model.SevInfo}
	}
	out := model.LogEntry{TS: e.TS, Origin: model.OriginRackward, Category: c.cat, Action: string(e.Kind), Severity: c.sev,
		DeviceID: e.DeviceID, App: "rackward", Message: Sentence(e.Summary), EventID: e.ID, Subject: e.Subject}
	switch {
	case e.LinkID != "":
		out.Subject = first(out.Subject, "link:"+e.LinkID)
	case e.ServiceID != "":
		out.Subject = first(out.Subject, "service:"+e.ServiceID)
	}
	if e.Kind == model.EventPortSpeed && num(e.After["speed_mbps"]) < num(e.Before["speed_mbps"]) {
		out.Severity = model.SevWarning
		out.Action = "port_slower"
	}
	if len(e.Before) > 0 || len(e.After) > 0 {
		out.Attrs = map[string]any{}
		if len(e.Before) > 0 {
			out.Attrs["before"] = e.Before
		}
		if len(e.After) > 0 {
			out.Attrs["after"] = e.After
		}
	}
	return out
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return 0
}

// Sentence capitalises the first letter ("port up: …" → "Port up: …").
func Sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || !unicode.IsLower(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
