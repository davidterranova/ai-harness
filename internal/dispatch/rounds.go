package dispatch

// The review round limits. The cap is how many reviews that request changes the reviewer may post
// before the ticket stops for a human; the ceiling bounds the review rounds one command may grant. A
// repository sets them with limits.review_rounds and limits.max_review_rounds in project.yaml.
const (
	// DefaultReviewRounds is the review round cap of a repository that sets no limits.review_rounds.
	DefaultReviewRounds = 3
	// DefaultMaxGrantedRounds is the most review rounds one command may grant in a repository that
	// sets no limits.max_review_rounds. It is the ceiling of a grant, not the cap.
	DefaultMaxGrantedRounds = 5
)

// reviewRounds is the review round cap: the repository's, or DefaultReviewRounds.
func (s *Service) reviewRounds() int {
	if s.States != nil && s.States.Project.ReviewRounds != nil {
		return *s.States.Project.ReviewRounds
	}
	return DefaultReviewRounds
}

// grantCeiling is the most review rounds one command may grant: the repository's, or
// DefaultMaxGrantedRounds.
func (s *Service) grantCeiling() int {
	if s.States != nil && s.States.Project.MaxReviewRounds != nil {
		return *s.States.Project.MaxReviewRounds
	}
	return DefaultMaxGrantedRounds
}
