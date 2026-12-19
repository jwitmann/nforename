package renamer

// OperationKind identifies one planned filesystem action.
type OperationKind string

const (
	// OperationNFOUpdate atomically replaces streamdetails in an existing NFO.
	OperationNFOUpdate OperationKind = "nfo-update"
	// OperationRename changes one file or directory basename within its existing parent.
	OperationRename OperationKind = "rename"
)

// Operation describes an action without exposing NFO contents. OldPath and
// NewPath are equal for an in-place NFO update.
type Operation struct {
	Kind    OperationKind
	OldPath string
	NewPath string
}

// Plan is the leaf ordered list of user-visible operations shared by the
// internal planners. The public renametool.Plan wraps this list with
// immutable snapshot access and single-use Apply.
type Plan struct {
	Operations []Operation
}

// ApplyResult lists operations completed before success or an apply failure.
type ApplyResult struct {
	Completed []Operation
}

// DiagnosticKind distinguishes an expected skip from an item/plan failure.
type DiagnosticKind string

const (
	DiagnosticSkip  DiagnosticKind = "skip"
	DiagnosticError DiagnosticKind = "error"
)

// Selection chooses batch operation levels. The zero value selects no batch
// operations; configured defaults are applied explicitly by callers (for
// example the CLI when no operation flags are present).
type Selection struct {
	Folder bool
	Season bool
	File   bool
}

// Diagnostic reports one isolated path without exposing NFO contents.
type Diagnostic struct {
	Kind    DiagnosticKind
	Path    string
	Message string
}
