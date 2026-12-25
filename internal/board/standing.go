package board

import "time"

const (
	// aFinish and inReach are gaps to the next place, and chased is one to the place
	// behind, in votes.
	aFinish = 5
	inReach = 25
	chased  = 15
)

// Standing is how a project stands. Projects with as many votes share a position.
type Standing struct {
	Name     string
	Votes    int
	Position int
	IsTied   bool
	// Of is how many projects there are, and Total how many votes they have together.
	Of, Total int
	// Next is the nearest place above, and First the highest. Both are nil for a
	// project that nobody is ahead of.
	Next, First *Place
	// Chaser is the nearest place below, or nil.
	Chaser *Place
	// CountedAt is when the board counted. It is zero when the board does not say.
	CountedAt time.Time
	// IsCurrent is false when the board shows an old count.
	IsCurrent bool
}

// Place is a position on the board that one or more projects have.
type Place struct {
	Names []string
	Votes int
	// Gap is how many votes it is away. That many tie, and one more overtakes it.
	Gap int
}

// IsNextFirst reports whether the nearest place above is the first one.
func (s *Standing) IsNextFirst() bool {
	return s.Next != nil && s.Next.Votes == s.First.Votes
}

// Mark is what has to differ for a standing to be news.
type Mark struct {
	Position, Votes int
	// Gap is the one to the next place, or 0 without one.
	Gap int
}

// Mark is that of s.
func (s *Standing) Mark() Mark {
	mark := Mark{Position: s.Position, Votes: s.Votes}
	if s.Next != nil {
		mark.Gap = s.Next.Gap
	}

	return mark
}

// Situation is what a standing feels like to those who vote for the project.
type Situation int

// The situations, from the one furthest behind to the one furthest ahead.
const (
	FarBehind Situation = iota
	WithinReach
	PhotoFinish
	LeadingChased
	LeadingSafe
)

// Situation sums the standing up.
func (s *Standing) Situation() Situation {
	switch {
	case s.Next == nil && (s.IsTied || s.Chaser != nil && s.Chaser.Gap <= chased):
		return LeadingChased
	case s.Next == nil:
		return LeadingSafe
	case s.Next.Gap < aFinish:
		return PhotoFinish
	case s.Next.Gap < inReach:
		return WithinReach
	default:
		return FarBehind
	}
}
