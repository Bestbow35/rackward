package gear

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Panel is a front as it really looks: every socket in its place in
// millimetres, with the terminals, covers, lamps and print around it (decision
// 0195). Front stays the source of what the sockets are; the panel says where.
type Panel struct {
	Color   string         `yaml:"color" json:"color"`
	Radius  float64        `yaml:"radius,omitempty" json:"radius,omitempty"` // of its corners
	Lamp    string         `yaml:"lamp,omitempty" json:"lamp,omitempty"`     // the shape of a port's lamp: round (default) | bar | arrow | dome
	Left    float64        `yaml:"left,omitempty" json:"left,omitempty"`     // where its plate starts; the body shows left of it (a module)
	Sockets []PanelSockets `yaml:"sockets" json:"sockets"`
	Marks   []Mark         `yaml:"marks,omitempty" json:"marks,omitempty"`
}

// PanelSockets are sockets in one frame, row by row.
type PanelSockets struct {
	Of    []string    `yaml:"of,flow" json:"of"`                           // keys; "p1-p4" in a file is p1, p2, p3 and p4
	At    []float64   `yaml:"at,flow" json:"at"`                           // the frame's top left corner
	Size  []float64   `yaml:"size,flow" json:"size"`                       // of the frame
	Cols  int         `yaml:"cols,omitempty" json:"cols,omitempty"`        // default 1
	Turn  string      `yaml:"turn,omitempty" json:"turn,omitempty"`        // where a jack's latch is: left | right | up | out (the left column left, the right one right) | in | "" = down; a cage has it on the right
	Bare  bool        `yaml:"bare,omitempty" json:"bare,omitempty"`        // behind something that is drawn already
	Color string      `yaml:"color,omitempty" json:"color,omitempty"`      // of its metal, or of a terminal's levers
	Num   [][]float64 `yaml:"num,flow,omitempty" json:"num,omitempty"`     // the middle of each printed number
	Lamps [][]float64 `yaml:"lamps,flow,omitempty" json:"lamps,omitempty"` // each port's lamp
}

// Mark is anything on a panel that isn't a socket.
type Mark struct {
	Draw   string      `yaml:"draw" json:"draw"`
	At     []float64   `yaml:"at,flow,omitempty" json:"at,omitempty"`     // the middle; of a box its top left corner
	Size   []float64   `yaml:"size,flow,omitempty" json:"size,omitempty"` // of text: its width (0 = as it comes) and letter size
	Text   string      `yaml:"text,omitempty" json:"text,omitempty"`
	Turn   int         `yaml:"turn,omitempty" json:"turn,omitempty"` // -90 = reads upward
	From   string      `yaml:"from,omitempty" json:"from,omitempty"` // at is where the text starts or ends, not its middle
	Bold   bool        `yaml:"bold,omitempty" json:"bold,omitempty"`
	Italic bool        `yaml:"italic,omitempty" json:"italic,omitempty"`
	Dim    bool        `yaml:"dim,omitempty" json:"dim,omitempty"`
	Color  string      `yaml:"color,omitempty" json:"color,omitempty"`
	Poles  int         `yaml:"poles,omitempty" json:"poles,omitempty"`        // wires of a terminal
	Points [][]float64 `yaml:"points,flow,omitempty" json:"points,omitempty"` // the screws of a cover or plate
	Path   string      `yaml:"path,omitempty" json:"path,omitempty"`          // of a line, as in SVG
}

var (
	panelColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	panelPath  = regexp.MustCompile(`^[MLHVQZ0-9. -]+$`)
	keyRange   = regexp.MustCompile(`^([a-z]+)(\d+)-([a-z]+)(\d+)$`)
	panelTurns = []string{"", "left", "right", "out", "in", "up"}
	panelLamps = []string{"", "round", "bar", "arrow", "dome"}
	markBoxes  = []string{"cover", "terminal", "plate", "strip", "slot", "badge", "lamp"}
	markSpots  = []string{"text", "led", "hole", "button", "screw", "bolt", "knob", "cap", "disc", "usb", "warn", "hot", "earth", "chassis"}
)

// spread writes "p1-p4" out.
func spread(of []string) []string {
	out := []string{}
	for _, k := range of {
		m := keyRange.FindStringSubmatch(k)
		if m == nil || m[1] != m[3] {
			out = append(out, k)
			continue
		}
		from, _ := strconv.Atoi(m[2])
		to, _ := strconv.Atoi(m[4])
		for n := from; n <= to && n < from+256; n++ {
			out = append(out, m[1]+strconv.Itoa(n))
		}
	}
	return out
}

// check says what is wrong with a panel of this size on which these sockets
// belong, and writes its ranges out.
func (p *Panel) check(mm []float64, ports []Port) error {
	if p == nil {
		return nil
	}
	if len(mm) != 3 {
		return errors.New("panel: needs mm")
	}
	if !panelColor.MatchString(p.Color) || !slices.Contains(panelLamps, p.Lamp) || p.Radius < 0 || p.Left < 0 || p.Left >= mm[0] {
		return errors.New("panel: color, lamp, radius or left")
	}
	on := func(at []float64, size []float64) bool {
		w, h := 0.0, 0.0
		if len(size) == 2 {
			w, h = size[0], size[1]
		}
		return len(at) == 2 && at[0] >= 0 && at[1] >= 0 && w >= 0 && h >= 0 && at[0]+w <= mm[0]+0.5 && at[1]+h <= mm[2]+0.5
	}
	want := map[string]bool{}
	for _, x := range ports {
		want[x.Key] = true
	}
	for i := range p.Sockets {
		s := &p.Sockets[i]
		s.Of = spread(s.Of)
		at := fmt.Sprintf("panel.sockets[%d]", i)
		if len(s.Size) != 2 || !on(s.At, s.Size) || s.Size[0] == 0 || s.Size[1] == 0 {
			return fmt.Errorf("%s: outside the panel", at)
		}
		if s.Cols < 0 || !slices.Contains(panelTurns, s.Turn) || s.Color != "" && !panelColor.MatchString(s.Color) {
			return fmt.Errorf("%s: cols, turn or color", at)
		}
		for _, k := range s.Of {
			if !want[k] {
				return fmt.Errorf("%s: %q isn't one of its sockets, or is there twice", at, k)
			}
			delete(want, k)
		}
		for _, list := range [][][]float64{s.Num, s.Lamps} {
			if len(list) != 0 && len(list) != len(s.Of) {
				return fmt.Errorf("%s: a number or lamp for each socket", at)
			}
			for _, x := range list {
				if !on(x, nil) {
					return fmt.Errorf("%s: a number or lamp outside the panel", at)
				}
			}
		}
	}
	for k := range want {
		return fmt.Errorf("panel: socket %s has no place", k)
	}
	for i, m := range p.Marks {
		box := slices.Contains(markBoxes, m.Draw)
		ok := false
		switch {
		case m.Draw == "line":
			ok = panelPath.MatchString(m.Path) && strings.HasPrefix(m.Path, "M")
		case box:
			ok = len(m.Size) == 2 && on(m.At, m.Size) && m.Poles >= 0 && m.Poles <= 24
		case slices.Contains(markSpots, m.Draw):
			ok = on(m.At, nil) && (m.Draw == "led" || len(m.Size) == 2 || m.Draw == "text")
		}
		for _, x := range m.Points {
			ok = ok && on(x, nil)
		}
		if !ok || (m.Draw == "text") != (m.Text != "") || !slices.Contains([]int{0, -90, 90}, m.Turn) ||
			!slices.Contains([]string{"", "start", "end"}, m.From) || m.Color != "" && !panelColor.MatchString(m.Color) {
			return fmt.Errorf("panel.marks[%d]: %s", i, m.Draw)
		}
	}
	return nil
}
