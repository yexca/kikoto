# Run Lists

How the run lists present workflow runs, what needs attention, and the details of one run.

## Run Lists

The run lists under the Workflows page's cards are the run log: they list
every run as the administrators' diagnostic view; features with their own
pages show their runs there too. The Translation page reads Translate with
AI runs and items through `/api/translation/runs` and
`/api/translation/items`, open to accounts with `library:write` without
`workflows:run`, and a work's Manage lyrics lists its transcriptions. Items
take one or more `view` values (review, active, attention, history) and list
each view in the order given, so a work's Translate with AI dialog reads all
four in one request; `workId` narrows them to the work's family.
`POST /api/translation/batch` queues the coverage view's batch: the same
request without lyrics for each of at most 1,000 `workIds`, one run per work.
It returns each work's run and item count, or the code that refused it, such
as `nothing_to_translate`, and a refused work does not stop the others.
`POST /api/translation/runs/{id}/cancel` cancels a queued or running
`ai_translation` run under the [ownership rule](workflows-page.md#workflow-permissions).
Each returned translation run carries `canCancel`, which controls whether
the Translation page offers the action. Each language of a run carries its
`stage` (queued, translating, review, stopped, or done), the `done` items that
have settled out of its `total`, and the `count` the stage names, so the page
states a language's progress as the server worked it out from the item states.
Notification Center attention rows for a Translate with AI run open the
Translation page's Stopped view, and those for a transcription open its work.
Running (the active queue the cards read) sits above the tabs while it holds
a run and stays there on every tab. **Operations**, the default tab, holds the
cards and then Next, the triggers of every workflow; Running and Next each
show five entries and **Show all** the rest. **Needs attention**
(`?tab=attention`, `view=attention`) lists the runs waiting for a decision in
server pages of twenty, with an empty state, and its tab counts them; beside
its tab it offers [stale-run recovery](fetch-queue-and-review.md) to accounts
with `workflows:run` and `sources:write`, and to Demo disabled, and
**Ignore all** while a listed run can be dismissed (see
[Needs Attention](#needs-attention)). Next
lists only enabled triggers: interval triggers by their next run, then those
still waiting for one, then Startup, After, and folder triggers. A paused trigger is
left out, since it runs nothing; an operation's trigger dialog still lists it
for resuming. A ranking pull's dispatcher is always enabled and stores no
interval, since the ranking lists plan its `next_run_at`; Next treats a
schedule trigger without an interval as planned by the server, lists it only
while it has a next run, and shows that time in place of a condition. The operations' triggers carry a switch that pauses them and
an edit button that opens their operation's trigger dialog; another
workflow's triggers name the trigger and link to where it is configured: the
Discover panel of a ranking pull, Availability Watch, or the subscription
refresh, and System → Library for a source presence check. **History**
(`?tab=history`) lists the runs that ended and wait for nothing
(`view=history`) newest first in server pages of twenty; a status filter
narrows it to failed runs (`&status=failed`, `view=failed`), a workflow
filter to one workflow (`&workflow=<code>`), including the workflows that have
no card, and a search field matches the workflow name, the trigger reason, and
the run's subject (`&q=`). A workflow that the Discover page configures
states so above its runs and links there. A row, a card's state, or a notice
on the page opens full run details (`?tab=<tab>&run=<id>`) beside the tab
shown from 1280px: the details stay in view and scroll on their own, and
Close, Escape, or selecting the row again closes them and returns focus to the
row. Choosing another row replaces the open run, and another tab or History
filter closes it. Below 1280px an open run takes the place of the running list
and the tabs, and the mobile layout returns through the header back action.
A link from another page names only the run (`?run=<id>`), since the run may
have ended by the time it is followed. The run details carry `view`, the list
that holds the run for the viewer (`running`, `attention`, or `history`), and
the page shows the run alone until it knows it. An ended run then gains its tab
in the address; an active one opens beside Operations, under Running. A run
keeps its list while it stays open, also when it ends. The bell names the list
of an ended run itself. Opening a run on the page is a history entry, so
Back returns to the list and filters it was opened from; closing a linked run
leaves its list. `/runs`, `/activity`, and `/workflows?activity=1` redirect here with their run;
their ended-run lists (`history`, `completed`, `logs`, `failed`) open
History with that list's workflow (`?runsOf=`, or `?workflow=` on
`/activity`), their `attention` list opens Needs attention, and their other
lists open Operations; an earlier `?tab=now` opens Operations. Events, candidates, progress,
retries, and cancellation are available within the
[run details](#run-details).

The four workflows the Discover page configures (the DLsite and remote source
ranking pulls, Availability Watch, and the subscription refresh) have no row on
the Workflows page, so each Discover settings panel states the workflow's
latest run in one line: never run, queued or running, or how and when the run
ended, with a link to that run. Every run of the workflow counts,
whoever or whatever started it, so the Watch's line includes the checks an
updated source list queued. The line shows for every account that can open
the settings. The time and the link need `workflows:run`, which the workflow
status (`GET /api/workflow-status`, whose `latestRun` states the line) and the
run lists require; an account without it sees the run's status as the
settings endpoint reports it, without a time or link. A failed run is named
as failed with its link always visible. The line never repeats the run's error
text; the reason is in the run's details. A manual run from these settings
(**Refresh all**, **Pull now**, **Refresh now** on the Rankings view and in the
settings, and the Watch's checks) reports itself in a notice that opens the
run it queued, or the run lists when it queued several, such as a
DLsite pull and a remote source pull. Whether an account may start a run
follows the endpoint's own permission and nothing more: `metadata:sync` for
the subscription refresh and the ranking pulls; `workflows:run` with
`metadata:sync` for an Availability Watch check. Demo shows the lines and
starts nothing.

A run record's `subject` names the one target the run acts on, read from its
input: a work code for Fetch, Track, ASR, LLM translation, Translate with AI, folder edit, media
cache, local media delete, single-work metadata refresh, and a metadata sync
of one work; the circle code for a circle catalog sync or a circle-scoped
metadata sync; the series id for a series catalog sync; the voice actor's name
for a voice catalog sync or a voice-scoped metadata sync; and the remote
source's name for a source presence check, a remote ranking pull, or a
per-source cache cleanup. Runs over many targets have an empty subject. Run
titles append the subject to the workflow name, and History's search matches
it.

Running contains running and queued runs; Needs attention contains
terminal runs with unresolved candidates, pending metadata issues, or a
failure that nobody dismissed and no later run settled (see
[Needs Attention](#needs-attention)). History contains every other run that
ended. Nothing in either list changes a run's recorded result.

## Failure Reasons

A run that failed or finished partial carries a `failureCode`, the stable
reason `internal/workflow` lists in `failure.go`. The code comes from the type
of the error that stopped the run, which `internal/runfailure` classifies:
transport errors and HTTP statuses of a source, file system errors, database
locks, and errors that name their own code. It never comes from a message's
text. A run whose failures have more than one cause, or a cause no type
names, has an empty code, and so does a run recorded without one.
The code holds no path, address, or upstream text; the protected detail stays
in the step's error and the diagnostic log.

The page states the reason and what to do about it in the viewer's language,
from `runFailureReason` and `runFailureAdvice` in
`features/workflows/runFailure.ts`. Without a code, or with a code the client
does not know, the run details show the failed step's own error instead.

## Needs Attention

Runs of one task are runs of the same workflow whose recorded input asks for
the same thing, apart from who asked, why the run was queued, and options that
do not change its target, such as the scan depth. A run whose input does not
say what it was for, such as one without recorded input, is a task of its own.
Every database backup is one task, whether the schedule or an account started
it. A failure leaves Needs attention once a later run of its task ended,
whatever its result, so repeated failures show only the latest and a success
removes them all. A later failure that the viewer is not shown, such as one of
another account's private workflow, hides none of theirs. A run that covers
only what changed or is missing is another task than the complete run of its
target: an incremental scan, index, or catalog refresh, or a metadata sync of
missing works. A later complete run that succeeds removes its failures as well,
while one that fails does not, and an incremental success never removes the
failure of a complete run. A cancelled run says nothing about its task.
`failureCount` counts how many times in a row the task has failed up to that
run, and is 0 for a run that did not fail.

A later run never hides an unresolved candidate or a pending metadata issue.
A dedicated metadata-sync failure with recorded issue outcomes leaves
attention when those issues are resolved. The successful-attempt boundary
prevents a later failure from reopening an older resolved association. Run
records expose `pendingMetadata` and its retryable share,
`pendingFailedMetadata`.

Dismissals belong to the viewer; they cannot dismiss an active run, an
unresolved candidate, or a retryable metadata failure. A run whose remaining
metadata issues are all not-found outcomes can be dismissed, while the issues
stay in the Metadata issue list. `POST /api/workflow-runs/review` dismisses the
runs in `runIds`, or every run the viewer can dismiss without it, skips the
others, and answers with how many it dismissed and what remains. The list's
`dismissible` count says whether **Ignore all** has anything to do.

Each row states why the run waits: the candidates to review, the metadata
issues, or the failure reason, with the number of consecutive failures. It
offers **Retry** where the run's `canRetry` is set, which the server decides by
the checks the retry endpoint makes (for a server before API level 2, which
does not say, the run details decide by workflow and status), **Ignore** where
a dismissal can end it, and **Open metadata issues**. A retry that starts a new
run leaves the row in place, naming that run, until it ends. The failure is
settled by how that run ends, as by any other run of the task: it stays when
the retry is cancelled, or when the retry joined a run that was already queued
and covers less. Demo keeps these actions read-only.

## Run Details

A run that failed or finished partial opens with its outcome: the reason, the
step that failed, how often the task failed in a row, and what to do. Beside
it are **Retry**, **Open metadata issues**, and the settings page the reason
points to: remote sources, the proxy for a workflow that reads the metadata
provider, storage, Cache & Fetch, translation and transcription services, or
Cleanup for a full disk. A button shows only to accounts that can use it. The
steps that did not succeed follow, the others fold into one line, and times,
trigger, and step and job counts come after them. A
succeeded, cancelled, or active run opens with its times and counts and lists
every step. Every run ends with the diagnostic log.

What the server recorded about a step is its own English text. It is folded
under **Message from the server**, since the reason above says why in the
viewer's language; without a known reason the outcome shows it open. A skipped
or manually cancelled step shows only its status.

Steps of built-in workflows have translated names, keyed by step type; a step
of a custom definition, or of a type the client does not know, keeps the name
its run recorded.
