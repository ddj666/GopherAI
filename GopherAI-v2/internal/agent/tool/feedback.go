package tool

const (
	InvalidArgument    = "INVALID_ARGUMENT"
	IncompleteNumber   = "INCOMPLETE_NUMBER"
	UnitMismatch       = "UNIT_MISMATCH"
	AmbiguousEvidence  = "AMBIGUOUS_EVIDENCE"
	EvidenceConflict   = "EVIDENCE_CONFLICT"
	SourceNotFound     = "SOURCE_NOT_FOUND"
	SourceInvalidated  = "SOURCE_INVALIDATED"
	MissingTarget      = "MISSING_TARGET"
	DependencyNotReady = "DEPENDENCY_NOT_READY"
	PermissionDenied   = "PERMISSION_DENIED"
)

// Only explicitly recoverable failures can request a different model decision.
func (r *Result) Feedback(code string) {
	r.ErrorCode = code
	var action string
	switch code {
	case InvalidArgument:
		action = "fix_arguments"
	case IncompleteNumber:
		action = "verify_number"
	case UnitMismatch:
		action = "verify_units"
	case AmbiguousEvidence:
		action = "rebind_evidence"
	case EvidenceConflict, SourceNotFound:
		action = "search_again"
	case SourceInvalidated, DependencyNotReady:
		action = "check_dependencies"
	case MissingTarget:
		action = "check_targets"
	}
	r.Correctable = action != ""
	r.Action = action
}

func Invalid(code, message string) Result {
	r := Result{Status: "invalid", Message: message}
	r.Feedback(code)
	return r
}
