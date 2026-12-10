// Widget "feed", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/feed/widget.js, proxy.js, utils.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (encoding/xml; no images, so the page's CSP isn't widened).

package widgets

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// feedDoc is an RSS 2.0, RSS 1.0 (RDF) or Atom document: the parts the widget reads.
type feedDoc struct {
	XMLName xml.Name
	Channel struct {
		Link  []feedText `xml:"link"`
		Items []feedItem `xml:"item"`
	} `xml:"channel"`
	Items   []feedItem `xml:"item"`  // RSS 1.0 puts items beside the channel
	Entries []feedItem `xml:"entry"` // Atom
	Links   []feedLink `xml:"link"`
}

type feedText struct {
	Text string `xml:",chardata"`
}

type feedLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Text string `xml:",chardata"`
}

type feedItem struct {
	Title     string     `xml:"title"`
	Links     []feedLink `xml:"link"`
	GUID      string     `xml:"guid"`
	PubDate   string     `xml:"pubDate"`
	DCDate    string     `xml:"http://purl.org/dc/elements/1.1/ date"`
	Published string     `xml:"published"`
	Updated   string     `xml:"updated"`
}

// feedDates are the layouts feeds use (RFC 822 variants, RFC 3339).
var feedDates = []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700", time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"}

func feedDate(s string) string {
	s = strings.TrimSpace(s)
	for _, l := range feedDates {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

// parseFeed reads a feed's items: title, link (http(s) only) and date.
func parseFeed(s string) ([]Item, error) {
	dec := xml.NewDecoder(bytes.NewReader([]byte(s)))
	dec.CharsetReader = charset.NewReaderLabel
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var doc feedDoc
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, errorText("not a feed: " + err.Error())
	}
	var site string
	items := doc.Channel.Items
	switch strings.ToLower(doc.XMLName.Local) {
	case "rss", "rdf":
		if len(doc.Channel.Link) > 0 {
			site = doc.Channel.Link[0].Text
		}
		items = append(items, doc.Items...)
	case "feed":
		items = doc.Entries
		site = atomLink(doc.Links)
	default:
		return nil, errorText("not an RSS or Atom feed")
	}
	base, _ := url.Parse(strings.TrimSpace(site))
	if base != nil && base.Host == "" {
		base = nil
	}
	out := []Item{}
	for _, it := range items {
		t := strings.Join(strings.Fields(it.Title), " ")
		if t == "" {
			continue
		}
		link := atomLink(it.Links)
		if link == "" && len(it.Links) > 0 {
			link = it.Links[0].Text
		}
		if link == "" {
			link = it.GUID
		}
		date := ""
		for _, d := range []string{it.PubDate, it.DCDate, it.Published, it.Updated} {
			if date = feedDate(d); date != "" {
				break
			}
		}
		out = append(out, Item{Title: t, Link: safeLink(link, base), Date: date})
	}
	return out, nil
}

// atomLink is the alternate link (an Atom link without rel is one).
func atomLink(ls []feedLink) string {
	for _, l := range ls {
		if l.Href != "" && (l.Rel == "" || l.Rel == "alternate") {
			return l.Href
		}
	}
	return ""
}

func init() {
	register(&Def{
		Slug: "feed", Name: "RSS / Atom feed", Upstream: up("feed", "widget.js, proxy.js, utils.js, component.jsx"),
		URLHelp:     "The feed's address (RSS or Atom).",
		Accept:      "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.9, */*;q=0.8",
		MinInterval: 600,
		Endpoints:   []Endpoint{{Name: "feed", Path: "", Text: true}},
		ListLen:     5,
		Fields: []Field{
			{Key: "items", Label: "Latest", Format: FList, Default: true, From: []string{"feed"}, Value: func(d Docs, _ *Conf) (any, error) {
				s, _ := d["feed"].(string)
				return parseFeed(s)
			}},
		},
		Guide: Guide{
			Needs:    "The feed's address.",
			Steps:    []string{"Paste the address of an RSS or Atom feed. Rackward reads it at most every 10 minutes, as Homepage does."},
			ReadOnly: "Rackward sends one GET for the feed, without credentials.",
			Failures: []string{"Not a feed: the address is a web page, not its feed.",
				"Items open their own address; Rackward shows no images from the feed, so no other site is loaded by the page."},
		},
	})
}
