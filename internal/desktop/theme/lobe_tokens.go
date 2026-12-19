package theme

import "github.com/sailry/sailry-harness/internal/desktop/style"

// Tokens holds the semantic color tokens from Lobe MyGo (@lobehub/ui 6.15.2,
// github.com/lobehub/lobe-mygo/pkg/theme/tokens_gen.go), with a cooler
// success ramp to distinguish positive counts from amber warnings.
type Tokens struct {
	Dark bool

	// Surfaces (back to front).
	BgBase               style.Color
	BgLayout             style.Color
	BgContainer          style.Color
	BgContainerSecondary style.Color
	BgContainerDisabled  style.Color
	BgElevated           style.Color
	BgSpotlight          style.Color
	BgMask               style.Color
	BgSolid              style.Color
	BgSolidHover         style.Color
	BgSolidActive        style.Color
	BgTextHover          style.Color
	BgTextActive         style.Color

	// Borders.
	Border          style.Color
	BorderSecondary style.Color
	BorderDisabled  style.Color
	Split           style.Color

	// Solid neutral text scale.
	Text            style.Color
	TextBase        style.Color
	TextHeading     style.Color
	TextSecondary   style.Color
	TextTertiary    style.Color
	TextQuaternary  style.Color
	TextDescription style.Color
	TextPlaceholder style.Color
	TextDisabled    style.Color
	TextLightSolid  style.Color
	Icon            style.Color
	IconHover       style.Color

	// Neutral fills.
	Fill             style.Color
	FillSecondary    style.Color
	FillTertiary     style.Color
	FillQuaternary   style.Color
	FillContent      style.Color
	FillContentHover style.Color

	// Monochrome primary tokens.
	Primary            style.Color
	PrimaryHover       style.Color
	PrimaryActive      style.Color
	PrimaryForeground  style.Color
	PrimaryBg          style.Color
	PrimaryBgHover     style.Color
	PrimaryBorder      style.Color
	PrimaryBorderHover style.Color
	PrimaryText        style.Color

	// Links and Info.
	Link        style.Color
	LinkHover   style.Color
	LinkActive  style.Color
	Info        style.Color
	InfoHover   style.Color
	InfoActive  style.Color
	InfoBg      style.Color
	InfoBgHover style.Color
	InfoBorder  style.Color
	InfoText    style.Color

	// Semantic status families.
	Success       style.Color
	SuccessHover  style.Color
	SuccessActive style.Color
	SuccessBg     style.Color
	SuccessBorder style.Color
	SuccessText   style.Color

	Warning       style.Color
	WarningHover  style.Color
	WarningActive style.Color
	WarningBg     style.Color
	WarningBorder style.Color
	WarningText   style.Color

	Error       style.Color
	ErrorHover  style.Color
	ErrorActive style.Color
	ErrorBg     style.Color
	ErrorBorder style.Color
	ErrorText   style.Color

	// Named accent colors.
	Blue     style.Color
	Cyan     style.Color
	Geekblue style.Color
	Gold     style.Color
	Gray     style.Color
	Green    style.Color
	Lime     style.Color
	Magenta  style.Color
	Orange   style.Color
	Purple   style.Color
	Red      style.Color
	Volcano  style.Color
	Yellow   style.Color
}

var lightTokens = Tokens{
	Dark: false,

	BgBase:               style.RGB(255, 255, 255),
	BgLayout:             style.RGB(248, 248, 248),
	BgContainer:          style.RGB(255, 255, 255),
	BgContainerSecondary: style.RGB(251, 251, 251),
	BgContainerDisabled:  style.RGBA(0, 0, 0, 0.03),
	BgElevated:           style.RGB(255, 255, 255),
	BgSpotlight:          style.RGB(221, 221, 221),
	BgMask:               style.RGBA(0, 0, 0, 0.44),
	BgSolid:              style.RGB(0, 0, 0),
	BgSolidHover:         style.RGBA(0, 0, 0, 0.75),
	BgSolidActive:        style.RGBA(0, 0, 0, 0.95),
	BgTextHover:          style.RGBA(0, 0, 0, 0.06),
	BgTextActive:         style.RGBA(0, 0, 0, 0.12),

	Border:          style.RGB(227, 227, 227),
	BorderSecondary: style.RGB(238, 238, 238),
	BorderDisabled:  style.RGB(217, 217, 217),
	Split:           style.RGBA(12, 12, 12, 0.07),

	Text:            style.RGB(31, 31, 31),
	TextBase:        style.RGB(0, 0, 0),
	TextHeading:     style.RGB(31, 31, 31),
	TextSecondary:   style.RGB(102, 102, 102),
	TextTertiary:    style.RGB(138, 138, 138),
	TextQuaternary:  style.RGB(176, 176, 176),
	TextDescription: style.RGB(138, 138, 138),
	TextPlaceholder: style.RGB(176, 176, 176),
	TextDisabled:    style.RGB(176, 176, 176),
	TextLightSolid:  style.RGB(255, 255, 255),
	Icon:            style.RGB(138, 138, 138),
	IconHover:       style.RGB(31, 31, 31),

	Fill:             style.RGBA(0, 0, 0, 0.12),
	FillSecondary:    style.RGBA(0, 0, 0, 0.06),
	FillTertiary:     style.RGBA(0, 0, 0, 0.03),
	FillQuaternary:   style.RGBA(0, 0, 0, 0.015),
	FillContent:      style.RGBA(0, 0, 0, 0.06),
	FillContentHover: style.RGBA(0, 0, 0, 0.12),

	Primary:            style.Hex("#0559ff"),
	PrimaryHover:       style.Hex("#044ee0"),
	PrimaryActive:      style.Hex("#0343c2"),
	PrimaryForeground:  style.RGB(255, 255, 255),
	PrimaryBg:          style.RGB(245, 245, 245),
	PrimaryBgHover:     style.RGB(238, 238, 238),
	PrimaryBorder:      style.RGB(170, 170, 170),
	PrimaryBorderHover: style.RGB(204, 204, 204),
	PrimaryText:        style.Hex("#0559ff"),

	Link:        style.RGB(0, 96, 204),
	LinkHover:   style.RGB(44, 145, 255),
	LinkActive:  style.RGB(0, 96, 204),
	Info:        style.RGB(0, 118, 227),
	InfoHover:   style.RGB(44, 145, 255),
	InfoActive:  style.RGB(0, 96, 204),
	InfoBg:      style.RGB(248, 249, 255),
	InfoBgHover: style.RGB(237, 244, 255),
	InfoBorder:  style.RGB(215, 230, 255),
	InfoText:    style.RGB(0, 96, 204),

	Success:       style.RGB(8, 126, 73),
	SuccessHover:  style.RGB(21, 152, 94),
	SuccessActive: style.RGB(6, 103, 60),
	SuccessBg:     style.RGB(239, 250, 244),
	SuccessBorder: style.RGB(188, 232, 207),
	SuccessText:   style.RGB(8, 126, 73),

	Warning:       style.RGB(254, 180, 0),
	WarningHover:  style.RGB(255, 190, 43),
	WarningActive: style.RGB(215, 143, 0),
	WarningBg:     style.RGB(255, 248, 243),
	WarningBorder: style.RGB(255, 225, 179),
	WarningText:   style.RGB(215, 143, 0),

	Error:       style.RGB(243, 88, 55),
	ErrorHover:  style.RGB(255, 119, 92),
	ErrorActive: style.RGB(206, 70, 30),
	ErrorBg:     style.RGB(254, 248, 247),
	ErrorBorder: style.RGB(255, 222, 216),
	ErrorText:   style.RGB(206, 70, 30),

	Blue:     style.RGB(87, 171, 249),
	Cyan:     style.RGB(149, 243, 217),
	Geekblue: style.RGB(0, 114, 245),
	Gold:     style.RGB(238, 158, 11),
	Gray:     style.RGB(136, 136, 136),
	Green:    style.RGB(55, 157, 74),
	Lime:     style.RGB(196, 240, 66),
	Magenta:  style.RGB(227, 75, 169),
	Orange:   style.RGB(248, 140, 19),
	Purple:   style.RGB(189, 84, 198),
	Red:      style.RGB(244, 65, 108),
	Volcano:  style.RGB(236, 94, 65),
	Yellow:   style.RGB(255, 239, 92),
}

var darkTokens = Tokens{
	Dark: true,

	BgBase:               style.RGB(0, 0, 0),
	BgLayout:             style.RGB(0, 0, 0),
	BgContainer:          style.RGB(13, 13, 13),
	BgContainerSecondary: style.RGB(6, 6, 6),
	BgContainerDisabled:  style.RGBA(255, 255, 255, 0.06),
	BgElevated:           style.RGB(26, 26, 26),
	BgSpotlight:          style.RGB(45, 45, 45),
	BgMask:               style.RGBA(0, 0, 0, 0.44),
	BgSolid:              style.RGBA(255, 255, 255, 0.95),
	BgSolidHover:         style.RGB(255, 255, 255),
	BgSolidActive:        style.RGBA(255, 255, 255, 0.9),
	BgTextHover:          style.RGBA(255, 255, 255, 0.1),
	BgTextActive:         style.RGBA(255, 255, 255, 0.16),

	Border:          style.RGB(32, 32, 32),
	BorderSecondary: style.RGB(26, 26, 26),
	BorderDisabled:  style.RGB(66, 66, 66),
	Split:           style.RGBA(230, 230, 230, 0.06),

	Text:            style.RGB(230, 230, 230),
	TextBase:        style.RGB(255, 255, 255),
	TextHeading:     style.RGB(230, 230, 230),
	TextSecondary:   style.RGB(180, 180, 180),
	TextTertiary:    style.RGB(124, 124, 124),
	TextQuaternary:  style.RGB(107, 107, 107),
	TextDescription: style.RGB(143, 143, 143),
	TextPlaceholder: style.RGB(107, 107, 107),
	TextDisabled:    style.RGB(107, 107, 107),
	TextLightSolid:  style.RGB(255, 255, 255),
	Icon:            style.RGB(143, 143, 143),
	IconHover:       style.RGB(230, 230, 230),

	Fill:             style.RGBA(255, 255, 255, 0.16),
	FillSecondary:    style.RGBA(255, 255, 255, 0.1),
	FillTertiary:     style.RGBA(255, 255, 255, 0.06),
	FillQuaternary:   style.RGBA(255, 255, 255, 0.02),
	FillContent:      style.RGBA(255, 255, 255, 0.1),
	FillContentHover: style.RGBA(255, 255, 255, 0.16),

	Primary:            style.Hex("#82c1f1"),
	PrimaryHover:       style.Hex("#9cd0f5"),
	PrimaryActive:      style.Hex("#6bb2e8"),
	PrimaryForeground:  style.RGB(17, 17, 17),
	PrimaryBg:          style.RGB(17, 17, 17),
	PrimaryBgHover:     style.RGB(51, 51, 51),
	PrimaryBorder:      style.RGB(102, 102, 102),
	PrimaryBorderHover: style.RGB(136, 136, 136),
	PrimaryText:        style.Hex("#82c1f1"),

	Link:        style.RGB(76, 179, 255),
	LinkHover:   style.RGB(156, 218, 255),
	LinkActive:  style.RGB(0, 145, 235),
	Info:        style.RGB(130, 193, 241),
	InfoHover:   style.RGB(156, 208, 245),
	InfoActive:  style.RGB(107, 178, 232),
	InfoBg:      style.RGB(0, 26, 53),
	InfoBgHover: style.RGB(0, 41, 73),
	InfoBorder:  style.RGB(0, 83, 137),
	InfoText:    style.RGB(130, 193, 241),

	Success:       style.RGB(80, 200, 138),
	SuccessHover:  style.RGB(126, 219, 169),
	SuccessActive: style.RGB(53, 166, 109),
	SuccessBg:     style.RGB(9, 36, 23),
	SuccessBorder: style.RGB(32, 89, 61),
	SuccessText:   style.RGB(80, 200, 138),

	Warning:       style.RGB(255, 190, 69),
	WarningHover:  style.RGB(255, 221, 156),
	WarningActive: style.RGB(227, 154, 0),
	WarningBg:     style.RGB(37, 23, 0),
	WarningBorder: style.RGB(114, 70, 0),
	WarningText:   style.RGB(255, 190, 69),

	Error:       style.RGB(233, 83, 80),
	ErrorHover:  style.RGB(255, 168, 160),
	ErrorActive: style.RGB(190, 55, 56),
	ErrorBg:     style.RGB(52, 11, 12),
	ErrorBorder: style.RGB(138, 51, 52),
	ErrorText:   style.RGB(233, 83, 80),

	Blue:     style.RGB(96, 177, 255),
	Cyan:     style.RGB(149, 243, 217),
	Geekblue: style.RGB(0, 114, 245),
	Gold:     style.RGB(255, 178, 36),
	Gray:     style.RGB(119, 119, 119),
	Green:    style.RGB(98, 196, 115),
	Lime:     style.RGB(196, 240, 66),
	Magenta:  style.RGB(227, 75, 169),
	Orange:   style.RGB(255, 153, 39),
	Purple:   style.RGB(189, 84, 198),
	Red:      style.RGB(244, 65, 108),
	Volcano:  style.RGB(236, 94, 65),
	Yellow:   style.RGB(255, 239, 92),
}

// LobeTokens returns the Lobe MyGo token set for dark or light mode.
func LobeTokens(dark bool) Tokens {
	if dark {
		return darkTokens
	}
	return lightTokens
}
