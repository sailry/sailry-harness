package kit

// Settings building blocks: a page frame, groups with a header over a card of
// rows, and rows of a title, a description and one control.

// PageWidth is a settings page's maximum width.
const PageWidth = 800

// The row metrics: one vertical rhythm for every list row with a title and
// a description, the application's settings rows and records and a
// package's settings and card rows alike.
const (
	// RowPad is the space above and below a row's content.
	RowPad = 12
	// RowMinHeight is the height of a row with a title alone.
	RowMinHeight = 56
	// PageTitleFont is the size of a page's main heading.
	PageTitleFont     = 18
	settingsTitleFont = 20
	// DialogTitleFont is the size of a modal dialog's title.
	DialogTitleFont = 16
	// IconFont is the standard glyph size for inline and icon-button icons.
	IconFont = 14
	// CaptionFont keeps secondary text readable. Use color for hierarchy.
	CaptionFont = RowFont
	// BadgeFont is reserved for compact tags and badges.
	BadgeFont = 12
	// CountFont is for numeric badges, including capped counts.
	CountFont = 10
	// TitleGap is the space between a row's title and its description
	// (settings rows, records, media rows).
	TitleGap = 5
	// FormLabelGap separates a stacked label from its control.
	FormLabelGap = 8
	// FormFieldGap separates consecutive form fields.
	FormFieldGap = 18
	// RowIcon is a row's leading icon slot; RowIconGap follows it.
	RowIcon    = 24
	RowIconGap = 12
)
