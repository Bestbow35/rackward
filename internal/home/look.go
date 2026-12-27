package home

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// SettingLook is the UI setting (store ui_setting) holding Home's Look as JSON
// (M36, decision 0072).
const SettingLook = "home_look"

// Look is Home's layout and appearance (Homepage's settings.yaml, set in the
// UI). The zero value is Rackward's own look; Defaults fills it in.
type Look struct {
	// Title is the page's title ("" = Home).
	Title string `json:"title" yaml:"title"`
	// Tabs, in order ([] = no tabs). A group shows on its tab, or on every tab
	// when it has none (Homepage's rule).
	Tabs []string `json:"tabs" yaml:"tabs"`
	// Target: cards and bookmarks open in a new tab (_blank) or this one (_self).
	Target string `json:"target" yaml:"target"`
	// Status: a card's status as a dot, as text, or off.
	Status string `json:"status" yaml:"status"`
	// Stats: a card shows its latency and 24 h uptime.
	Stats bool `json:"stats" yaml:"stats"`
	// Live: cards show what Rackward already holds about them (disk, backup,
	// version, an app's queue…); Problems: and what needs looking at (decision 0101).
	Live     bool `json:"live" yaml:"live"`
	Problems bool `json:"problems" yaml:"problems"`
	// Pages: the line under the title also says what the Exposure, Domains and Assets pages want looked at (decision 0141).
	Pages bool `json:"pages" yaml:"pages"`
	// The lines under a card's name (decision 0104): its address, its
	// device's name, a guest's line ("LXC running on …") and its
	// description. A card can choose for itself (store.CardShow). All on by
	// default, so a page saved before them looks the same.
	ShowAddress     bool `json:"show_address" yaml:"show_address"`
	ShowDevice      bool `json:"show_device" yaml:"show_device"`
	ShowGuest       bool `json:"show_guest" yaml:"show_guest"`
	ShowDescription bool `json:"show_description" yaml:"show_description"`
	// EqualHeights: every row of a group is as tall as the group's tallest
	// card (grid-auto-rows: 1fr). Cards in one row line up without it; this
	// can leave empty space in shorter cards (decision 0103).
	EqualHeights bool `json:"equal_heights" yaml:"equal_heights"`
	// FullWidth: the page uses the whole window.
	FullWidth bool `json:"full_width" yaml:"full_width"`
	// MaxGroupColumns: column groups side by side, at most (1–8).
	MaxGroupColumns int `json:"max_group_columns" yaml:"max_group_columns"`
	// Background filters (the image itself is uploaded: store.home_background):
	// blur in px (0–20), saturation and brightness in % (0–200), opacity of
	// the image in % (0–100).
	BgBlur       int `json:"bg_blur" yaml:"bg_blur"`
	BgSaturate   int `json:"bg_saturate" yaml:"bg_saturate"`
	BgBrightness int `json:"bg_brightness" yaml:"bg_brightness"`
	BgOpacity    int `json:"bg_opacity" yaml:"bg_opacity"`
	// CardBlur: frosted cards over the background ("", sm, md, lg, xl).
	CardBlur string `json:"card_blur" yaml:"card_blur"`
	// HeaderStyle: group headings boxed, underlined or clean.
	HeaderStyle string `json:"header_style" yaml:"header_style"`
	// QuickLaunch: typing anywhere on Home filters cards and bookmarks.
	QuickLaunch bool `json:"quick_launch" yaml:"quick_launch"`
	// CardSize: cards small ("sm"), as usual (""), or large ("lg") (decision 0073).
	CardSize string `json:"card_size" yaml:"card_size"`
	// Decision 0074: where the background shows ("" = behind the whole app,
	// "home" = on Home only), how solid the sidebar is over it (0–100 %), and
	// the cards' colour ("" = the theme's, else #rrggbb) and opacity (10–100 %).
	BgScope     string `json:"bg_scope" yaml:"bg_scope"`
	SideOpacity int    `json:"side_opacity" yaml:"side_opacity"`
	CardColor   string `json:"card_color" yaml:"card_color"`
	CardOpacity int    `json:"card_opacity" yaml:"card_opacity"`
	// Wallpaper is a built-in wallpaper by name (decision 0108), drawn in place
	// of an uploaded image; "" = the uploaded image, if any, as before. In
	// YAML: background. The filters above apply to it too.
	Wallpaper string `json:"wallpaper" yaml:"background"`
}

// Choices.
var (
	Targets      = []string{"_blank", "_self"}
	StatusStyles = []string{"dot", "text", "off"}
	CardBlurs    = []string{"", "sm", "md", "lg", "xl"}
	HeaderStyles = []string{"underlined", "boxed", "clean"}
	CardSizes    = []string{"", "sm", "lg"}
	BgScopes     = []string{"", "home"}
	// Wallpapers are the built-in wallpapers (drawn by web/src/styles.css,
	// --wp-<name>, a light and a dark one each; decision 0108).
	Wallpapers = []string{"aurora", "dusk", "slate", "meadow", "ember", "tide"}
)

// Limits.
const (
	maxTitle = 80
	maxTabs  = 12
	maxTab   = 40
)

// DefaultLook is Home's look before anyone changes it.
func DefaultLook() Look {
	return Look{Tabs: []string{}, Target: "_blank", Status: "dot", Stats: true, Live: true, Problems: true, Pages: true,
		ShowAddress: true, ShowDevice: true, ShowGuest: true, ShowDescription: true, MaxGroupColumns: 4, BgSaturate: 100,
		BgBrightness: 100, BgOpacity: 100, HeaderStyle: "underlined", QuickLaunch: true, SideOpacity: 55, CardOpacity: 100}
}

// ParseLook reads a stored Look; "" or unreadable = the default.
func ParseLook(s string) Look {
	l := DefaultLook()
	if strings.TrimSpace(s) == "" {
		return l
	}
	if json.Unmarshal([]byte(s), &l) != nil {
		return DefaultLook()
	}
	if l.Clean() != nil {
		return DefaultLook()
	}
	return l
}

// Clean checks a Look and tidies its text.
func (l *Look) Clean() error {
	l.Title = strings.TrimSpace(l.Title)
	l.CardColor = strings.ToLower(strings.TrimSpace(l.CardColor))
	var tabs []string
	for _, t := range l.Tabs {
		t = strings.TrimSpace(t)
		if t == "" || slices.Contains(tabs, t) {
			continue
		}
		if len([]rune(t)) > maxTab {
			return fmt.Errorf("a tab's name is at most %d characters", maxTab)
		}
		tabs = append(tabs, t)
	}
	if tabs == nil {
		tabs = []string{}
	}
	l.Tabs = tabs
	switch {
	case len([]rune(l.Title)) > maxTitle:
		return fmt.Errorf("the title is at most %d characters", maxTitle)
	case len(l.Tabs) > maxTabs:
		return fmt.Errorf("at most %d tabs", maxTabs)
	case !slices.Contains(Targets, l.Target):
		return fmt.Errorf("target: %s", strings.Join(Targets, " or "))
	case !slices.Contains(StatusStyles, l.Status):
		return fmt.Errorf("status: %s", strings.Join(StatusStyles, ", "))
	case l.MaxGroupColumns < 1 || l.MaxGroupColumns > 8:
		return fmt.Errorf("1 to 8 group columns")
	case l.BgBlur < 0 || l.BgBlur > 20:
		return fmt.Errorf("background blur: 0 to 20 px")
	case l.BgSaturate < 0 || l.BgSaturate > 200 || l.BgBrightness < 0 || l.BgBrightness > 200:
		return fmt.Errorf("background saturation and brightness: 0 to 200 %%")
	case l.BgOpacity < 0 || l.BgOpacity > 100:
		return fmt.Errorf("background opacity: 0 to 100 %%")
	case !slices.Contains(CardBlurs, l.CardBlur):
		return fmt.Errorf("card blur: none, sm, md, lg or xl")
	case !slices.Contains(HeaderStyles, l.HeaderStyle):
		return fmt.Errorf("header style: %s", strings.Join(HeaderStyles, ", "))
	case !slices.Contains(CardSizes, l.CardSize):
		return fmt.Errorf("card size: sm, lg or the usual")
	case !slices.Contains(BgScopes, l.BgScope):
		return fmt.Errorf("the background shows everywhere or on Home only")
	case l.SideOpacity < 0 || l.SideOpacity > 100:
		return fmt.Errorf("sidebar opacity: 0 to 100 %%")
	case l.CardColor != "" && !isHexColor(l.CardColor):
		return fmt.Errorf("the cards' colour is #rrggbb")
	case l.CardOpacity < 10 || l.CardOpacity > 100:
		return fmt.Errorf("card opacity: 10 to 100 %%")
	case l.Wallpaper != "" && !slices.Contains(Wallpapers, l.Wallpaper):
		return fmt.Errorf("background is a built-in wallpaper (%s) or none: an image is uploaded in Page settings",
			strings.Join(Wallpapers, ", "))
	}
	return nil
}

// isHexColor says whether s is a #rrggbb colour (lower case).
func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
