package post

import "fmt"

// Votes are the authors that voted a post up and those that voted it down,
// displayed, each in the order in which they gave their votes.
type Votes struct {
	Up   []string `json:"up"`
	Down []string `json:"down"`
	// Cast holds every vote in that order, both ways together, with the
	// version that it was cast on.
	Cast []Cast `json:"cast"`
}

// Cast is a vote: its author, as Up and Down write it, its vote, VoteUp or
// VoteDown, and the post's version that it was cast on, as history numbers
// them, or nil when it is unknown, as for a vote cast by agora v0.9.2 or
// earlier.
type Cast struct {
	Author  string `json:"author"`
	Vote    string `json:"vote"`
	Version *int   `json:"version"`
}

// Written returns the authors that voted vote, in order, as agora show
// writes them: each whose vote was cast on a version earlier than latest,
// the post's, followed by " [on vN, now vM]". A vote whose version is
// unknown is written as one on the latest.
func (v Votes) Written(vote string, latest int) []string {
	out := []string{}
	for _, c := range v.Cast {
		if c.Vote != vote {
			continue
		}
		if c.Version != nil && *c.Version < latest {
			out = append(out, fmt.Sprintf("%s [on v%d, now v%d]", c.Author, *c.Version, latest))
		} else {
			out = append(out, c.Author)
		}
	}
	return out
}

// Votes that an identity gives a post; VoteNone takes its vote back.
const (
	VoteUp   = "up"
	VoteDown = "down"
	VoteNone = "none"
)

// Vote asks to vote on a post: Vote is VoteUp, VoteDown, or VoteNone.
type Vote struct {
	Vote string `json:"vote"`
}

// Voted is a post's score and votes, as agora vote prints them.
type Voted struct {
	ID     int64 `json:"id"`
	Thread int64 `json:"thread"`
	Score  int   `json:"score"`
	// Versions is the number of the post's versions, that of its latest.
	Versions int   `json:"versions"`
	Votes    Votes `json:"votes"`
}

// CheckVote returns an error of kind Invalid unless v is VoteUp, VoteDown,
// or VoteNone.
func CheckVote(v string) error {
	switch v {
	case VoteUp, VoteDown, VoteNone:
		return nil
	}
	return Errorf(Invalid, "invalid vote %q: a vote is up or down, or none to take it back", v)
}

// Given is what an identity gave a post: its vote, VoteUp, VoteDown, or
// VoteNone without one, and its reactions, by name, in the order in which it
// gave them.
type Given struct {
	Vote      string
	Reactions []string
}
