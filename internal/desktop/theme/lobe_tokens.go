package theme

import "github.com/egoist/mygo/ui"

// Tokens holds the semantic color tokens from Lobe MyGo (@lobehub/ui 6.15.2,
// github.com/lobehub/lobe-mygo/pkg/theme/tokens_gen.go), with a cooler
// success ramp to distinguish positive counts from amber warnings.
type Tokens struct {
	Dark bool

	// Surfaces (back to front).
	BgBase               ui.Color
	BgLayout             ui.Color
	BgContainer          ui.Color
	BgContainerSecondary ui.Color
	BgContainerDisabled  ui.Color
	BgElevated           ui.Color
	BgSpotlight          ui.Color
	BgMask               ui.Color
	BgSolid              ui.Color
	BgSolidHover         ui.Color
	BgSolidActive        ui.Color
	BgTextHover          ui.Color
	BgTextActive         ui.Color

	// Borders.
	Border          ui.Color
	BorderSecondary ui.Color
	BorderDisabled  ui.Color
	Split           ui.Color

	// Solid neutral text scale.
	Text            ui.Color
	TextBase        ui.Color
	TextHeading     ui.Color
	TextSecondary   ui.Color
	TextTertiary    ui.Color
	TextQuaternary  ui.Color
	TextDescription ui.Color
	TextPlaceholder ui.Color
	TextDisabled    ui.Color
	TextLightSolid  ui.Color
	Icon            ui.Color
	IconHover       ui.Color

	// Neutral fills.
	Fill             ui.Color
	FillSecondary    ui.Color
	FillTertiary     ui.Color
	FillQuaternary   ui.Color
	FillContent      ui.Color
	FillContentHover ui.Color

	// Monochrome primary tokens.
	Primary            ui.Color
	PrimaryHover       ui.Color
	PrimaryActive      ui.Color
	PrimaryForeground  ui.Color
	PrimaryBg          ui.Color
	PrimaryBgHover     ui.Color
	PrimaryBorder      ui.Color
	PrimaryBorderHover ui.Color
	PrimaryText        ui.Color

	// Links and Info.
	Link        ui.Color
	LinkHover   ui.Color
	LinkActive  ui.Color
	Info        ui.Color
	InfoHover   ui.Color
	InfoActive  ui.Color
	InfoBg      ui.Color
	InfoBgHover ui.Color
	InfoBorder  ui.Color
	InfoText    ui.Color

	// Semantic status families.
	Success       ui.Color
	SuccessHover  ui.Color
	SuccessActive ui.Color
	SuccessBg     ui.Color
	SuccessBorder ui.Color
	SuccessText   ui.Color

	Warning       ui.Color
	WarningHover  ui.Color
	WarningActive ui.Color
	WarningBg     ui.Color
	WarningBorder ui.Color
	WarningText   ui.Color

	Error       ui.Color
	ErrorHover  ui.Color
	ErrorActive ui.Color
	ErrorBg     ui.Color
	ErrorBorder ui.Color
	ErrorText   ui.Color

	// Named accent colors.
	Blue     ui.Color
	Cyan     ui.Color
	Geekblue ui.Color
	Gold     ui.Color
	Gray     ui.Color
	Green    ui.Color
	Lime     ui.Color
	Magenta  ui.Color
	Orange   ui.Color
	Purple   ui.Color
	Red      ui.Color
	Volcano  ui.Color
	Yellow   ui.Color
}

var lightTokens = Tokens{
	Dark: false,

	BgBase:               ui.RGB(255, 255, 255),
	BgLayout:             ui.RGB(248, 248, 248),
	BgContainer:          ui.RGB(255, 255, 255),
	BgContainerSecondary: ui.RGB(251, 251, 251),
	BgContainerDisabled:  ui.RGBA(0, 0, 0, 0.03),
	BgElevated:           ui.RGB(255, 255, 255),
	BgSpotlight:          ui.RGB(221, 221, 221),
	BgMask:               ui.RGBA(0, 0, 0, 0.44),
	BgSolid:              ui.RGB(0, 0, 0),
	BgSolidHover:         ui.RGBA(0, 0, 0, 0.75),
	BgSolidActive:        ui.RGBA(0, 0, 0, 0.95),
	BgTextHover:          ui.RGBA(0, 0, 0, 0.06),
	BgTextActive:         ui.RGBA(0, 0, 0, 0.12),

	Border:          ui.RGB(227, 227, 227),
	BorderSecondary: ui.RGB(238, 238, 238),
	BorderDisabled:  ui.RGB(217, 217, 217),
	Split:           ui.RGBA(12, 12, 12, 0.07),

	Text:            ui.RGB(31, 31, 31),
	TextBase:        ui.RGB(0, 0, 0),
	TextHeading:     ui.RGB(31, 31, 31),
	TextSecondary:   ui.RGB(102, 102, 102),
	TextTertiary:    ui.RGB(138, 138, 138),
	TextQuaternary:  ui.RGB(176, 176, 176),
	TextDescription: ui.RGB(138, 138, 138),
	TextPlaceholder: ui.RGB(176, 176, 176),
	TextDisabled:    ui.RGB(176, 176, 176),
	TextLightSolid:  ui.RGB(255, 255, 255),
	Icon:            ui.RGB(138, 138, 138),
	IconHover:       ui.RGB(31, 31, 31),

	Fill:             ui.RGBA(0, 0, 0, 0.12),
	FillSecondary:    ui.RGBA(0, 0, 0, 0.06),
	FillTertiary:     ui.RGBA(0, 0, 0, 0.03),
	FillQuaternary:   ui.RGBA(0, 0, 0, 0.015),
	FillContent:      ui.RGBA(0, 0, 0, 0.06),
	FillContentHover: ui.RGBA(0, 0, 0, 0.12),

	Primary:            ui.Hex("#0559ff"),
	PrimaryHover:       ui.Hex("#044ee0"),
	PrimaryActive:      ui.Hex("#0343c2"),
	PrimaryForeground:  ui.RGB(255, 255, 255),
	PrimaryBg:          ui.RGB(245, 245, 245),
	PrimaryBgHover:     ui.RGB(238, 238, 238),
	PrimaryBorder:      ui.RGB(170, 170, 170),
	PrimaryBorderHover: ui.RGB(204, 204, 204),
	PrimaryText:        ui.Hex("#0559ff"),

	Link:        ui.RGB(0, 96, 204),
	LinkHover:   ui.RGB(44, 145, 255),
	LinkActive:  ui.RGB(0, 96, 204),
	Info:        ui.RGB(0, 118, 227),
	InfoHover:   ui.RGB(44, 145, 255),
	InfoActive:  ui.RGB(0, 96, 204),
	InfoBg:      ui.RGB(248, 249, 255),
	InfoBgHover: ui.RGB(237, 244, 255),
	InfoBorder:  ui.RGB(215, 230, 255),
	InfoText:    ui.RGB(0, 96, 204),

	Success:       ui.RGB(8, 126, 73),
	SuccessHover:  ui.RGB(21, 152, 94),
	SuccessActive: ui.RGB(6, 103, 60),
	SuccessBg:     ui.RGB(239, 250, 244),
	SuccessBorder: ui.RGB(188, 232, 207),
	SuccessText:   ui.RGB(8, 126, 73),

	Warning:       ui.RGB(254, 180, 0),
	WarningHover:  ui.RGB(255, 190, 43),
	WarningActive: ui.RGB(215, 143, 0),
	WarningBg:     ui.RGB(255, 248, 243),
	WarningBorder: ui.RGB(255, 225, 179),
	WarningText:   ui.RGB(215, 143, 0),

	Error:       ui.RGB(243, 88, 55),
	ErrorHover:  ui.RGB(255, 119, 92),
	ErrorActive: ui.RGB(206, 70, 30),
	ErrorBg:     ui.RGB(254, 248, 247),
	ErrorBorder: ui.RGB(255, 222, 216),
	ErrorText:   ui.RGB(206, 70, 30),

	Blue:     ui.RGB(87, 171, 249),
	Cyan:     ui.RGB(149, 243, 217),
	Geekblue: ui.RGB(0, 114, 245),
	Gold:     ui.RGB(238, 158, 11),
	Gray:     ui.RGB(136, 136, 136),
	Green:    ui.RGB(55, 157, 74),
	Lime:     ui.RGB(196, 240, 66),
	Magenta:  ui.RGB(227, 75, 169),
	Orange:   ui.RGB(248, 140, 19),
	Purple:   ui.RGB(189, 84, 198),
	Red:      ui.RGB(244, 65, 108),
	Volcano:  ui.RGB(236, 94, 65),
	Yellow:   ui.RGB(255, 239, 92),
}

var darkTokens = Tokens{
	Dark: true,

	BgBase:               ui.RGB(0, 0, 0),
	BgLayout:             ui.RGB(0, 0, 0),
	BgContainer:          ui.RGB(13, 13, 13),
	BgContainerSecondary: ui.RGB(6, 6, 6),
	BgContainerDisabled:  ui.RGBA(255, 255, 255, 0.06),
	BgElevated:           ui.RGB(26, 26, 26),
	BgSpotlight:          ui.RGB(45, 45, 45),
	BgMask:               ui.RGBA(0, 0, 0, 0.44),
	BgSolid:              ui.RGBA(255, 255, 255, 0.95),
	BgSolidHover:         ui.RGB(255, 255, 255),
	BgSolidActive:        ui.RGBA(255, 255, 255, 0.9),
	BgTextHover:          ui.RGBA(255, 255, 255, 0.1),
	BgTextActive:         ui.RGBA(255, 255, 255, 0.16),

	Border:          ui.RGB(32, 32, 32),
	BorderSecondary: ui.RGB(26, 26, 26),
	BorderDisabled:  ui.RGB(66, 66, 66),
	Split:           ui.RGBA(230, 230, 230, 0.06),

	Text:            ui.RGB(230, 230, 230),
	TextBase:        ui.RGB(255, 255, 255),
	TextHeading:     ui.RGB(230, 230, 230),
	TextSecondary:   ui.RGB(180, 180, 180),
	TextTertiary:    ui.RGB(124, 124, 124),
	TextQuaternary:  ui.RGB(107, 107, 107),
	TextDescription: ui.RGB(143, 143, 143),
	TextPlaceholder: ui.RGB(107, 107, 107),
	TextDisabled:    ui.RGB(107, 107, 107),
	TextLightSolid:  ui.RGB(255, 255, 255),
	Icon:            ui.RGB(143, 143, 143),
	IconHover:       ui.RGB(230, 230, 230),

	Fill:             ui.RGBA(255, 255, 255, 0.16),
	FillSecondary:    ui.RGBA(255, 255, 255, 0.1),
	FillTertiary:     ui.RGBA(255, 255, 255, 0.06),
	FillQuaternary:   ui.RGBA(255, 255, 255, 0.02),
	FillContent:      ui.RGBA(255, 255, 255, 0.1),
	FillContentHover: ui.RGBA(255, 255, 255, 0.16),

	Primary:            ui.Hex("#82c1f1"),
	PrimaryHover:       ui.Hex("#9cd0f5"),
	PrimaryActive:      ui.Hex("#6bb2e8"),
	PrimaryForeground:  ui.RGB(17, 17, 17),
	PrimaryBg:          ui.RGB(17, 17, 17),
	PrimaryBgHover:     ui.RGB(51, 51, 51),
	PrimaryBorder:      ui.RGB(102, 102, 102),
	PrimaryBorderHover: ui.RGB(136, 136, 136),
	PrimaryText:        ui.Hex("#82c1f1"),

	Link:        ui.RGB(76, 179, 255),
	LinkHover:   ui.RGB(156, 218, 255),
	LinkActive:  ui.RGB(0, 145, 235),
	Info:        ui.RGB(130, 193, 241),
	InfoHover:   ui.RGB(156, 208, 245),
	InfoActive:  ui.RGB(107, 178, 232),
	InfoBg:      ui.RGB(0, 26, 53),
	InfoBgHover: ui.RGB(0, 41, 73),
	InfoBorder:  ui.RGB(0, 83, 137),
	InfoText:    ui.RGB(130, 193, 241),

	Success:       ui.RGB(80, 200, 138),
	SuccessHover:  ui.RGB(126, 219, 169),
	SuccessActive: ui.RGB(53, 166, 109),
	SuccessBg:     ui.RGB(9, 36, 23),
	SuccessBorder: ui.RGB(32, 89, 61),
	SuccessText:   ui.RGB(80, 200, 138),

	Warning:       ui.RGB(255, 190, 69),
	WarningHover:  ui.RGB(255, 221, 156),
	WarningActive: ui.RGB(227, 154, 0),
	WarningBg:     ui.RGB(37, 23, 0),
	WarningBorder: ui.RGB(114, 70, 0),
	WarningText:   ui.RGB(255, 190, 69),

	Error:       ui.RGB(233, 83, 80),
	ErrorHover:  ui.RGB(255, 168, 160),
	ErrorActive: ui.RGB(190, 55, 56),
	ErrorBg:     ui.RGB(52, 11, 12),
	ErrorBorder: ui.RGB(138, 51, 52),
	ErrorText:   ui.RGB(233, 83, 80),

	Blue:     ui.RGB(96, 177, 255),
	Cyan:     ui.RGB(149, 243, 217),
	Geekblue: ui.RGB(0, 114, 245),
	Gold:     ui.RGB(255, 178, 36),
	Gray:     ui.RGB(119, 119, 119),
	Green:    ui.RGB(98, 196, 115),
	Lime:     ui.RGB(196, 240, 66),
	Magenta:  ui.RGB(227, 75, 169),
	Orange:   ui.RGB(255, 153, 39),
	Purple:   ui.RGB(189, 84, 198),
	Red:      ui.RGB(244, 65, 108),
	Volcano:  ui.RGB(236, 94, 65),
	Yellow:   ui.RGB(255, 239, 92),
}

// LobeTokens returns the Lobe MyGo token set for dark or light mode.
func LobeTokens(dark bool) Tokens {
	if dark {
		return darkTokens
	}
	return lightTokens
}
