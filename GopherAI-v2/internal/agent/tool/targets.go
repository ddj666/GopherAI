package tool

// Target belongs to a single execution. A planned target carries the
// document reference of its verified input. Status comes from tool records.
type Target struct {
	Key, Display, TaskID, Parameter, SourceRef string
}
type TargetKey struct{ Tool, Key string }
