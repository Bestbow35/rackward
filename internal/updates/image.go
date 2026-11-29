package updates

import "strings"

// Image is a container image reference, split up: "nginx:1.27" →
// docker.io / library/nginx / 1.27.
type Image struct {
	Registry string // "docker.io", "ghcr.io", "lscr.io"…
	Repo     string // "library/nginx", "linuxserver/radarr"
	Tag      string // "latest" when none was given
}

// ParseImage splits an image reference. A digest-only reference ("repo@sha256:…")
// has no tag to compare and reports ok false.
func ParseImage(ref string) (Image, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "sha256:") {
		return Image{}, false
	}
	name, digest, _ := strings.Cut(ref, "@")
	im := Image{Registry: "docker.io", Tag: "latest"}
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		im.Tag = name[i+1:]
		name = name[:i]
	} else if digest != "" {
		return Image{}, false
	}
	if first, rest, ok := strings.Cut(name, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		im.Registry, name = first, rest
	}
	if im.Registry == "docker.io" || im.Registry == "index.docker.io" || im.Registry == "registry-1.docker.io" {
		im.Registry = "docker.io"
		if !strings.Contains(name, "/") {
			name = "library/" + name
		}
	}
	im.Repo = strings.ToLower(name)
	return im, im.Repo != ""
}

// Ref is the image's canonical name and tag ("docker.io/library/nginx:1.27"),
// the key its registry lookup is cached under.
func (im Image) Ref() string { return im.Registry + "/" + im.Repo + ":" + im.Tag }

// Name is the image as people write it: "nginx:1.27", "ghcr.io/x/y:2".
func (im Image) Name() string {
	repo := im.Repo
	if im.Registry == "docker.io" {
		repo = strings.TrimPrefix(repo, "library/")
		return repo + ":" + im.Tag
	}
	return im.Registry + "/" + repo + ":" + im.Tag
}

// NewerTag returns the newest tag in tags that is newer than current and of
// the same shape ("1.27.3-alpine" only moves to "1.28.0-alpine", never to
// "1.29" or "latest"); "" when there's none, or current isn't a version.
// A tag that pins less ("1.27") moves only within the same pinned parts'
// count: "1.27" → "1.29", not "1.29.1".
func NewerTag(current string, tags []string) string {
	if !IsVersion(current) {
		return ""
	}
	sh := shape(current)
	best := ""
	for _, t := range tags {
		if shape(t) != sh || Compare(t, current) <= 0 {
			continue
		}
		if best == "" || Compare(t, best) > 0 {
			best = t
		}
	}
	return best
}
