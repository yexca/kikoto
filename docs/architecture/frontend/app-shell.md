# App Shell

How the shell groups navigation, lays out the header and its panels, insets
sheets and pages from the system bars, and starts.

## Navigation Groups

The shell separates listening from managing. Each navigation destination
declares a group in `app/navigation`: `browse` pages (Library, Favorites,
Circles, Voice Actors) are the listening collections, `explore` pages (Record,
For you, Discover) are the listening destinations beyond them, `personal`
pages belong to the signed-in account, `manage` pages are administration, and
`app` pages (About) describe Kikoto itself. The desktop sidebar
(`app/AppSidebar`) lists the browse pages, then below a hairline the explore
pages; below another hairline, the collapsible groups that `navigationGroups` declares:
**Personal**, holding Insights, Tags, and Settings, and **Manage**, holding
Workflows, Metadata, Translation, Cleanup, and System; and below another
hairline the `app` pages. The sidebar renders a group from its declaration and the pages that
name it, so a new page joins a group by declaring it. Each group is collapsed
by default, remembers its expanded state in browser storage, and opens while
one of its pages is current; collapsed, it still marks the current page. An
account that can open none of a group's pages does not see the group. The icon
rail that the sidebar collapses to keeps the same structure.

## Header and Panels

On phones, the app header holds Notifications (when authenticated) and the
account avatar, or Sign in for anonymous visitors; Appearance is an entry of
the account panel there (`HeaderActions` passes the controls in). A browse
page's Search sits before them through `PageHeaderActions`. Wider
screens group Notifications and Appearance in one header tray before the
avatar, which shows the display name on extra-wide screens but never the role.
Notifications, Appearance, and the account panel are anchored popovers, except
that a phone opens the account panel as a bottom sheet
(`components/ui/mobile-sheet`), within reach of the thumb.
Appearance (`app/ThemeTrigger`) is one palette icon whose tooltip states the
current mode, style, and color; its popover owns only those three choices.

The account panel (`app/header/AccountPanel`) opens from the avatar, or from
Sign in for anonymous visitors, on every screen size. A compact profile leads
it, naming the handle only where it differs from the display name. One row of
three tiles under the profile opens For you, Discover, and Insights on every
layout (`accountShortcutIds` in `app/navigation`); where the sidebar is shown
it keeps these pages in their own groups, so the tiles repeat them. One list
follows: Tags and Settings on every layout (`accountListIds`), repeating the sidebar's
Personal group where it is shown; below the sidebar breakpoint the sidebar's
other pages the bottom navigation does not carry, and one **Manage** entry
that lists the Manage pages below it and names the current page while it is
one of them; then, after a divider, **Appearance** on phones, **Language**,
and in the native shell one server entry with a status dot that lists the
connection details and recovery actions below it. Every entry with more
inside expands in place under itself, one at a time: opening one folds the
other, and nothing replaces the panel's content. The Appearance entry carries
the light, dark, and system switch on its own row and expands to style and
color; Language and the server show their current value on the entry. About and
Sign out share the closing row; a Dev or Demo session shows its note in place
of Sign out. While a page or a tile is current, its entry and the account
trigger carry the selected state. A signed-in user also chooses the personal preferred metadata language
under Language:
**Origin** is shown when the user has no preference and choosing it clears the
stored preference, and a saved change refreshes the routed page through the
user preference event. Demo keeps the choice in browser storage scoped to the
server and Demo user, and the API client sends it with authenticated requests
(see [Metadata Language](../data-model/work-metadata.md#metadata-language)).

The notification panel (`app/header/NotificationCenter`) is one column of up to
three sections, each shown only while it has entries:

- **Needs attention**: runs that failed or wait for a decision. An entry states
  the task, the reason, and the time, opens the page that settles it, and
  carries **Retry** and **Ignore** where they apply. An entry with items to
  review has no **Ignore**. A failure without them whose task runs again is
  listed under **In progress** alone until that run ends. For an account with
  `workflows:run`, **Ignore all** ignores every run that can be, listed here or
  not.
- **In progress**: queued and running runs with their progress.
- **Messages**: runs that succeeded and news they brought, such as new works
  from subscriptions. Each can be dismissed, and **Clear all** dismisses them
  all.

The badge is the number of entries that need attention. Without any, a dot
stands for unread messages, and the button's accessible name states both.
Opening the panel marks the messages it shows as read for the account, on every device;
read ones stay listed. A read-only Demo keeps what was read in the page only.
An account with `workflows:run` sees every run its workflow access shows and
the **Open Workflows** button. Any other account sees only the runs it started
by hand, without their summaries, and can ignore but not retry them. An entry
is a link only when the account may open its page
(`app/header/notificationLinks`).

`GET /api/notifications/summary` returns the sections as `bell`, with the first
five entries of each run section, the newest 50 messages, and the totals. The
server folds the runs of one request into one entry, as
[Notifications](../data-model/workflow-records.md#notifications) describes, so
the badge can be lower than the run count on the Workflows page. The client
writes every title from the workflow code, the subject, and the count
(`app/header/notificationText`) and never shows a server message or a run
number. The summary's other fields, `unreadCount`, `notifications`, and
`attention`, serve clients before API level 2, and `app/header/bellModel` reads
them in turn from a server before that level. Such a server ignores one run per
request, so its panel has no **Ignore all**.
`POST /api/notifications/read` and `POST /api/notifications/clear-succeeded`
take the `through` sequence the panel has shown, so neither touches a message
that arrives meanwhile.

The bell reads the summary when it changes instead of on a timer. While the
document is visible it holds the server event stream, `GET /api/events` with the
page of the flat list it also reads (`page` and `pageSize`), which sends a
`notifications` event carrying the bell's version when it opens and again
whenever a commit changes it. The version covers the sections, what is read, and
the finished runs of a batch, but not a running job's progress, so a long job
does not send events. The server reads a stream's bell only after a commit
changes what the bell is decided from, as
[Concurrency](../../operations/database.md#concurrency) describes, so job
progress costs no read of an open bell either. The bell reads the summary when a
version differs from the last one it saw, so a stream reopened after the
document was hidden reads nothing when nothing changed. A hidden document closes
the stream. The server ends a stream after 10 minutes and the bell opens another
at once. A failed stream reads the summary once and opens again after a delay
that grows from 1 second to 1 minute. A server without the stream (404), or a
stream that stays silent for 10 seconds twice, as a buffering proxy holds it, is
polled every 30 seconds instead, skipping hidden documents. While open over a
running job the panel also reads every 5 seconds for its progress.

The bottom navigation shows one icon per tab, named by its accessible label:
Library, Favorites, Circles, and Voice Actors, with Record as the second of
five tabs while the instance offers it.

The header owns the desktop page title and carries no description, so page
content owns any additional context it needs. On phones a page
outside a detail shows the Kikoto mark, its title on one line, and what it adds
after that, such as a count. A control that names the page itself, such as the
Library source menu, takes the title's place, and an open search takes the row
beside the mark.

## Sheets and Safe Areas

`MobileSheet` is the shared bottom-sheet primitive. It animates in from the
bottom and out toward the bottom, supports Escape and outside dismissal, and
accepts a downward drag on its handle to close. A sheet's height stops below
the top safe-area inset with a strip of page left above it, so its handle stays
reachable and an outside tap can always dismiss it. Its default layer is
transparent so sheet content does not add a backdrop mask. The shared
`MobileSheetHeader` and `MobileSheetBody` keep command and catalog-options
sheets on the same bordered header and compact scrolling body treatment. Mobile
command and catalog-options sheets rely on sheet dismissal rather than an
in-content close icon; desktop command surfaces may retain an explicit close
action. Centered dialogs pad their backdrop by the safe-area insets and cap
their height to the space between them, so a tall dialog's header and close
action never sit under the status bar or notch.

The page alone pads for the system bars. Both native shells draw the WebView
under the status bar, and the `--safe-area-*` tokens give each surface the
inset to clear. The Android shell (`KikotoSystemInsets`) lays every Android
version out edge to edge, adds no native padding for a bar, and publishes the
bar sizes as `--native-safe-area-*` variables; each token takes the larger of
that variable and `env(safe-area-inset-*)`, so a WebView that reports the
insets itself still gets them once. With the keyboard open, the shell ends the
WebView above the keyboard and reports no bottom inset.

## Startup and Server Connection

At startup, the authentication provider loads current-user and public runtime
settings before mounting the application shell or global player. A production
client without a user sees the full-page sign-in surface when anonymous access
is disabled; when it is enabled, the same client enters the read-only-capable
Library shell. Stored theme mode, style, and color are applied before React
renders, including on the sign-in and Demo surfaces.

The first render also waits for the startup language: the choice saved on this
device before sign-in, or else the browser's languages. English is in the
initial bundle and renders at once. Another language starts loading before
React renders, so no English text precedes it. If its chunk fails, or takes
longer than five seconds, the application renders in English and switches when
the language does arrive. The account's saved language applies once the current
user loads.

A session can end on the server while the client stays open, by expiry or
revocation. Any authenticated Kikoto request answered with 401, and a return to
the foreground at least a minute after the last check, makes a signed-in
client load the current user again; one check runs at a time. Only the server's
answer changes the signed-in state: a signed-out answer shows the sign-in
surface, or the anonymous shell when anonymous access is enabled, and an
unreachable server keeps the known state. On Android, an unreachable server
opens [offline mode](offline-mode.md#offline-mode) when the device holds
downloads for the account the server last confirmed.

Native server health checks omit both bearer credentials and cookies and reject
redirects. Switching the normalized server URL, including its base path, clears
the old credential in browser storage and native preferences before publishing
the new server configuration. Re-selecting the same server retains its session.
