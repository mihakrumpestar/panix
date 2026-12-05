package theme

import (
	"github.com/mihakrumpestar/panix/pkg/jsonx"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
)

// builtinPalette is the private encoding of the non-default built-ins.
// The public Theme format and the full builtin/panix.json do not use it.
type builtinPalette struct {
	Mode     string        `json:"mode"`
	Colors   builtinColors `json:"colors"`
	Glyphs   builtinGlyphs `json:"glyphs"`
	Border   ThemeBorder   `json:"border"`
	Spinner  ThemeSpinner  `json:"spinner"`
	Bold     builtinBold   `json:"bold"`
	PillPadX int           `json:"pill_pad_x"`
}

type builtinColors struct {
	Accent    style.Color `json:"accent"`
	Success   style.Color `json:"success"`
	Warning   style.Color `json:"warning"`
	Error     style.Color `json:"error"`
	Running   style.Color `json:"running"`
	Muted     style.Color `json:"muted"`
	Text      style.Color `json:"text"`
	Selection style.Color `json:"selection"`
	Phase     style.Color `json:"phase"`
	Subtle    style.Color `json:"subtle"`
}

type builtinGlyphs struct {
	StatusOK        string `json:"status_ok"`
	StatusFailed    string `json:"status_failed"`
	StatusRunning   string `json:"status_running"`
	HeaderSeparator string `json:"header_separator"`
	SnapshotIcon    string `json:"snapshot_icon"`
	ErrorIcon       string `json:"error_icon"`
	RowSpanMarker   string `json:"row_span_marker"`
	HeaderTitleSep  string `json:"header_title_sep"`
	PhaseArrow      string `json:"phase_arrow"`
	Flake           string `json:"flake"`
	Installable     string `json:"installable"`
	OutputType      string `json:"output_type"`
	Machine         string `json:"machine"`
	Phase           string `json:"phase"`
	Command         string `json:"command"`
	Error           string `json:"error"`
}

type builtinBold struct {
	HeaderTitle           bool `json:"header_title"`
	Pill                  bool `json:"pill"`
	FooterHelpSelectedKey bool `json:"footer_help_selected_key"`
	Flake                 bool `json:"flake"`
	Installable           bool `json:"installable"`
	OutputType            bool `json:"output_type"`
	Machine               bool `json:"machine"`
	Phase                 bool `json:"phase"`
	Command               bool `json:"command"`
	Error                 bool `json:"error"`
}

//nolint:wrapcheck // loadEmbeddedThemes adds the theme name to decode errors.
func decodeBuiltinTheme(name string, data []byte) (Theme, error) {
	if name == DefaultName {
		var theme Theme

		err := jsonx.Decode(data, &theme)

		return theme, err
	}

	// Palette defaults are explicit in the expanded theme, not inherited from
	// panix. In particular, omitted log emphasis expands to a non-nil false.
	palette := builtinPalette{
		Bold:     builtinBold{HeaderTitle: true, Pill: true, FooterHelpSelectedKey: true},
		PillPadX: 1,
	}

	err := jsonx.Decode(data, &palette)
	if err != nil {
		return Theme{}, err
	}

	return palette.expand(), nil
}

// expand maps palette roles to the original raw fields. Fields outside this
// template (such as tree connectors and vertical pill padding) still inherit.
func (p builtinPalette) expand() Theme {
	colors, glyphs, bold := p.Colors, p.Glyphs, p.Bold

	return Theme{
		Mode:   p.Mode,
		Header: ThemeHeader{Title: ThemeStyle{Fg: colors.Accent, Bold: new(bold.HeaderTitle)}},
		Status: ThemeStatus{
			OK:      ThemeStyle{Fg: colors.Success},
			Warning: ThemeStyle{Fg: colors.Warning},
			Failed:  ThemeStyle{Fg: colors.Error},
			Running: ThemeStyle{Fg: colors.Running},
			Icons:   ThemeStatusIcons{OK: glyphs.StatusOK, Failed: glyphs.StatusFailed, Running: glyphs.StatusRunning},
		},
		Table: ThemeTableAndLogs{
			Border:                       ThemeStyle{Fg: colors.Muted},
			Row:                          ThemeStyle{Fg: colors.Text},
			SelectionHighlightBackground: ThemeStyle{Bg: colors.Selection},
			SelectionHighlightBorder:     ThemeStyle{Bg: colors.Accent},
		},
		PhaseStatus: ThemePhaseStatus{
			Running: ThemePair{colors.Accent, colors.Running},
			Failed:  ThemePair{colors.Error, colors.Phase},
			Done:    ThemePair{colors.Success, colors.Running},
			Default: ThemePair{colors.Muted, colors.Subtle},
			Pill:    ThemeStyle{Fg: colors.Text, Bold: new(bold.Pill), PadX: new(p.PillPadX)},
		},
		Chars: ThemeChars{
			HeaderSeparator: glyphs.HeaderSeparator,
			SnapshotIcon:    glyphs.SnapshotIcon,
			ErrorIcon:       glyphs.ErrorIcon,
			RowSpanMarker:   glyphs.RowSpanMarker,
			HeaderTitleSep:  glyphs.HeaderTitleSep,
			PhaseArrow:      glyphs.PhaseArrow,
		},
		Border:  p.Border,
		Tree:    ThemeTree{Enumerator: ThemeStyle{Fg: colors.Muted}},
		Spinner: p.Spinner,
		Footer: ThemeFooter{
			HelpKey:          ThemeStyle{Fg: colors.Text},
			HelpDesc:         ThemeStyle{Fg: colors.Muted},
			HelpSeparator:    ThemeStyle{Fg: colors.Muted},
			HelpSelectedKey:  ThemeStyle{Fg: colors.Accent, Bold: new(bold.FooterHelpSelectedKey)},
			HelpSelectedDesc: ThemeStyle{Fg: colors.Success},
		},
		Notification: ThemeNotification{DefaultFgColor: colors.Subtle},
		Flake:        ThemeLogEntity{Color: colors.Warning, Icon: glyphs.Flake, Bold: new(bold.Flake)},
		Installable:  ThemeLogEntity{Color: colors.Warning, Icon: glyphs.Installable, Bold: new(bold.Installable)},
		OutputType:   ThemeLogEntity{Color: colors.Warning, Icon: glyphs.OutputType, Bold: new(bold.OutputType)},
		Machine:      ThemeLogEntity{Color: colors.Running, Icon: glyphs.Machine, Bold: new(bold.Machine)},
		Phase:        ThemeLogEntity{Color: colors.Phase, Icon: glyphs.Phase, Bold: new(bold.Phase)},
		Command:      ThemeLogEntity{Color: colors.Accent, Icon: glyphs.Command, Bold: new(bold.Command)},
		Error:        ThemeLogEntity{Color: colors.Error, Icon: glyphs.Error, Bold: new(bold.Error)},
	}
}
