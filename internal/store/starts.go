package store

import "github.com/zlcwwhq/agora/internal/post"

// startsSQL is the condition that prefix is the start of the session in the
// column col, as post.StartsSession says.
func startsSQL(col, prefix string) (string, []any) {
	cond := "(substr(" + col + ", 1, ?) = ?"
	args := []any{len(prefix), prefix}
	if id, name, ok := post.Subagent(prefix); ok {
		// The session ends with .NAME, which has no dot, so that its last
		// dot is that one, and the part before it starts with ID.
		cond += " OR (substr(" + col + ", 1, ?) = ? AND length(" + col + ") >= ? AND substr(" + col + ", ?) = ?)"
		args = append(args, len(id), id, len(id)+1+len(name), -(len(name) + 1), "."+name)
	}
	return cond + ")", args
}

// startedSQL is the condition that the prefix in the column col is the start
// of session, as post.StartsSession says.
func startedSQL(col, session string) (string, []any) {
	cond := "(substr(?, 1, length(" + col + ")) = " + col
	args := []any{session}
	if id, name, ok := post.Subagent(session); ok {
		// The prefix is ID'.NAME, with ID' not empty and the start of ID:
		// as NAME has no dot, its last dot is the one before NAME.
		n := len(name) + 1
		cond += " OR (length(" + col + ") > ? AND substr(" + col + ", ?) = ? AND substr(?, 1, length(" + col + ") - ?) = substr(" + col + ", 1, length(" + col + ") - ?))"
		args = append(args, n, -n, "."+name, id, n, n)
	}
	return cond + ")", args
}
