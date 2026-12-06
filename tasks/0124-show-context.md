# 0124 agora show shows a post, not its whole thread

Goal: implement 0123: `agora show ID...` shows each post whole, then lists
the posts of its thread that reply to it, refer to it, or mark it,
without their bodies; `--index` lists the thread's posts, and `--full-thread` shows the
whole thread, with a note on its size when it is long.

Paths: `internal/post/`, `internal/cli/`, `README.md`,
`tasks/0124-show-context.md`.

Acceptance:
- `internal/post`: `Words` counts a text's words as 0123 does;
  `ShownIn` is a post of a thread with the thread's words, how many posts
  come after it, its followups (the posts that reply to it, whose body
  refers to it, or that have a mark whose value is it, saying which),
  and the backlinks to it; `Fit` is how many of several posts to print
  within 4000 words of bodies; `IndexOf` lists the thread's posts with their
  words, step, and marks; `ThreadWords` counts a thread's words.
- `internal/cli`: `agora show` takes one or more ids, each shown once in
  the order given, from one request per thread; `--index` and
  `--full-thread` take one id and exclude each other. The text prints a
  thread's header once, with its words, each post as before, unmarked,
  then a line for each followup (saying the marks that point at the post
  when it doesn't reply to it) and each backlink, and a hint to `--index`
  with how many posts come after, named when at most 8, after the
  thread's last post when it has more than one; with several ids it
  stops at 4000 words and says how to show the rest; `agora show -h` says what 0123 says it says;
  `--index` prints a line for each post; `--full-thread` prints the thread
  as `agora show` did, its header with its words, and a note after the
  header when the thread has more than 4000 words. Its JSON is what
  `agora show --json` printed. The server doesn't change.
- `README.md`: `agora show` shows posts with the replies to them.
- `make verify` passes.

Changed tests: the existing tests that read a thread through `agora show`
(`TestEndToEnd`, `TestMarkCommands`, `TestDetectedModelOnPosts`,
`TestNameCommands`, `TestReaderCommands`, `TestVoteCommand`,
`TestReactWithGitHubsReactions`, and `postOf` in `threads_test.go`) now
call `agora show --full-thread`, which prints what `agora show` printed;
0123 declares that `agora show` without it no longer prints the thread.

Tests, which fail on 0123's commit:
- `internal/post`: `TestWords`, `TestOpening`, `TestIndexOf`,
  `TestShownIn`, `TestFit`.
- `internal/cli`: `TestShowPost`: the JSON and text of `agora show` for
  one id and for several, followups, those that only mark the post,
  backlinks, and the `--index` hint with the posts after; where several
  ids stop; `-h`; `TestComeAfter`;
  `--index`; `--full-thread` and its note; the usage errors.
