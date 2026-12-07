package post

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Marks' keys, as api/cli.md's Marks says.
const (
	KeySucceed     = "succeed"
	KeyPart        = "part"
	KeyInforms     = "informs"
	KeySupports    = "supports"
	KeyReviews     = "reviews"
	KeyRevisits    = "revisits"
	KeyContradicts = "contradicts"
	KeySupersedes  = "supersedes"
	KeyCat         = "cat"
	KeyStage       = "stage"
	KeyStatus      = "status"
	KeySkip        = "skip"
	KeyAssignee    = "assignee"
	KeyDue         = "due"
)

// MarkKeys are the keys, in the order in which api/cli.md lists them.
var MarkKeys = []string{
	KeySucceed, KeyPart, KeyInforms, KeySupports, KeyReviews, KeyRevisits, KeyContradicts, KeySupersedes,
	KeyCat, KeyStage, KeyStatus, KeySkip, KeyAssignee, KeyDue,
}

// Statuses are the values of KeyStatus.
var Statuses = []string{"active", "paused", "dropped", "done"}

// Types' colors, shapes, and roles.
var (
	Colors = []string{"red", "green", "violet", "amber", "gray"}
	Shapes = []string{"circle", "diamond", "square"}
	Roles  = []string{"warn", "keep", "wait", "none"}
)

// The defaults of types' colors, shapes, and roles.
const (
	DefaultColor = "gray"
	DefaultShape = "circle"
	DefaultRole  = "none"
)

// The most characters of marks' and steps' titles, of types' and stages'
// names, and of their sentences.
const (
	MaxMarkTitle = 40
	MaxSentence  = 280
)

// Change is a request that changed a board's marks, steps, types, or
// stages, as api/cli.md's <change> shape.
type Change struct {
	ID      int64  `json:"id"`
	Time    string `json:"time"`
	Author  string `json:"author"`
	Carrier string `json:"carrier"`
	Model   string `json:"model"`
}

// Mark is a mark of a post, as api/cli.md's <mark> shape.
type Mark struct {
	Post int64 `json:"post"`
	// Mark is the mark as agora mark takes it, KEY:VALUE or skip.
	Mark string `json:"mark"`
	Key  string `json:"key"`
	// To is the post that is its value, or nil, and Word the word that is.
	To    *int64  `json:"to"`
	Word  string  `json:"word"`
	Title string  `json:"title"`
	Text  string  `json:"text"`
	Refs  []int64 `json:"refs"`
	Given Change  `json:"given"`
	// Ended is the change that took it back or replaced it, or nil.
	Ended *Change `json:"ended"`
}

// Step is a post's step, as api/cli.md's <step> shape.
type Step struct {
	Post  int64   `json:"post"`
	Title string  `json:"title"`
	Text  string  `json:"text"`
	Refs  []int64 `json:"refs"`
	Given Change  `json:"given"`
	Ended *Change `json:"ended"`
}

// Type is a board's type, as api/cli.md's <type> shape.
type Type struct {
	Board string `json:"board"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Color string `json:"color"`
	Shape string `json:"shape"`
	Role  string `json:"role"`
	// Marks is the number of the board's marks that have it.
	Marks int     `json:"marks"`
	Given Change  `json:"given"`
	Ended *Change `json:"ended"`
}

// Stage is a board's stage, as api/cli.md's <stage> shape.
type Stage struct {
	Board string  `json:"board"`
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Text  string  `json:"text"`
	Marks int     `json:"marks"`
	Given Change  `json:"given"`
	Ended *Change `json:"ended"`
}

// MarkRequest asks to give a post marks, or to take them back. A nil Title
// or Text wasn't given.
type MarkRequest struct {
	Marks []string `json:"marks"`
	Title *string  `json:"title,omitempty"`
	Text  *string  `json:"text,omitempty"`
	Undo  bool     `json:"undo,omitempty"`
}

// Marked is a post's marks, as agora mark prints them.
type Marked struct {
	ID     int64  `json:"id"`
	Thread int64  `json:"thread"`
	Marks  []Mark `json:"marks"`
}

// StepChange asks to set a post's step. A nil field keeps its value.
type StepChange struct {
	Title *string `json:"title,omitempty"`
	Text  *string `json:"text,omitempty"`
}

// Stepped is a post's step, or nil, as agora step prints it.
type Stepped struct {
	ID     int64 `json:"id"`
	Thread int64 `json:"thread"`
	Step   *Step `json:"step"`
}

// TypeChange asks to define or change a type. A nil field keeps its value,
// or gets a new type's default.
type TypeChange struct {
	Name  *string `json:"name,omitempty"`
	Color *string `json:"color,omitempty"`
	Shape *string `json:"shape,omitempty"`
	Role  *string `json:"role,omitempty"`
	Text  *string `json:"text,omitempty"`
}

// StageChange asks to define or change a stage, as TypeChange does a type.
type StageChange struct {
	Name *string `json:"name,omitempty"`
	Text *string `json:"text,omitempty"`
}

// MarkArg is a mark as a request names it. To is the post that is its
// value, or 0, and Word the word that is, or empty. HasValue is false for a
// key alone, which only taking back may name, and for skip.
type MarkArg struct {
	Key      string
	To       int64
	Word     string
	HasValue bool
}

// String returns the mark as agora mark takes it.
func (m MarkArg) String() string {
	switch {
	case !m.HasValue:
		return m.Key
	case m.To != 0:
		return fmt.Sprintf("%s:#%d", m.Key, m.To)
	}
	return m.Key + ":" + m.Word
}

// KeyTakesPost reports whether the values of key are posts.
func KeyTakesPost(key string) bool {
	switch key {
	case KeyCat, KeyStage, KeyStatus, KeySkip, KeyAssignee, KeyDue:
		return false
	}
	return slices.Contains(MarkKeys, key)
}

// KeyTakesEarlier reports whether the values of key are earlier posts.
func KeyTakesEarlier(key string) bool { return key == KeySucceed || key == KeyPart }

// KeySingle reports whether a post has at most one mark of key.
func KeySingle(key string) bool {
	return key == KeyPart || key == KeyStage || key == KeyStatus || key == KeyDue || key == KeySkip
}

// ValidDefID reports whether s is a type's or a stage's id.
func ValidDefID(s string) bool { return namePattern.MatchString(s) }

// CheckDefID returns an error of kind Invalid unless s is the id of a type
// or a stage, as noun says.
func CheckDefID(noun, s string) error {
	if ValidDefID(s) {
		return nil
	}
	return Errorf(Invalid, "invalid %s %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter", noun, s)
}

// ParseMark parses a mark, KEY:VALUE or skip, or, with bare, a key alone.
func ParseMark(s string, bare bool) (MarkArg, error) {
	key, value, has := strings.Cut(s, ":")
	m := MarkArg{Key: key, HasValue: has}
	if !slices.Contains(MarkKeys, key) {
		return m, Errorf(Invalid, "invalid mark %q: want KEY:VALUE, such as succeed:#13 or cat:pit, or %s; the keys are %s", s, KeySkip, strings.Join(MarkKeys, ", "))
	}
	if key == KeySkip {
		if has {
			return m, Errorf(Invalid, "invalid mark %q: %s has no value", s, KeySkip)
		}
		return m, nil
	}
	if !has {
		if bare {
			return m, nil
		}
		return m, Errorf(Invalid, "the mark %s needs a value: want %s:%s", key, key, valueOf(key))
	}
	switch {
	case KeyTakesPost(key):
		id, err := ParseID(value)
		if err != nil {
			return m, Errorf(Invalid, "invalid mark %q: the value of %s is a post, such as %s:#13", s, key, key)
		}
		m.To = id
	case key == KeyStatus:
		if !slices.Contains(Statuses, value) {
			return m, Errorf(Invalid, "invalid mark %q: a status is %s", s, orList(Statuses))
		}
		m.Word = value
	case key == KeyAssignee:
		id, err := ParseAssignee(value)
		if err != nil {
			return m, Errorf(Invalid, "invalid mark %q: %v", s, err)
		}
		m.Word = id
	case key == KeyDue:
		if err := CheckDue(value); err != nil {
			return m, Errorf(Invalid, "invalid mark %q: %v", s, err)
		}
		m.Word = value
	default:
		noun := "type"
		if key == KeyStage {
			noun = "stage"
		}
		if err := CheckDefID(noun, value); err != nil {
			return m, Errorf(Invalid, "invalid mark %q: %v", s, err)
		}
		m.Word = value
	}
	return m, nil
}

func valueOf(key string) string {
	switch {
	case KeyTakesPost(key):
		return "#13"
	case key == KeyCat:
		return "TYPE"
	case key == KeyStage:
		return "STAGE"
	case key == KeyAssignee:
		return "HARNESS/SESSION"
	case key == KeyDue:
		return "TIME"
	}
	return "(" + strings.Join(Statuses, " | ") + ")"
}

// orList joins words as "a, b, or c".
func orList(words []string) string {
	return strings.Join(words[:len(words)-1], ", ") + ", or " + words[len(words)-1]
}

// Parse returns the marks that the request names, each once, with an error
// of kind Invalid if it isn't as it must be, whatever the board has, which is
// incorrect usage of agora mark.
func (r MarkRequest) Parse() ([]MarkArg, error) {
	if len(r.Marks) == 0 {
		return nil, Errorf(Invalid, "no mark: want KEY:VALUE, such as succeed:#13 or cat:pit, or %s", KeySkip)
	}
	var args []MarkArg
	for _, s := range r.Marks {
		m, err := ParseMark(s, r.Undo)
		if err != nil {
			return nil, err
		}
		if slices.Contains(args, m) {
			continue
		}
		if !r.Undo && KeySingle(m.Key) && slices.ContainsFunc(args, func(o MarkArg) bool { return o.Key == m.Key }) {
			return nil, Errorf(Invalid, "a post has at most one %s", m.Key)
		}
		args = append(args, m)
	}
	one := args[0].Key
	if len(args) != 1 {
		one = ""
	}
	switch {
	case r.Title != nil && one != KeyCat:
		return nil, Errorf(Invalid, "only a single %s mark has a title", KeyCat)
	case r.Text != nil && r.Undo:
		return nil, Errorf(Invalid, "a sentence doesn't name a mark to take back")
	case r.Text != nil && one != KeyCat && one != KeySkip:
		return nil, Errorf(Invalid, "only a single %s or %s mark has a sentence", KeyCat, KeySkip)
	}
	return args, nil
}

// Args is Parse, with the title and the sentence, nil without one.
func (r MarkRequest) Args() (args []MarkArg, title, text *string, err error) {
	if args, err = r.Parse(); err != nil {
		return nil, nil, nil, err
	}
	if title, err = given("the mark's title", r.Title, MaxMarkTitle); err != nil {
		return nil, nil, nil, err
	}
	if text, err = given("the mark's sentence", r.Text, MaxSentence); err != nil {
		return nil, nil, nil, err
	}
	return args, title, text, nil
}

// given is optionalLine for what may not be given.
func given(what string, s *string, most int) (*string, error) {
	if s == nil {
		return nil, nil
	}
	t, err := optionalLine(what, *s, most)
	return &t, err
}

// CheckOn returns an error of kind Invalid unless the post id may have the
// mark m, as far as their ids say.
func (m MarkArg) CheckOn(id int64) error {
	switch {
	case m.To == 0:
		return nil
	case KeyTakesEarlier(m.Key) && m.To >= id:
		return Errorf(Invalid, "#%d can't %s: %s points to an earlier post", id, m, m.Key)
	case m.To == id:
		return Errorf(Invalid, "#%d can't %s: a post's mark points to another post", id, m)
	}
	return nil
}

// optionalLine checks a title, a name, or a sentence, which what names, of
// at most most characters, and returns it without surrounding whitespace.
func optionalLine(what, s string, most int) (string, error) {
	if !utf8.ValidString(s) {
		return "", Errorf(Invalid, "%s isn't valid UTF-8", what)
	}
	t := strings.TrimSpace(s)
	if strings.ContainsFunc(t, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
		return "", Errorf(Invalid, "%s must be a single line without control characters", what)
	}
	if n := utf8.RuneCountInString(t); n > most {
		return "", Errorf(Invalid, "%s has %d characters, more than %d", what, n, most)
	}
	return t, nil
}

// line is optionalLine for what can't be empty.
func line(what, s string, most int) (string, error) {
	t, err := optionalLine(what, s, most)
	if err == nil && t == "" {
		err = Errorf(Invalid, "%s is empty", what)
	}
	return t, err
}

// field replaces *to with what *from becomes, if from isn't nil.
func field(to *string, from *string, check func(string) (string, error)) error {
	if from == nil {
		return nil
	}
	v, err := check(*from)
	if err == nil {
		*to = v
	}
	return err
}

// Apply returns the title and the sentence of a post's step after c, given
// those that it has, empty if it has no step.
func (c StepChange) Apply(title, text string) (newTitle, newText string, err error) {
	if c.Title == nil && c.Text == nil {
		return "", "", Errorf(Invalid, "nothing to set: want a title, a sentence, or both")
	}
	if err := field(&title, c.Title, func(s string) (string, error) { return line("the step's title", s, MaxMarkTitle) }); err != nil {
		return "", "", err
	}
	if err := field(&text, c.Text, func(s string) (string, error) { return optionalLine("the step's sentence", s, MaxSentence) }); err != nil {
		return "", "", err
	}
	if title == "" {
		return "", "", Errorf(Invalid, "the post has no step: a step needs a title")
	}
	return title, text, nil
}

// Def is what a board defines of a type or a stage. A stage's Color, Shape,
// and Role are empty.
type Def struct{ Name, Color, Shape, Role, Text string }

// NewType is the type id before anything is said of it.
func NewType(id string) Def {
	return Def{Name: id, Color: DefaultColor, Shape: DefaultShape, Role: DefaultRole}
}

// Check returns an error of kind Invalid unless the color, the shape, and
// the role are ones that a type may have.
func (c TypeChange) Check() error {
	for _, f := range []struct {
		what  string
		value *string
		words []string
	}{{"color", c.Color, Colors}, {"shape", c.Shape, Shapes}, {"role", c.Role, Roles}} {
		if f.value != nil && !slices.Contains(f.words, *f.value) {
			return Errorf(Invalid, "invalid %s %q: want %s", f.what, *f.value, orList(f.words))
		}
	}
	return nil
}

// Apply returns d after c.
func (c TypeChange) Apply(d Def) (Def, error) {
	if err := c.Check(); err != nil {
		return Def{}, err
	}
	d, err := StageChange{Name: c.Name, Text: c.Text}.apply("type", d)
	for _, f := range []struct{ to, from *string }{{&d.Color, c.Color}, {&d.Shape, c.Shape}, {&d.Role, c.Role}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	return d, err
}

// Apply returns d after c.
func (c StageChange) Apply(d Def) (Def, error) { return c.apply("stage", d) }

// apply is Apply for the name and the sentence of what noun says.
func (c StageChange) apply(noun string, d Def) (Def, error) {
	if err := field(&d.Name, c.Name, func(s string) (string, error) { return line("the "+noun+"'s name", s, MaxMarkTitle) }); err != nil {
		return Def{}, err
	}
	err := field(&d.Text, c.Text, func(s string) (string, error) { return optionalLine("the "+noun+"'s sentence", s, MaxSentence) })
	return d, err
}

// NoType is the error for a type that a board lacks, NoStage for a stage.
func NoType(kind Kind, board, id string) error {
	return Errorf(kind, "board %s has no type %q: agora types lists its types, and agora types set %s defines it", board, id, id)
}

// NoStage is the error for a stage that a board lacks.
func NoStage(kind Kind, board, id string) error {
	return Errorf(kind, "board %s has no stage %q: agora stages lists its stages, and agora stages set %s defines it", board, id, id)
}

// RefPiece is a piece of a sentence: text, which is a reference to the post
// To unless that is 0.
type RefPiece struct {
	Text string
	To   int64
}

// SplitRefs splits a sentence at its references, as Refs finds them, to the
// posts of refs.
func SplitRefs(s string, refs []int64) []RefPiece {
	var out []RefPiece
	plain := blankCodeSpans(s)
	from := 0
	for i := 0; i < len(plain); i++ {
		var prev byte
		if i > 0 {
			prev = plain[i-1]
		}
		id, n, ok := RefAt(prev, plain[i:])
		if !ok || !slices.Contains(refs, id) {
			continue
		}
		if i > from {
			out = append(out, RefPiece{Text: s[from:i]})
		}
		out = append(out, RefPiece{Text: s[i : i+n], To: id})
		i += n - 1
		from = i + 1
	}
	if from < len(s) {
		out = append(out, RefPiece{Text: s[from:]})
	}
	return out
}
