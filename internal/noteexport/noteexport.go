// Package noteexport writes every note as plain Markdown files in a zip (M29,
// decision 0057): readable without Rackward, which matters when the lab that
// runs it is the thing that's down. One file per note, its attachments next
// to it, [[links]] turned into ordinary relative links, and an index.
package noteexport

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Bestbow35/rackward/internal/notes"
	"github.com/Bestbow35/rackward/internal/store"
)

// Source is what the export reads (the store).
type Source interface {
	NoteList(ctx context.Context, q store.NoteQuery) ([]store.Note, error)
	AttachmentData(ctx context.Context, id int64) (store.Attachment, []byte, error)
}

// Names says what a note's subject is called: "" for the whole lab, and
// whether it is no longer in the inventory.
type Names func(subject string) (name string, gone bool)

const root = "rackward-notes"

// Write writes the zip. Attachments are read one at a time, so memory is the
// largest file, not all of them.
func Write(ctx context.Context, w io.Writer, src Source, names Names, now time.Time) error {
	list, err := src.NoteList(ctx, store.NoteQuery{})
	if err != nil {
		return err
	}
	slices.SortFunc(list, func(a, b store.Note) int { return int(a.ID - b.ID) })
	x := newIndex(list, names)

	zw := zip.NewWriter(w)
	put := func(name string, at time.Time, data []byte) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: root + "/" + name, Method: zip.Deflate, Modified: at.UTC()})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	if err := put("README.md", now, []byte(x.indexPage(now))); err != nil {
		return err
	}
	for _, n := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := put("notes/"+x.file[n.ID], n.UpdatedAt, []byte(x.notePage(n))); err != nil {
			return err
		}
		for _, a := range n.Attachments {
			_, data, err := src.AttachmentData(ctx, a.ID)
			if err != nil {
				return fmt.Errorf("noteexport: file %q of %q: %w", a.Name, n.Title, err)
			}
			if err := put(x.attPath[a.ID], a.CreatedAt, data); err != nil {
				return err
			}
		}
	}
	return zw.Close()
}

type index struct {
	notes   []store.Note
	byID    map[int64]store.Note
	byTitle map[string]int64 // lower-cased title → the oldest note with it
	file    map[int64]string // note → "<slug>-<id>.md"
	attPath map[int64]string // attachment → path inside the zip root
	in      map[int64][]int64
	names   Names
}

func newIndex(list []store.Note, names Names) *index {
	x := &index{notes: list, byID: map[int64]store.Note{}, byTitle: map[string]int64{}, file: map[int64]string{},
		attPath: map[int64]string{}, in: map[int64][]int64{}, names: names}
	for _, n := range list { // oldest first
		x.byID[n.ID] = n
		if _, ok := x.byTitle[notes.LowerTitle(n.Title)]; !ok {
			x.byTitle[notes.LowerTitle(n.Title)] = n.ID
		}
		x.file[n.ID] = Slug(n.Title) + "-" + strconv.FormatInt(n.ID, 10) + ".md"
		used := map[string]bool{}
		for _, a := range n.Attachments {
			name := uniqueName(SafeName(a.Name), used)
			x.attPath[a.ID] = "files/" + strconv.FormatInt(n.ID, 10) + "/" + name
		}
	}
	for _, n := range list {
		seen := map[int64]bool{}
		for _, l := range notes.ParseLinks(n.Body) {
			if t, ok := x.target(l); ok && t != n.ID && !seen[t] {
				seen[t] = true
				x.in[t] = append(x.in[t], n.ID)
			}
		}
	}
	return x
}

// target is the note a link points to.
func (x *index) target(l notes.Link) (int64, bool) {
	switch l.Kind {
	case notes.LinkNote:
		id, _ := strconv.ParseInt(l.Target, 10, 64)
		_, ok := x.byID[id]
		return id, ok
	case notes.LinkTitle:
		id, ok := x.byTitle[l.Key()]
		return id, ok
	}
	return 0, false
}

func (x *index) about(n store.Note) string {
	if n.Subject == "" {
		return "the whole lab"
	}
	name, gone := x.names(n.Subject)
	if name == "" {
		name = n.Subject
	}
	if gone {
		name += " (no longer in the inventory)"
	}
	return name
}

func kindName(k string) string {
	if k == store.NoteKindRunbook {
		return "Runbook"
	}
	return "Note"
}

// linkText escapes what would end a Markdown link's text.
func linkText(s string) string {
	return strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(s)
}

// rewrite turns [[links]] into links between the files; what isn't a note
// becomes its name in bold, and a missing note stays as its text.
func (x *index) rewrite(body string, rel string) string {
	return notes.RewriteLinks(body, func(l notes.Link) string {
		label := l.Label
		switch l.Kind {
		case notes.LinkDevice, notes.LinkService:
			if label == "" {
				if name, _ := x.names(l.Kind + ":" + l.Target); name != "" {
					label = name
				} else {
					label = l.Kind + " " + l.Target
				}
			}
			return "**" + strings.ReplaceAll(label, "*", `\*`) + "**"
		}
		id, ok := x.target(l)
		if !ok {
			if label == "" {
				label = l.Target
			}
			return linkText(label) + " (note not found)"
		}
		if label == "" {
			label = x.byID[id].Title
		}
		return "[" + linkText(label) + "](" + rel + url.PathEscape(x.file[id]) + ")"
	})
}

func (x *index) notePage(n store.Note) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", strings.TrimSpace(strings.ReplaceAll(n.Title, "\n", " ")))
	meta := fmt.Sprintf("%s · about %s · version %d, %s", kindName(n.Kind), x.about(n), n.Version, n.UpdatedAt.UTC().Format("2006-01-02"))
	if n.UpdatedBy != "" {
		meta += " by " + n.UpdatedBy
	}
	if n.ReviewEvery > 0 {
		at, _ := n.DueAt()
		meta += fmt.Sprintf(" · review every %d months (next %s)", n.ReviewEvery, at.UTC().Format("2006-01-02"))
	}
	b.WriteString("*" + strings.ReplaceAll(meta, "*", `\*`) + "*\n\n")
	if body := strings.TrimSpace(x.rewrite(n.Body, "")); body != "" {
		b.WriteString(body + "\n\n")
	}
	if len(n.Attachments) > 0 {
		b.WriteString("## Files\n\n")
		for _, a := range n.Attachments {
			rel := "../" + path.Dir(x.attPath[a.ID]) + "/" + url.PathEscape(path.Base(x.attPath[a.ID]))
			fmt.Fprintf(&b, "- [%s](%s)\n", linkText(a.Name), rel)
		}
		b.WriteString("\n")
	}
	if from := x.in[n.ID]; len(from) > 0 {
		b.WriteString("## Linked from\n\n")
		for _, id := range from {
			fmt.Fprintf(&b, "- [%s](%s)\n", linkText(x.byID[id].Title), url.PathEscape(x.file[id]))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (x *index) indexPage(now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Notes and runbooks\n\n*Exported from Rackward on %s: %d notes. Plain Markdown, readable with any text editor.*\n\n",
		now.UTC().Format("2006-01-02"), len(x.notes))
	groups := map[string][]store.Note{}
	for _, n := range x.notes {
		g := ""
		if n.Subject != "" {
			g, _ = x.names(n.Subject)
			if g == "" {
				g = n.Subject
			}
		}
		groups[g] = append(groups[g], n)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if (keys[i] == "") != (keys[j] == "") {
			return keys[i] == "" // the whole lab first
		}
		return strings.ToLower(keys[i]) < strings.ToLower(keys[j])
	})
	for _, k := range keys {
		if k == "" {
			b.WriteString("## The whole lab\n\n")
		} else {
			fmt.Fprintf(&b, "## %s\n\n", strings.ReplaceAll(k, "\n", " "))
		}
		ns := groups[k]
		sort.SliceStable(ns, func(i, j int) bool { return strings.ToLower(ns[i].Title) < strings.ToLower(ns[j].Title) })
		for _, n := range ns {
			fmt.Fprintf(&b, "- [%s](notes/%s) (%s)\n", linkText(n.Title), url.PathEscape(x.file[n.ID]), strings.ToLower(kindName(n.Kind)))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Slug makes a short file name stem from a title: lower-case ASCII letters
// and digits joined by single dashes ("note" when nothing is left).
func Slug(title string) string {
	var b strings.Builder
	dash := true
	for _, r := range strings.ToLower(title) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 60 {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "note"
	}
	return s
}

// SafeName makes an attachment's name safe as one path element: no
// separators, control characters or leading dots.
func SafeName(name string) string {
	name = strings.NewReplacer("/", "_", `\`, "_", ":", "_", "*", "_", "?", "_", `"`, "_", "<", "_", ">", "_", "|", "_").Replace(name)
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" {
		return "file"
	}
	if len(name) > 150 {
		ext := path.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = strings.ToValidUTF8(name[:150-len(ext)], "") + ext
	}
	return name
}

// uniqueName adds " (2)", " (3)"… before the extension until the name is new.
func uniqueName(name string, used map[string]bool) string {
	cand := name
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; used[strings.ToLower(cand)]; i++ {
		cand = fmt.Sprintf("%s (%d)%s", stem, i, ext)
	}
	used[strings.ToLower(cand)] = true
	return cand
}
