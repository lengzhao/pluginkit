package launch

// UsageError identifies routing or flag failures, not application failures.
// Framework callers use fixed reasons and flag names, never raw argument values.
type UsageError struct {
	Flag   string
	Reason string
}

func (e *UsageError) Error() string {
	if e.Flag != "" {
		return e.Flag + ": " + e.Reason
	}
	return e.Reason
}
