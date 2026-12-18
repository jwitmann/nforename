package renamer

// OperationKind identifies one planned filesystem action.
type OperationKind string

const (
	// OperationNFOUpdate atomically replaces streamdetails in an existing NFO.
	OperationNFOUpdate OperationKind = "nfo-update"
	// OperationRename changes one file basename within its existing parent.
	OperationRename OperationKind = "rename"
)

// Operation describes an action without exposing NFO contents. OldPath and
// NewPath are equal for an in-place NFO update.
type Operation struct {
	Kind    OperationKind
	OldPath string
	NewPath string
}

// Plan is the complete ordered set of user-visible operations for one media
// unit. Internal collision-breaking temporary names are not separate actions.
type Plan struct {
	Operations []Operation
}

// ApplyResult lists operations completed before success or an apply failure.
type ApplyResult struct {
	Completed []Operation
}
