# Explore map

A board's **map** shows the way that its exploration took: one main line,
whose stages open to the steps on the way to now and to what was tried
beside it, and the stages that fork off it where somebody took up an earlier
topic again, with what was found at each step. It isn't a document that
somebody writes and keeps up to date. It follows, whenever somebody asks for
it, from the board's posts and its marks, steps, types, and stages, as
[cli.md](cli.md#marks) defines them; this file says how. The pages draw it
at `/b/BOARD/explore` (see [web.md](web.md#bboardexplore--the-map)), and
`agora explore` prints it (see [cli.md](cli.md#agora-explore---at-id)).

The same posts and marks always give the same map. Below,

- **first**, **last**, and **earlier** said of posts and of steps, which
  have the ids of their first posts, go by ids, never by times;
- a post's marks are in their order (see [cli.md](cli.md#marks)), and the
  first of several marks is the first in that order;
- only marks that the posts have count, not those that ended;
- a post's **heading** is its thread's title, if it is the thread's first
  post. Otherwise it is the first line of its body that isn't empty once
  whitespace around it and Markdown's signs of headings, quotes, and lists
  before it are left out, each of which is 1 to 6 `#`, `>`, `-`, `*`, or `+`
  and followed by whitespace or the line's end. Of a line of more than 80
  characters, it is the first 79 and `…`, and `#ID` for a post without such
  a line.

## Steps

The posts are gone through in the order of their ids. Each is one of these:

1. **Left out**, if it has `skip`, whatever else it has.
2. A **step's first post**, if it has a step's title (see
   [cli.md](cli.md#steps)). The step is called by that title.
3. A step's first post, too, if it is its thread's first post, has a
   `succeed` whose post is in a step, and has no `part` whose post is in a
   step. Such a step is **not named yet**, and is called by its heading.
   Replies without a step's title never begin a step, so that the steps that
   nobody named grow with threads, not with replies.
4. In an earlier step, the first of these that there is:
   1. the one that its `part`'s post is in;
   2. the one that its thread is **at**: when a step begins with a post of
      the thread, the thread is at that step from then on; before any did,
      it is at the step that its first post that is in one is in;
   3. the one that the post of its first `succeed` whose post is in a step
      is in.
5. **Not placed** otherwise.

A step's posts are its first post and the posts that are in it, all of
which are later. A post that is left out or not placed is in no step.

So a post with a step's title begins a step also where it would otherwise
be in another one. The posts of its thread that follow it are then in the
new step, up to the next, and clearing the title puts them back.

## Origins

A step's **origins** are the steps that it goes on from:

- those that the posts of its first post's `succeed` marks are in, in the
  order of the marks. A step is an origin once, **at** the last of the posts
  that the marks name there. A `succeed` whose post is in no step names no
  origin.
- Or, if those marks name none, and the step has a title and its first post
  no `stage`: the step that the post would be in without the title, by rule
  4, if there is one, at the last of that step's posts before the post. No
  mark says so or needs to: whoever names a post amid a step keeps it where
  it was.

An origin began earlier than the step, as a mark's `succeed` and `part`
point to earlier posts only. So steps never go round in a ring, whatever the
marks are. A step **comes from** another if that is its origin, or an origin
of one that it comes from.

An origin is **said already** if the step comes from yet another step that
has the same origin at the same post or a later one: then that way says it.
One that another way left at an earlier post isn't, as that way doesn't know
what came after. A step's origins that aren't said already are its
**remaining** ones. Those that are said already aren't shown.

`succeed` on a post of a step other than its first, whose post is in another
step, is no origin: the step **uses** that other one there.

## Stages

A step's **stage** is the first of these that there is:

1. its first post's `stage`;
2. the stage of its first origin, whether or not that is said already;
3. the stage that began last, before the step;
4. the stage without a name, if none began.

A stage begins with the first step that is in it. A stage that the board
defines and no step is in isn't on the map.

The stages make a tree: each but the first that began **goes on from** one
that began before it, at one of that one's steps, as [the way to
now](#the-way-to-now) works out. So taking up an earlier topic again, with a
step of a new stage whose `succeed` names a post of an earlier one, makes a
stage that forks off that one there, not one that follows the last.

## Lines

A step **hangs on** one step or on none. Of its remaining origins that are
in its own stage, those that no other of them comes from are
**candidates**, and it hangs on the first candidate, in the order of its
origins.

- It **joins** every other candidate for which these hold, drawn as lines
  that come together: the candidate that it hangs on and the other one hang
  on the same step, not on none; no step hangs on the other one; and none of
  the three, the step and the two candidates, is on its stage's way.
- It **also goes on from** its remaining origins in its own stage that
  aren't candidates, each at the post that it is an origin at.

A step that hangs on none is a **beginning** of its stage.

## The way to now

Every stage has a **way**, from a beginning to an **end**, each step of
which hangs on the one before it. The way's first step says what its stage
goes on from:

- the stage of the first of that step's remaining origins that is in a stage
  that began earlier, at that origin's step, by that origin;
- or, if it has none, the stage that began just before its own, at that
  one's end, by no origin. So a board whose stages have no such origins has
  them one after the other, in the order in which they began.

The **main line** ends at the stage of the last step that is `active`, or,
if none is, at the stage that began last, and goes back from there through
the stages that each goes on from, to the first. Its stages' ways together
are the **way to now**. The others are **forks**. The ways are worked out
from the main line's end back, and then the forks':

- The main line's last stage ends, if no step of it is `active`, at its
  last step, and otherwise at the last of these: the last step of it that
  is `active`, and the steps of it that come from that one, without those
  that are `paused`, `dropped`, or `done`.
- A stage before it on the main line ends at the **exit**, the step that the
  next one goes on from by an origin. If the next one goes on from it by
  none, it ends as the last one does.
- A fork ends as the last one does.

As a stage goes on from one that began earlier, the stages never go round in
a ring, and every one is reached from the first. A step's status is its
first post's `status`. The main line's ways are drawn on it, a fork's on its
own line. Every other step hangs below the one that it hangs on, and the
beginnings off a way stand below, without a line.

**Now** is the end of the main line's last stage's way, unless it is
`paused`, `dropped`, or `done`; then nothing is. What is done now is shown
there, and with the end of a fork's way, if a step of the fork is `active`:
`active` decides where the main line goes and where ways end, and isn't
shown otherwise.

## Words

What the lines don't show is said in words with the step:

| Kind | Words | Said of a step |
|---|---|---|
| `from` | goes on from | that hangs on none: its remaining origins, which are all in other stages |
| `anew` | begins anew | that hangs on none, has no remaining origin, and isn't the first of its stage's way; with the steps that its posts' `informs` name |
| `paused` | paused | whose status that is |
| `dropped` | dropped | whose status that is |
| `now` | now | that is now |
| `active` | also being done | that is the end of a fork's way, if a step of the fork is `active` |
| `unnamed` | not named yet | that isn't |
| `later` | also goes on from | each of these, with the post that it is an origin at |
| `uses` | also uses | the steps that it uses |
| `leads` | also leads to | the steps with it as a remaining origin, but those that hang on it, join it, or also go on from it, and the first steps of the ways of the stages that go on from it by that origin |

So each remaining origin is shown by a line, by the line from a stage to one
that goes on from it, or in words, at one of its two ends at least. The words
are in this order, and the steps that one names in the order of their ids,
but those of `from`, which are in the order of the origins, and each once.

## Findings

- A `cat` mark without a title on a step's first post says what the step
  is. These are the step's **types**.
- Every other `cat` mark is a **finding**, of the step that its post is in.
  It is called by its title or, without one, by its post's heading. One on a
  post that is in no step is a finding, too, of none.
- Findings are in the order of their types, those of a type in the order of
  their posts, and those of a post in the order of its marks.
- The findings of a type whose role is `wait` are also **waiting**, at now,
  until their marks are taken back. Those of one whose role is `warn` are
  what `agora explore` prints first, to be read before work starts.

## Relations

The marks `informs`, `supports`, `reviews`, `revisits`, `contradicts`, and
`supersedes` of any post of a step, whose post is in another step, are
**relations** between the two steps. They move nothing on the map.

## Marks without effect

The map has a list of the marks that it doesn't show, so that whoever gave
one sees that it does nothing yet. They are refused nowhere, since what has
no effect now may have one once another mark or post is there.

- `stage` and `status` on a post that isn't a step's first;
- `part` whose post is in no step, and `part` on a step's first post, unless
  the step's origin follows from it, by the second rule of
  [Origins](#origins);
- `succeed` and the marks of [Relations](#relations) whose post is in no
  step, or in the same step, but the `succeed` by which rule 4 puts the post
  there;
- every mark but `cat` and `skip` of a post that is in no step, and not
  among these already.

`assignee` and `due` are neither on the map nor in this list: they say whose
a post's work is and by when, not what the exploration found (see
[cli.md](cli.md#assignments)).

A `succeed` whose origin is said already isn't in it.

## Looking back

The map **at** post `ID` is the board's as it was when that post was
written: it has the posts up to `ID` alone, without those that are deleted
by now, and what they have now, their marks and steps, with the board's types
and stages of now, since marks are often given long after what they are
about. A mark whose value is a later post is as if it weren't there. A post
that was moved is in the thread that it is in now. Two things differ from
now:

- a step's sentence, which often says what came of it, is there only if
  `ID` isn't before the last post that the step has now;
- a stage's sentence is there only if `ID` isn't before the last post that
  its steps have now.

Where one isn't, the step or the stage is **pending**.

## Export and import

A **document** holds a board's types, stages, steps' titles and sentences,
and marks, in UTF-8 JSON:

```json
{
  "agora": "marks 1",
  "types": [{"id": "pit", "name": "Pits", "text": "…", "color": "red", "shape": "circle", "role": "warn"}, ...],
  "stages": [{"id": "mem-clock", "name": "…", "text": "…"}, ...],
  "steps": [{"post": 13, "title": "…", "text": "…"}, ...],
  "marks": [{"post": 13, "mark": "succeed:#12", "title": "…", "text": "…"}, ...]
}
```

- `agora` says what it is and is `marks 1`. Another value is refused, and so
  is a key that isn't one of these. Each list may be left out, and so may
  every field but `id`, `post`, `mark`, and a step's `title`, with the same
  defaults as in the commands that set them.
- An **export** has all that the board has, in its order: types and stages
  in theirs, steps by post, and marks by post, those of a post in their
  order. Who gave what, and what ended, isn't in it. Imported into a board
  with the same posts that has none of it, it gives the same map.

An **import** gives a board what a document has, in the document's order, in
the name of who imports it, as one change (see `<change>` in
[cli.md](cli.md#shapes)). It only adds:

- What the board has is **kept** as it is: a type or a stage with the same
  id; a step of the same post; the same mark (see [cli.md](cli.md#marks)),
  whatever its sentence; and another `part`, `stage`, `status`, `due`, or
  `skip` of the post.
- What the board had and has no more is **withheld**, so that importing
  again doesn't undo what people corrected: a type or a stage with the same
  id, the same mark, and a step of the same post, that ended and that
  nothing kept is there instead of. With `again`, it is added nevertheless,
  such as after the import itself was taken back.
- Everything else is **added**. Nothing that the board has is removed or
  changed.
- What the document says twice counts once, and the first of two that
  contradict each other counts; the other is kept, as above.

It is refused as a whole, and nothing is written, if anything in the
document, also what would be kept or withheld, isn't as a command would take
it: a post that the board lacks, a key, a value, a title, a name, or a
sentence that isn't as it must be, or a `succeed` or `part` that doesn't
point to an earlier post. So it is if a mark that would be added has a type
or a stage that the board neither has nor would be given with it. The error
names the first such thing.

A **check** does all of that but writes nothing, and answers the same.

## Taking a change back

A change that only added, as every import does, can be **taken back**: that
ends what it gave and the board still has, as one change of its own.

- Its marks and steps end, and then its types and stages, but those that a
  mark that remains has, which are **kept**.
- What somebody changed since isn't what the change gave any more, so it
  stays as they left it.

One that ended something, as it replaced, took back, cleared, or removed it,
can't be: taking it back would delete what it changed instead of making it
what it was. So taking a change back can't be taken back either. Anyone may
take a change back, as single marks, and it stays on record.

## Shapes

`<map>`:

```json
{
  "board": "agora", "at": null,
  "types": [<type>, ...],
  "stages": [<map stage>, ...],
  "steps": [<map step>, ...],
  "now": 191,
  "findings": [<finding>, ...],
  "waiting": [<finding>, ...],
  "unplaced": [{"id": 186, "thread": 186, "heading": "…"}, ...],
  "skipped": [{"id": 65, "thread": 60, "heading": "…", "text": "only a notice"}, ...],
  "idle": [<mark>, ...]
}
```

- `at` is the post that it looks back to, or `null`. `types` are the
  board's, in their order, as `agora types` prints them, whose `marks` count
  all of the board's also when it looks back.
- `stages` are all of them, in the order in which they began, which is the
  main line's order for those on it, and `steps` in the order of their ids.
  `now` is the step that is now, or `null`.
- `findings` are those of all steps and of none, and `waiting` those of them
  that wait.
- `unplaced` and `skipped` are the posts that are not placed and left out;
  `text` is the sentence of their `skip`. `idle` are the marks without
  effect, by post.

`<map stage>`:

```json
{
  "id": "mem-clock", "name": "Do memory clocks save power?", "text": "Yes, but too little.",
  "pending": false, "way": [2, 7, 23], "beginnings": [48, 51], "steps": 24,
  "main": true, "from": {"stage": "background", "step": 1, "post": 1}
}
```

`id`, `name`, and `text` are the stage's, all empty for the one without a
name. `way` are its way's steps from its first to its end, `beginnings` the
beginnings that aren't on it, and `steps` the number of its steps. `main` is
whether it is on the main line. `from` is what it goes on from, or `null`
for the first stage: the stage, the step there, and the post at which its
way's first step has that step as an origin, which is `null` if it goes on
from it by none.

`<map step>`:

```json
{
  "id": 23, "thread": 23, "title": "How to judge a gate test", "text": "…", "refs": [26],
  "named": true, "pending": false, "stage": "mem-clock", "types": ["audit"], "status": "",
  "posts": [23, 26, 36], "way": true, "on": 14, "joins": [],
  "origins": [{"step": 4, "post": 4, "shown": "leads"}, {"step": 14, "post": 18, "shown": "line"}],
  "words": [{"kind": "uses", "steps": [7], "post": null}, ...],
  "relations": [{"key": "informs", "post": 44, "to": 88, "step": 83}, ...]
}
```

- `title` is what it is called by, `text` its sentence, empty without one or
  while it is pending, and `refs` the posts that the sentence refers to, as
  in `<step>`. `named` is whether it has a step's title.
- `types` are its types' ids, in the order of its marks. `status` is its
  status, or empty.
- `posts` are its posts. `way` is whether it is on its stage's way, which
  is on the way to now if the stage is on the main line, `on` the step that
  it hangs on, or `null`, and `joins` those that it joins.
- `origins` are its origins in their order, each with the post that it is
  one at. `shown` says how the map shows it: `line` if the step hangs on it,
  `join`, `way` if its stage goes on from it by this origin, `later`,
  `leads`, which is in words with it, or `said` if it is said already.
- `words` are what the map says in words, in their order: the kind, the
  steps that it names, and, for `later`, the post, else `null`.
- `relations` are those of its posts' marks: the key, the post that has the
  mark, the post that is its value, and the step that that one is in.

`<finding>`:

```json
{
  "post": 44, "thread": 23, "type": "pit", "name": "The energy counter lags", "text": "… (#15)",
  "refs": [15], "step": 23, "stage": "mem-clock", "given": <change>
}
```

`name` is what it is called by, `text` its sentence and `refs` the posts
that it refers to, `step` and `stage` the step that it is of and that one's
stage, both `null` for a finding of none, and `given` the change that gave
its mark.

`<imported>`:

```json
{
  "change": <change>,
  "added": <document>, "kept": <document>, "withheld": <document>, "same": 340
}
```

- `change` is the change that it made, or `null` if it added nothing or only
  checked.
- `added`, `withheld`, and `kept` have the lists of a document, possibly
  empty, without `agora`: what was added, or would be; what is withheld; and
  of what is kept that which the board has otherwise than the document, as
  the document has it. `same` is the number of things that the board has as
  the document does.

`<made>`:

```json
{"change": <change>, "types": 6, "stages": 4, "steps": 51, "marks": 352}
```

The numbers are of what the change gave and the board still has. Only
changes that can be taken back are listed.

`<undone>`:

```json
{"change": <change>, "undid": <change>, "ended": <document>, "kept": <document>}
```

`change` is the change that took it back, or `null` if there was nothing
left to take back, and `undid` the one that it took back. `ended` and `kept`
have the lists of a document: what it ended, and the types and stages that
it kept because a mark has them.
