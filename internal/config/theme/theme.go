package theme

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/pkg/errors"
)

// Theme is the single, render-ready theme type: the serializable surface
// (colors, glyphs, border preset names, spinner settings) plus derived render
// values (style.Style, style.Border, byte glyphs) excluded from serialization.
// It may be partial: unset fields inherit from a base theme via Merge.
//
// Every construction path ends with derive, so derived fields are never stale:
// after decoding, in Merge and in clone.
//
// Colors are parsed by style.ParseColor: hex "#RRGGBB" or a decimal 0-255 palette
// index. Pairs are all-or-nothing: a pair must be fully unset (both sides empty)
// or fully set; a half pair is invalid and fails validation. Invalid values fail
// theme validation at eval. Pointer fields (bold, padY, padX) distinguish unset
// (nil, inherit from the base theme) from an explicit zero.
type Theme struct {
	Mode         string            `json:"mode,omitempty"`
	Header       ThemeHeader       `json:"header"`
	Status       ThemeStatus       `json:"status"`
	Table        ThemeTableAndLogs `json:"table"`
	PhaseStatus  ThemePhaseStatus  `json:"phaseStatus"`
	Chars        ThemeChars        `json:"chars"`
	Border       ThemeBorder       `json:"border"`
	Tree         ThemeTree         `json:"tree"`
	Spinner      ThemeSpinner      `json:"spinner"`
	Footer       ThemeFooter       `json:"footer"`
	Notification ThemeNotification `json:"notification"`

	Flake       ThemeLogEntity `json:"flake"`
	Installable ThemeLogEntity `json:"installable"`
	OutputType  ThemeLogEntity `json:"outputType"`
	Machine     ThemeLogEntity `json:"machine"`
	Phase       ThemeLogEntity `json:"phase"`
	Command     ThemeLogEntity `json:"command"`
	Error       ThemeLogEntity `json:"error"`
}

// ThemeStyle is the plain form of a style.Style role: optional foreground and
// background colors, bold and padding. Style is the derived render value.
type ThemeStyle struct {
	Fg    style.Color `json:"fg,omitempty"`
	Bg    style.Color `json:"bg,omitempty"`
	Bold  *bool       `json:"bold,omitzero"`
	PadY  *int        `json:"padY,omitzero"`
	PadX  *int        `json:"padX,omitzero"`
	Style style.Style `json:"-"`
}

// ThemePair is a two-color gradient pair: [from, to]. It is either fully set or
// fully empty; a half pair is invalid.
type ThemePair [2]style.Color

// UnmarshalJSONFrom uses a fixed array for length checking and pointers to
// distinguish null from an explicitly empty color string.
func (p *ThemePair) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	const invalidPair = "gradient pair must contain exactly two color strings"

	var colors [2]*style.Color

	err := json.UnmarshalDecode(dec, &colors)
	if err != nil {
		return errors.Wrap(err, invalidPair)
	}

	if colors[0] == nil || colors[1] == nil {
		return errors.New(invalidPair)
	}

	*p = ThemePair{*colors[0], *colors[1]}

	return nil
}

// ThemeHeader mirrors the header section.
type ThemeHeader struct {
	Title ThemeStyle `json:"title"`
}

// ThemeStatusIcons holds the status glyphs as strings. The *Bytes fields are
// the derived render values.
type ThemeStatusIcons struct {
	OK           string `json:"ok,omitempty" glyph:""`
	OKBytes      []byte `json:"-"`
	Failed       string `json:"failed,omitempty" glyph:""`
	FailedBytes  []byte `json:"-"`
	Running      string `json:"running,omitempty" glyph:""`
	RunningBytes []byte `json:"-"`
}

// ThemeStatus mirrors the status section.
type ThemeStatus struct {
	OK      ThemeStyle       `json:"ok"`
	Warning ThemeStyle       `json:"warning"`
	Failed  ThemeStyle       `json:"failed"`
	Running ThemeStyle       `json:"running"`
	Icons   ThemeStatusIcons `json:"icons"`
}

// ThemeChars holds the UI glyphs as strings. The *Bytes fields are the derived
// render values.
type ThemeChars struct {
	HeaderSeparator      string `json:"headerSeparator,omitempty" glyph:""`
	HeaderSeparatorBytes []byte `json:"-"`
	SnapshotIcon         string `json:"snapshotIcon,omitempty" glyph:""`
	SnapshotIconBytes    []byte `json:"-"`
	ErrorIcon            string `json:"errorIcon,omitempty" glyph:""`
	ErrorIconBytes       []byte `json:"-"`
	RowSpanMarker        string `json:"rowSpanMarker,omitempty" glyph:""`
	RowSpanMarkerBytes   []byte `json:"-"`
	HeaderTitleSep       string `json:"headerTitleSep,omitempty" glyph:""`
	HeaderTitleSepBytes  []byte `json:"-"`
	PhaseArrow           string `json:"phaseArrow,omitempty" glyph:""`
	PhaseArrowBytes      []byte `json:"-"`
}

// ThemeBorder names the border preset per widget region (style.BorderByName:
// sharp, rounded, double, heavy, ascii, dashed, blank, markdown). An empty name
// inherits from the base theme; an unknown name fails validation at eval. The
// *Glyphs fields are the derived borders: named preset, else region default,
// else sharp, so a border is never empty.
type ThemeBorder struct {
	Table              string       `json:"table,omitempty"`
	TableGlyphs        style.Border `json:"-"`
	Overlay            string       `json:"overlay,omitempty"`
	OverlayGlyphs      style.Border `json:"-"`
	Viewport           string       `json:"viewport,omitempty"`
	ViewportGlyphs     style.Border `json:"-"`
	Notification       string       `json:"notification,omitempty"`
	NotificationGlyphs style.Border `json:"-"`
}

// ThemeTableAndLogs mirrors the stats table and log list section.
type ThemeTableAndLogs struct {
	Border                       ThemeStyle `json:"border"`
	Row                          ThemeStyle `json:"row"`
	SelectionHighlightBackground ThemeStyle `json:"selectionHighlightBackground"`
	SelectionHighlightBorder     ThemeStyle `json:"selectionHighlightBorder"`
}

// ThemeTree mirrors the tree section. The *Bytes fields are derived.
type ThemeTree struct {
	Enumerator      ThemeStyle `json:"enumerator"`
	Branch          string     `json:"branch,omitempty" glyph:""`
	BranchBytes     []byte     `json:"-"`
	BranchLast      string     `json:"branchLast,omitempty" glyph:""`
	BranchLastBytes []byte     `json:"-"`
	Vertical        string     `json:"vertical,omitempty" glyph:""`
	VerticalBytes   []byte     `json:"-"`
	Horizontal      string     `json:"horizontal,omitempty" glyph:""`
	HorizontalBytes []byte     `json:"-"`
}

// ThemePhaseStatus mirrors the phase status section: gradient pairs per phase
// state and the pill style drawn on top of them.
type ThemePhaseStatus struct {
	Running ThemePair  `json:"running,omitempty"`
	Failed  ThemePair  `json:"failed,omitempty"`
	Done    ThemePair  `json:"done,omitempty"`
	Default ThemePair  `json:"default,omitempty"`
	Pill    ThemeStyle `json:"pill"`
}

// ThemeSpinner mirrors the spinner section. FrameBytes is the derived render
// value; Interval.Duration() is a free conversion, so it needs no field.
type ThemeSpinner struct {
	Frames     []string        `json:"frames,omitempty" glyph:""`
	FrameBytes [][]byte        `json:"-"`
	Interval   SpinnerInterval `json:"interval,omitzero"`
}

// ThemeFooter mirrors the footer section.
type ThemeFooter struct {
	HelpKey               ThemeStyle `json:"helpKey"`
	HelpDesc              ThemeStyle `json:"helpDesc"`
	HelpSeparator         ThemeStyle `json:"helpSeparator"`
	HelpSelectedKey       ThemeStyle `json:"helpSelectedKey"`
	HelpSelectedDesc      ThemeStyle `json:"helpSelectedDesc"`
	NotificationBaseStyle ThemeStyle `json:"notificationBaseStyle"`
}

// ThemeNotification mirrors the notification section. DefaultFgColor is already
// render-ready.
type ThemeNotification struct {
	DefaultFgColor style.Color `json:"defaultFgColor,omitempty"`
}

// ThemeLogEntity mirrors one log entity. Style and IconBytes are derived.
type ThemeLogEntity struct {
	Color     style.Color `json:"color,omitempty"`
	Icon      string      `json:"icon,omitempty" glyph:""`
	IconBytes []byte      `json:"-"`
	Bold      *bool       `json:"bold,omitzero"`
	Style     style.Style `json:"-"`
}

// prepareTheme is the single validate-then-derive step shared by all loaders,
// so callers never observe a stale derived value.
func prepareTheme(theme Theme) (Theme, error) {
	err := theme.Validate()
	if err != nil {
		return Theme{}, err
	}

	return theme.derive(), nil
}

// DefaultTheme returns the built-in "panix" theme: the parsed serializable value
// with its derived render fields, shared by the registry and the runtime.
func DefaultTheme() *Theme {
	theme := defaultTheme()

	return &theme
}
