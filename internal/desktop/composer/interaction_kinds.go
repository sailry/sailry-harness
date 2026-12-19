package composer

// CommandStatus is a background command's state.
type CommandStatus int

const (
	CommandRunning CommandStatus = iota
	CommandStopping
)

// AskKind is what a question asks for.
type AskKind int

const (
	// AskChoice is a choice of Options (Multi for several), Other for a free
	// answer, or a free answer alone without them.
	AskChoice AskKind = iota
	// AskPlan reviews a plan: continue planning or start coding.
	AskPlan
	// AskForm fills Fields.
	AskForm
	// AskLink opens URL in the system browser.
	AskLink
)

// ChangeKind is what a change does to its file.
type ChangeKind int

const (
	Added ChangeKind = iota
	Modified
	Renamed
	Deleted
)

// FieldKind is the input of a form field.
type FieldKind int

const (
	FieldText FieldKind = iota
	FieldNumber
	FieldBoolean
	FieldChoice
)

// AttachmentStatus is where an attachment is on its way to the host.
type AttachmentStatus int

const (
	Preparing AttachmentStatus = iota
	Sending                    // Progress tells how far
	Publishing
	Ready
	Failed // Error names why
	Uncertain
	Removing
)
