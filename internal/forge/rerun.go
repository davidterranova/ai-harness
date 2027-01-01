package forge

// RerunRefusedError is returned by a rerun that the platform refuses for another cause than a missing right:
// the run has not ended, it is too old, or its workflow is disabled.
type RerunRefusedError struct {
	// Reason is the platform's reason, in its own words.
	Reason string
}

func (e *RerunRefusedError) Error() string { return "the platform refused the rerun: " + e.Reason }
