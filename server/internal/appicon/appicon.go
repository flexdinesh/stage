// Package appicon renders this server's app icon: the browser favicons, the
// web app manifest and its PNG icons, all drawn from one stored choice (a
// style, a tile color and badge initials; DESIGN.md "Brand mark"). It holds
// no storage and no HTTP auth: callers pass the stored choice, the local
// machine's label (for derived initials) and the app name suffix.
package appicon

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Style is how the icon is drawn.
type Style string

const (
	// StyleDefault is the stock icon: the ink tile, or Lemon with a DEV
	// badge on a development server.
	StyleDefault Style = "default"
	// StyleTile recolors the tile.
	StyleTile Style = "tile"
	// StyleBadge keeps the ink tile and adds a colored initials badge.
	StyleBadge Style = "badge"
	// StyleTileBadge recolors the tile and adds an inverted initials badge.
	StyleTileBadge Style = "tile_badge"
)

// Styles lists the valid styles in display order.
var Styles = []Style{StyleDefault, StyleTile, StyleBadge, StyleTileBadge}

// Swatch is one tile color. Fg draws the bars and the badge text on the
// tile; Step and StepOpacity draw the top step.
type Swatch struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Tile        string  `json:"tile"`
	Fg          string  `json:"fg"`
	Step        string  `json:"step"`
	StepOpacity float64 `json:"stepOpacity"`
}

// light reports a light tile, where the needs-input yellow does not read.
func (s Swatch) light() bool { return s.ID == "lemon" || s.ID == "paper" }

// Palette is the fixed set of tile colors, Ink first (the default).
var Palette = []Swatch{
	{ID: "ink", Name: "Ink", Tile: "#0b0d14", Fg: "#ffffff", Step: "#e3c341", StepOpacity: 1},
	{ID: "paper", Name: "Paper", Tile: "#f1f2f5", Fg: "#0b0d14", Step: "#0b0d14", StepOpacity: 1},
	{ID: "lemon", Name: "Lemon", Tile: "#f8e05e", Fg: "#0b0d14", Step: "#0b0d14", StepOpacity: 1},
	{ID: "cobalt", Name: "Cobalt", Tile: "#1d4ed8", Fg: "#ffffff", Step: "#ffffff", StepOpacity: 0.44},
	{ID: "teal", Name: "Teal", Tile: "#0f766e", Fg: "#ffffff", Step: "#ffffff", StepOpacity: 0.44},
	{ID: "moss", Name: "Moss", Tile: "#3f6212", Fg: "#ffffff", Step: "#ffffff", StepOpacity: 0.44},
	{ID: "ember", Name: "Ember", Tile: "#c2410c", Fg: "#ffffff", Step: "#ffffff", StepOpacity: 0.44},
	{ID: "rose", Name: "Rose", Tile: "#be123c", Fg: "#ffffff", Step: "#ffffff", StepOpacity: 0.44},
	{ID: "violet", Name: "Violet", Tile: "#6d28d9", Fg: "#ffffff", Step: "#ffffff", StepOpacity: 0.44},
	{ID: "slate", Name: "Slate", Tile: "#475569", Fg: "#ffffff", Step: "#ffffff", StepOpacity: 0.44},
}

func swatch(id string) (Swatch, bool) {
	i := slices.IndexFunc(Palette, func(s Swatch) bool { return s.ID == id })
	if i < 0 {
		return Swatch{}, false
	}
	return Palette[i], true
}

// MaxInitials caps the badge initials.
const MaxInitials = 3

// devInitials badge a development server's default icon.
const devInitials = "DEV"

// Settings is the stored choice. Initials "" derives them from the label.
type Settings struct {
	Style    Style  `json:"style"`
	Color    string `json:"color"`
	Initials string `json:"initials"`
}

// Normalize trims and uppercases the initials and checks every field.
func (s Settings) Normalize() (Settings, error) {
	if !slices.Contains(Styles, s.Style) {
		return s, fmt.Errorf("unknown style %q", s.Style)
	}
	if _, ok := swatch(s.Color); !ok {
		return s, fmt.Errorf("unknown color %q", s.Color)
	}
	s.Initials = strings.ToUpper(strings.TrimSpace(s.Initials))
	if len([]rune(s.Initials)) > MaxInitials {
		return s, fmt.Errorf("initials take at most %d characters", MaxInitials)
	}
	for _, r := range s.Initials {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return s, fmt.Errorf("initials take only letters A-Z and digits")
		}
	}
	return s, nil
}

// Initials derives badge initials from a machine label: the first letters
// of the first two words; a single word of up to three characters whole;
// otherwise its first two characters. Only A-Z and 0-9 count (apostrophes
// join); an empty
// result is "S" (stage).
func Initials(label string) string {
	label = strings.NewReplacer("'", "", "’", "").Replace(label) // "Dee's Mac" is two words
	words := strings.FieldsFunc(strings.ToUpper(label), func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	switch {
	case len(words) == 0:
		return "S"
	case len(words) > 1:
		return words[0][:1] + words[1][:1]
	case len(words[0]) <= MaxInitials:
		return words[0]
	default:
		return words[0][:2]
	}
}

// Icon is a resolved icon, ready to draw.
type Icon struct {
	// Style is never StyleDefault: the default resolves to what it draws.
	Style  Style
	Swatch Swatch
	// Initials are drawn on the badge (badge styles only).
	Initials string
	// Customized is a stored style other than the default.
	Customized bool
	// Suffix is the app name's optional suffix (NormalizeSuffix); "" names
	// the app plain "Stage".
	Suffix string
}

// Resolve turns the stored choice into what is drawn. label is the local
// machine's label; dev marks a development server, whose default is Lemon
// with a DEV badge.
func Resolve(s Settings, label string, dev bool) Icon {
	if s.Style == StyleDefault || s.Style == "" {
		if dev {
			lemon, _ := swatch("lemon")
			return Icon{Style: StyleTileBadge, Swatch: lemon, Initials: devInitials}
		}
		return Icon{Style: StyleTile, Swatch: Palette[0]}
	}
	sw, ok := swatch(s.Color)
	if !ok {
		sw = Palette[0]
	}
	initials := s.Initials
	if initials == "" {
		initials = Initials(label)
	}
	ic := Icon{Style: s.Style, Swatch: sw, Customized: true}
	if ic.badged() {
		ic.Initials = initials
	}
	return ic
}

func (ic Icon) badged() bool { return ic.Style == StyleBadge || ic.Style == StyleTileBadge }

// renderRevision changes when the drawing changes, so clients refetch.
const renderRevision = "2"

// Version identifies what the icon draws and names; it changes whenever an
// icon file or the manifest would.
func (ic Icon) Version() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		renderRevision, string(ic.Style), ic.Swatch.ID, ic.Initials, ic.Name(),
	}, "\x00")))
	return hex.EncodeToString(sum[:6])
}

// AppName is the app's own name: the manifest, the Home Screen, tab titles
// and the desktop window read it, followed by the server's suffix when set.
const AppName = "Stage"

// Name is the app name: "Stage", or "Stage · <suffix>" when a suffix is set.
// The icon's style never changes it.
func (ic Icon) Name() string {
	if ic.Suffix != "" {
		return AppName + " · " + ic.Suffix
	}
	return AppName
}

// MaxSuffix caps the app name suffix, in characters.
const MaxSuffix = 32

// NormalizeSuffix trims the app name suffix and collapses its runs of
// whitespace to one space; "" means no suffix. It refuses control
// characters and more than MaxSuffix characters.
func NormalizeSuffix(s string) (string, error) {
	for _, r := range s {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return "", fmt.Errorf("the app name takes no control characters")
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > MaxSuffix {
		return "", fmt.Errorf("the app name suffix takes at most %d characters", MaxSuffix)
	}
	return s, nil
}

// colors of a badge: fill and text.
func (ic Icon) badgeColors() (fill, text string) {
	if ic.Style == StyleTileBadge {
		return ic.Swatch.Fg, ic.Swatch.Tile
	}
	if ic.Swatch.ID == "ink" {
		paper, _ := swatch("paper")
		return paper.Tile, paper.Fg
	}
	return ic.Swatch.Tile, ic.Swatch.Fg
}

// tile is the swatch drawn as the tile.
func (ic Icon) tile() Swatch {
	if ic.Style == StyleBadge {
		return Palette[0]
	}
	return ic.Swatch
}

// FaviconSVG is the 16-unit tab icon. need marks anything needing input:
// the top step turns Waiting Yellow, and a light tile gives way to ink so
// the yellow reads.
func (ic Icon) FaviconSVG(need bool) []byte {
	t := ic.tile()
	if need && t.light() {
		t = Palette[0]
	}
	step, stepOpacity := t.Fg, 0.44
	if need {
		step, stepOpacity = "#e3c341", 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="%s"/>`, t.Tile)
	// A badge lifts the steps 2 units for a plate row under them.
	lift := 0
	if ic.badged() {
		lift = 2
	}
	fmt.Fprintf(&b, `<rect x="2" y="%d" width="12" height="2" fill="%s"/>`, 11-lift, t.Fg)
	fmt.Fprintf(&b, `<rect x="4" y="%d" width="8" height="2" fill="%s" opacity=".72"/>`, 7-lift, t.Fg)
	fmt.Fprintf(&b, `<rect x="6" y="%d" width="4" height="2" fill="%s"%s/>`, 3-lift, step, opacityAttr(stepOpacity))
	if ic.badged() {
		fill, _ := ic.badgeColors()
		if need && ic.tile().light() {
			fill = "#ffffff"
		}
		fmt.Fprintf(&b, `<rect x="4" y="13" width="8" height="2" fill="%s"/>`, fill)
	}
	b.WriteString(`</svg>`)
	return []byte(b.String())
}

func opacityAttr(o float64) string {
	if o >= 1 {
		return ""
	}
	return fmt.Sprintf(` opacity="%s"`, strings.TrimPrefix(fmt.Sprintf("%g", o), "0"))
}
