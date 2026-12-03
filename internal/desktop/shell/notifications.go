package shell

import "github.com/sailry/sailry-harness/internal/desktop/viewmodel"

// NoticeHeading is the heading a package gave its notice, in a language, ""
// when it gave none: a reminder says Reminder above its own title. System
// notices keep the application's headings.
func NoticeHeading(n *viewmodel.Notice, language string) string {
	if n.Presentation == nil {
		return ""
	}
	if n.Details != nil {
		switch n.Details.Kind {
		case "power", "diagnostic", "system":
			return ""
		}
	}
	if heading := n.Presentation.Locales[language]; heading != "" {
		return heading
	}
	return n.Presentation.Heading
}
