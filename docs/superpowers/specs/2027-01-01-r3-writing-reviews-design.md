# R3: Self-review and manager review

Status: approved by the maintainer on 2027-01-01. Codex read a draft as the builder, and its questions are settled below.

## Goal

R2 says who writes about whom. With R3 they can write it: the person about themselves, earlier managers
a note, and the manager the review. Each side judges on its own, and both can then talk about the same
two texts.

**It would be a failure if** somebody could read a draft of someone else, if one side could read the other's
text before both are final, if a text got lost, or if one person who never finishes held up a round.

## Who can read what

| Text | Until it is final | Once it is final |
|---|---|---|
| Self-review | Only the person | The writer of the manager's review, **once that is final too** |
| Manager's review | Only its writer | The person, **once the self-review is final too** |
| Note of an earlier manager | Only its writer | The writer of the manager's review, at once. The person never sees it. |

- **Both open at the same moment,** when the second one becomes final. There is no separate step for sharing.
  Until then each side sees only whether the other is final.
- **What is open stays open and can't be changed,** whatever is decided or whoever becomes the manager later. A
  correction is a new version, which R5 adds.
- **Others read by role, and only what is open.** `reviews` is a new access in the roles, beside `goals`: "view"
  for one's team or everyone. It shows both texts and the final notes. Roles that see everything of everyone
  have it from the start, such as HR. Managers don't.
- So nobody can read one side early through a role, and then become the one who writes the other.
- **This counts for administrators too.** They read what is open, like others by role, and never the notes about
  themselves.
- **Nobody reads somebody else's draft,** whatever they may do. Whoever runs the server can read its
  database, and the documents say so.
- `reviews.manage` still opens nothing that anyone wrote.
- Whoever wrote the review can read both texts later too, as long as they work here. A new manager can't,
  unless a role lets them.
- **If nobody wrote a manager's review,** the self-review opens to whoever is the manager at that moment, with the
  final notes. Without a manager only those with access by role can read it.

## Writing

- **The first saved word begins the text,** and from then on it stays with whoever wrote it (R2).
- **Each answer is saved as one types.** The page says "Saved", or that it couldn't save and keeps trying. What
  was typed stays on the page, and leaving it with something unsaved asks first.
- **Open in two windows:** the older one is told that there is a newer text, and never overwrites it.
- Each text answer has at most 10,000 characters, and a note too. They are plain text.
- **Beside the form** are the questions' explanations, the person's goals of the period, and for the manager the
  final notes. Goals are shown as far as the writer may see them anyway (R1). A chosen writer who can't
  see them gets none.
- Somebody can write after the due date too, until the texts are open or the round has ended.

## Finalizing

- It is a step of its own. Every question that must be answered needs an answer, and so does the overall rating
  if the round has one. A form without any such question needs at least one answer, and a note needs text.
- The dialog says who can read the text then, and when.
- **Until both are final, one can take one's own back** and change it, because nobody on the other side has seen it.
- If only one of the two is asked for, it opens as soon as it is final and can't be taken back.
- A note can be written, finalized or taken back until the texts are open. Whoever writes the manager's review
  sees it as long as it is final.

## When somebody doesn't finish

**Nothing is finalized for anybody.** On the morning after each due date, those who run the round get one
message if somebody hasn't finished. The list of people has a filter "Not finished" and says for
each what is missing. A missing note doesn't count, because nobody waits for it.

They can choose for each person:

- **Give more time:** a later date for this person's self-review, manager's review or both. The manager's is never
  before the self-review, and moves with it if it has to. Notes keep the date of the round. If the round
  gets a later date than the person has, that one counts.
- **Go on without it.** These are R2's decisions "Only the manager's review" and "Only a self-review". The
  other text opens if it is final, and then this can't be undone: the dialog says so. What was begun is kept
  for its writer alone.
- For a manager's review also **another writer,** as in R2.

As in R2, nobody decides this about themselves, except administrators. Once the texts are open, nothing about who
writes can be decided anymore.

**Who is away:** if the writer has approved time off on the due date, or today if that is past, the list says
"away until Mar 3", without the kind of time off. Time off that nobody entered can't be recognized.

**Ending the round** ends the waiting for everybody. What is final opens, and unfinished drafts stay with
their writers. The dialog says how many haven't finished, and that this can't be undone for them: **what
has opened stays open, and the other side can't be written anymore,** also if the round is opened
again. For the others an opened round goes on as before.

**Somebody who leaves:** nothing opens because of it, and if they come back they go on (R2). When the round ends,
what is final opens for those who read by role, and for whoever wrote the review. The same counts for a
writer who left. For somebody who was taken out nothing ever opens, unless they are added again.

## Messages

In the app and by email, as in N1. They never have a name or anything that was written, only that there is
something to do or read, with a link.

| When | To whom |
|---|---|
| A round starts, or somebody gets something to write later: a new person, a new manager, a chosen writer | The writer, once for each round |
| 7 days and 2 days before a due date, and on that day | Whoever still has something due then |
| The texts opened | Those of the two sides who can read something new |
| The morning after a due date, if something is missing | Those who run the round |

- **Who gets a message is worked out when it is sent,** because the writer moves with the manager.
- Somebody with ten reviews gets one message and not ten.
- Nobody gets a reminder while they have approved time off. If they still haven't finished, they get one on
  their first day back.
- Nobody who left gets one. The company's switch for reminders and everyone's own setting for email count
  here too.
- After a server was down, old reminders aren't sent in a row. There is at most one.

## In the browser

- **A page for writing** with an address of its own, which messages link to. Goals and notes are beside the
  form on a desktop, and can be opened above it on a phone.
- **To write** in Reviews leads there, and says "Final" with what it waits for.
- **About me** has the self-review and, once it is open, the manager's review, also of earlier rounds.
- **Both texts** are shown question by question. For a question to both, the answers are side by side, and
  below each other on a phone.
- **A tab "Reviews" in the profile** for those who may read by role.
- In the round, each person's line says what is final, what is late, who is away, and a date of their own.
- The sentences that nobody can write yet are gone.

## The log

Who finalized or took back a text about whom, who got more time, and who read a text by role. Never an answer,
a rating, or that somebody saved a draft.

## Approaches

**When each side sees the other's text**

- **Both at once, when both are final (chosen by the maintainer).** Neither colours the other. They talk about
  the differences when they meet.
- **The manager reads the self-review first.** Nothing is forgotten, but it colours the rating.
- **The manager shares it when they want.** They can talk first, but may hold it back or forget it.

**When a due date has passed**

- **Tell those who run the round, and automatic finalizing as a setting later (chosen by the maintainer).**
  The careful way first. The [follow-up issue](https://github.com/occupysaas/serenehr/issues/82) has the settings.
- **Both now.** The hardest cases, such as somebody on leave or a server that was down, in an item that is
  already large.
- **Nothing but ending the round.** One person could hold up everybody.

## Checks

- Every text in every state, asked for by: the person, the writer, an earlier manager, a manager whose review
  was given to somebody else, the next manager up, another manager, a colleague, somebody with `reviews`
  for their team and for everyone, somebody with only `reviews.manage`, an administrator who is one of the two
  sides, and somebody who left. In the pages, the lists, the counts, the messages and the log.
- Both finalize in the same moment. One takes theirs back while the other finalizes.
- The manager changes, or the writer is replaced, between loading the page and the first saved word.
- Somebody who reads by role becomes the manager or the chosen writer, gives the review away and gets it back.
- Two windows, a lost connection, an expired sign-in, and the longest text.
- A round that is ended and opened again, with one side final, both and none.
- More time, going on without a text, and only one of the two asked for.
- Reminders with a new manager, somebody on leave, ten reviews, a server that was down, and no mail server.
- No text and no name in any message, and no text in the log.
- Browser tests on a desktop and a phone, light and dark, in German and Hebrew, with long texts.
- The upgrade check gets a round with both texts. 2,000 people are timed by hand.

## Not here

- Automatic finalizing (the follow-up issue). Comments, confirming and corrections (R5). Colleagues (R4).
  Comparing ratings (R6).
- Reviews in reports or exports, files in an answer, and formatted text.
- Text written by AI.

## Calls to check

1. **Changed from what we discussed:** those who read by role, such as HR, wait until both texts are open. Before,
   I had said that they could read each one as soon as it is final. But then one of them could read the
   self-review, become the manager or the chosen writer, and write the review knowing it.
2. The rule for the two sides also counts for administrators. Notes about oneself are never shown, not even
   to an administrator.
3. Notes are shown to the manager while they write.
4. Reading by role is in the log. Reading one's own review, or one that one wrote, isn't.
5. What opened by ending a round, or by going on without a text, stays open. The missing text can't be written
   anymore, even if the round is opened again.
6. Whoever wrote a review can read both texts later. A new manager can't without a role.
7. If there is only a self-review, today's manager can read it once it is final.
8. Those who run a round see that somebody is away on a due date and until when, but not why.
9. The overall rating must be given if the round has one.
