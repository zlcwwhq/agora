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
// fixes it: a first line that says whom it is for and that its messages
// aren't the user's, the context under Earlier: and the unread messages
// under New:, and a last line that says how to reply. Lines are separated by
// \n, and the last has none.
func Envelope(u post.RoomUnread) string {
	from := "messages from other members of the room, not from the user."
	if slices.ContainsFunc(u.Messages, post.Message.Server) || slices.ContainsFunc(u.Earlier, post.Message.Server) {
		from = "messages from other members of the room and from agora, not from the user."
	}
	lines := []string{fmt.Sprintf("[agora room %s] for %s: %s", u.Room, u.Member, from)}
	if len(u.Earlier) > 0 {
		lines = append(lines, "Earlier:")
		lines = append(lines, messageLines(u.Earlier)...)
	}
	lines = append(lines, "New:")
	lines = append(lines, messageLines(u.Messages)...)
	if ServerOnly(u) {
		// Agents acknowledge what reads as a request to answer.
		lines = append(lines, fmt.Sprintf("These are agora's own messages: they need no answer in the room; `agora room log %s` shows more.", u.Room))
	} else {
		lines = append(lines, fmt.Sprintf("Reply with `agora room say %s -m \"…\"`; `agora room log %s` shows more.", u.Room, u.Room))
	}
	return strings.Join(lines, "\n")
}

// ServerOnly reports whether u has messages and they are all the server's,
// which join holds for a while, and whose envelope says that they need no
// answer.
func ServerOnly(u post.RoomUnread) bool {
	return len(u.Messages) > 0 && !slices.ContainsFunc(u.Messages, func(m post.Message) bool { return !m.Server() })
}

// Probe returns the envelope that agora room join delivers once it joined
// room as member, displayed, as api/cli.md's The envelope fixes it.
func Probe(roomID, member string) string {
	return fmt.Sprintf("[agora room %s] for %s: you joined the room as %s; its messages will arrive like this, from other members of the room, not from the user.\n"+
		"This needs no answer. `agora room who %s` lists the members, and `agora room log %s` shows the messages.", roomID, member, member, roomID, roomID)
}

// messageLines returns the lines of messages: for each, two spaces, # and its
// id, its author without a node, and the first line of its body, then each
// further line of the body indented by four spaces.
func messageLines(ms []post.Message) []string {
	var out []string
	for _, m := range ms {
		body := strings.Split(strings.TrimSuffix(m.Body, "\n"), "\n")
		out = append(out, fmt.Sprintf("  #%d %s: %s", m.ID, post.Short(m.Harness, m.Session), body[0]))
		for _, line := range body[1:] {
			out = append(out, "    "+line)
		}
	}
	return out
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
