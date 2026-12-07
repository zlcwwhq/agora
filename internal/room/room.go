// Package room works out what a room's members are sent, as api/cli.md's
// Rooms says: the envelope that agora room join delivers, and what it
// delivers at once. It is logic, out of the shapes of internal/post alone,
// without files, the network, or the database.
package room

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/zlcwwhq/agora/internal/post"
)

// Envelope returns the text that delivers u, as api/cli.md's The envelope
// fixes it: its unread messages alone, each after [agora ROOM] from AUTHOR
// #ID:, without its context or any line about the room or how to reply.
// Lines are separated by \n, and the last has none.
func Envelope(u post.RoomUnread) string {
	var lines []string
	for _, m := range u.Messages {
		body := strings.Split(strings.TrimSuffix(m.Body, "\n"), "\n")
		lines = append(lines, fmt.Sprintf("[agora %s] from %s #%d: %s", u.Room, post.Short(m.Harness, m.Session), m.ID, body[0]))
		lines = append(lines, body[1:]...)
	}
	return strings.Join(lines, "\n")
}

// ServerOnly reports whether u has messages and they are all the server's,
// which join holds for a while.
func ServerOnly(u post.RoomUnread) bool {
	return len(u.Messages) > 0 && !slices.ContainsFunc(u.Messages, func(m post.Message) bool { return !m.Server() })
}

// Probe returns the line that agora room join delivers once it joined room
// as member, displayed, as api/cli.md's The envelope fixes it: the only
// delivery that says how to reply.
func Probe(roomID, member string) string {
	return fmt.Sprintf("[agora %s] you joined as %s; reply in the room with: agora room say %s -m \"…\"", roomID, member, roomID)
}

// Merge groups the answers that a join got for one delivery, in the order in
// which it got them, into what it delivers at once: every unread message of
// any, once, in the order of their ids, with the context of the earliest
// that precedes them all, and the latest cursor and the furthest upto, which
// marking the delivery seen moves the cursor to. An answer without messages
// adds none.
func Merge(answers ...post.RoomUnread) post.RoomUnread {
	var out post.RoomUnread
	seen := map[int64]bool{}
	for i, u := range answers {
		if i == 0 {
			out.Room, out.Member = u.Room, u.Member
		}
		out.Cursor = max(out.Cursor, u.Cursor)
		out.Upto = max(out.Upto, u.Upto)
		for _, m := range u.Messages {
			if !seen[m.ID] {
				seen[m.ID] = true
				out.Messages = append(out.Messages, m)
			}
		}
	}
	slices.SortFunc(out.Messages, func(a, b post.Message) int { return cmp.Compare(a.ID, b.ID) })
	out.Earlier = []post.Message{}
	if len(out.Messages) == 0 {
		out.Messages = []post.Message{}
		return out
	}
	first := out.Messages[0].ID
	for _, u := range answers {
		if len(u.Messages) > 0 && u.Messages[0].ID == first {
			for _, m := range u.Earlier {
				if m.ID < first {
					out.Earlier = append(out.Earlier, m)
				}
			}
			break
		}
	}
	return out
}

// Span describes the messages of u for a line of a log, such as
// "3 messages, #40 to #42".
func Span(u post.RoomUnread) string {
	switch n := len(u.Messages); n {
	case 0:
		return "no messages"
	case 1:
		return fmt.Sprintf("1 message, #%d", u.Messages[0].ID)
	default:
		return fmt.Sprintf("%d messages, #%d to #%d", n, u.Messages[0].ID, u.Messages[n-1].ID)
	}
}
