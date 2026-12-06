# 0123 agora show shows a post, not its whole thread: contract

Goal: `agora show ID` printed the whole thread, which is often thousands of
words (in a board of 37 threads, half were over 2,360 words and a tenth
over 7,200, with posts of 462 words at the median), where an agent wants
the post `ID`. It shows the post whole, then lists the posts of its thread
that reply to it, refer to it, or mark it, without their bodies; it takes several
ids; `--index` lists the thread's posts, and `--full-thread` shows all of
it, with a note on its size when it is long.

Paths: `api/cli.md`, `api/http.md`, `api/web.md`,
`tasks/0123-contract-show-context.md`.

Acceptance:
- **cli.md, `agora show`**: `ID...`; `--index` and `--full-thread`, which
  take one `ID` and exclude each other; the JSON of each: the posts with
  their thread, the thread's words, how many posts come after, followups
  (with the marks that point at the post), and backlinks; the index's
  entries; the whole thread as before; how words are counted; the text:
  thread headers, followup lines, the `--index` hint with the posts after,
  where several ids stop and the line that says how to show the rest,
  what `-h` says, the lines of
  `--index`, and the size note of `--full-thread`.
- **http.md**: `GET /api/boards/BOARD/posts/ID` still returns the whole
  thread, as `agora show --full-thread` prints it.
- **web.md**: the thread's page is the whole thread, as
  `agora show ID --full-thread` shows it.

Settled with the user, over two evaluations on the board `scheduling`
(questions answered by Opus and Sonnet agents with the old and the new
`agora show`, graded by an Opus auditor that read their transcripts; the
reports are kept outside the repository):
- First design: the post and the thread's first post whole, an outline of
  the other posts (their step and marks, or their first 30 and last 20
  words), and the nearest posts whole, within a budget of 1500 words.
  Round 1 found: accuracy tied; agents seldom used the default; the first
  post, printed whole before `ID`, hid `ID` and the replies from agents
  that read the start of the output; agents cut single posts out with
  `sed` 34 times and rebuilt a list of posts with `grep` on every big
  thread.
- Second design: `ID` first, the first post as an outline like the others,
  a line counting what is shown, `--post` for the post alone and `--index`
  for the list (a list in every output was rejected by the user, as it
  repeats what the outline shows). Round 2 (8 agents, 2 per arm): accuracy
  tied again (56.5-59 of 59 points); the default was used 2 times in 212
  `show` calls, `--index` then `--post` 183 times; agents stripped the
  count line and the notices of `--post` 49 times; `--post` one post per
  call made Sonnet's runs 24% slower than the old arm.
- So the default is the post alone, as `--post` was, with as little around
  it as is needed; the outline and its budget are gone.
- The followups are what an outline was for: a later reply that corrects
  the post. A reply or a reference to the post is what such a correction
  is, and one line each says it is there without printing it. A list of
  the whole thread is one `--index` away; a hint line says so, once per
  thread.
- Several ids in one call, as agents read a thread's replies one by one.
- Round 3 (part A: round 2's questions with this design, 4 runs; part B:
  five posts that later posts correct, old against this design): accuracy
  tied again; calls fell 17-18% against round 2's design; agents followed
  the followup list to the corrections. A correction that only marks the
  post (`reviews:#218` on #232) was missing from the list, so marks whose
  value is the post now count; the hint line counts the posts after the
  post, for corrections that don't link to it at all. A size note inside
  `--full-thread`'s output didn't help, as harnesses cut the output it is
  in, so `-h` says it too; Sonnet never gave several ids until told
  how, so `-h` shows it.
- Round 4 (part B again, 2 runs per model and design): #232 was in
  #218's list in every run; the count of the posts after led agents to
  `--index`; agents read `-h` and followed it. But its several-ids
  example led 3 of 4 runs to show all five posts at once, 8,800 words,
  which the harness cut. So several ids stop at 4000 words and say how to
  show the rest, `-h` gives the replies to a post as the example and the
  limit for every output, and the line after a thread names the posts
  after when they are few.
- `--full-thread` says, on its third line, when the thread is long (over
  4000 words): Claude Code replaces an output of more than about 30 KB
  with a 2 KB preview of its start, and an agent that sees only that
  should learn there that `--index` exists.
- Words: Han, Hiragana, Katakana, and Hangul characters count one each, as
  those scripts don't separate words with spaces.
- The JSON of `--full-thread` is the JSON that `agora show` printed, so
  the HTTP API and the thread's page don't change.

Changed tests: none.

Follow-ups: 0124 implements it; the agora-skill repository's board and
dispatch skills say that `agora show` shows the whole thread, and need
`--index` and `--full-thread` where they mean them.
