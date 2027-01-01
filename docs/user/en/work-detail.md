# Work Detail

[English](../en/work-detail.md) · [简体中文](../zh-Hans/work-detail.md) · [繁體中文](../zh-Hant/work-detail.md) · [日本語](../ja/work-detail.md) · [한국어](../ko/work-detail.md)

Work detail presents metadata, editions, file trees, source availability, and
playback actions for one work.

## Multilingual titles

The editor's **Title** section lists Japanese, Simplified Chinese, Traditional Chinese, English, and Korean, each in a full-width row, then **Fallback**: the title every language without a manual title of its own shows in place of the provider title, without changing the edition or description. The original language has an `origin` badge, and the currently displayed metadata language has a `current` badge; both can appear on the same row. A row's own manual title is editable text; provider and inherited titles stay grey hints and are never saved unchanged. Each row's label line marks a manual or edited title, or names the current source of an inherited one. Save sends only changed fields and title languages; clearing an existing manual title, or choosing Revert on its row, removes that scope when you save, while clearing an inherited hint makes no change. The same editor opens from Metadata → Works.

The metadata language menu includes known editions, languages with their own manual title or description, and accepted translations marked **LLM**. An LLM choice changes metadata presentation on the same work; it does not add an official edition or media version. Original-language fallback preserves the declared origin language, including unknown origins. See [title and description precedence](../../architecture/data-model/overrides-normalized-fields-bundles.md#manual-overrides-and-titles).

When DLsite has no record of a work and a remote source filled it, the detail notice says **Filled from a remote source** and lists which values each source filled. A remote title comes after DLsite in the title order and before the work's own title. It declares no language, so it adds no language choice and keeps its text unchanged; the title editor names its source.

For provider display, any non-original edition in the work family is a translation, including third-party translations. Only one leading DLsite language-edition label, such as `【简体中文版】` or `【ドイツ語版】`, is removed by its format. Labels such as `【ASMR】`, interior labels, and manual titles remain intact. Each edition entry keeps its own title, including unsupported languages. Raw provider titles and snapshots remain unchanged. Cards, detail, language choices, search results, and new playback queues share the display rule; all manual titles remain searchable. Introductions are rendered verbatim as plain text and follow the selected edition unless a manual description replaces them. A manual language without a matching edition uses the original introduction.

## Translate with AI

**Translate with AI** fills in what a work lacks in other languages: its title and description, the names of its shared tags, the display names of its local files and folders, and the lyrics of its local tracks. Everything is translated by an LLM provider. Lyrics are translated only from a lyrics file the track already has; a track without lyrics is first transcribed in [Manage lyrics → Transcribe](#transcribe). Accounts with library write permission open it from Source info while the local source is selected, beside **Manage lyrics** and **Edit display names**, or from **More** in the metadata editor's footer after saving or discarding their edits. Titles, descriptions and shared tag names also need metadata sync permission; a category the account cannot translate is shown unavailable with the reason, and the other categories stay usable. Demo opens it with what the work really lacks and example models, sends nothing, and cannot start a translation.

The dialog has three tabs: **Translate**, **Lyrics** when the work has local tracks the account can write lyrics for, and **Results**. Choose one or more target languages at the top of **Translate** or **Lyrics**; the work's original language is marked. The table on **Translate** lists each category against the chosen languages, with how many objects lack a value in that language, a check where nothing is missing, × where the translation model cannot translate what is missing, and the counts of a category that is not selected dimmed. Every category starts selected, and only what is missing is sent:

- **Title** and **Description** are missing in a language that has no edition, manual value or AI translation.
- **Shared tag names** are counted tag by tag. A tag name is shared by every work with the tag, so the cell names how many works show it, and a name already queued from another work is counted as in another task rather than sent again.
- **File and folder display names** are counted name by name. Names in the original language are skipped, and so are names without words, such as `Track01` or `mp3`. A translated name changes only what the directory shows; files keep their real names.
- **Lyrics** are counted track by track. **Choose tracks and source lyrics** in the row, with how many tracks are chosen, opens the **Lyrics** tab: a table of the local tracks against the lyrics languages. A green cell has lyrics in that language, and a red cell has none; a selected target shows a plus. A track without lyrics in any language says **No lyrics** and has nothing to translate from. Each track translates from its lyrics in the original language, then its fallback lyrics, then its first other language, and that cell is marked as the source; click another green cell in the row to translate from that file. **All missing**, the default, chooses every missing cell of the chosen languages. Choosing a cell, a source or a checkbox switches to **Custom**, which sends only the chosen cells and keeps them when the target languages change; **All missing** starts over. The checkbox in a target language's head chooses that language for every track that can create it, and the checkbox before a track chooses every target language that track can create; each clears them again once all are chosen. A remote lyrics file that matches a track by name counts as its fallback lyrics and is marked with a cloud; reading it requires administrator opt-in and remote fetch permission.

A model whose service declares its translation directions, such as a Kikoto Helper model, translates only those. Titles, descriptions, tag names and display names translate from the work's original language, and each track's lyrics from the language its source file is assigned in. A cell the model cannot translate shows × and cannot be chosen, a track reads lyrics the model can translate when it has some, and the warning under the translation model names the chosen languages it translates into from no language at all. Fallback lyrics have no declared language, so they translate into any target the model declares, and the **Lyrics** tab says how many tracks read them. The server checks every item the same way and leaves out the ones the model cannot translate.

Anything that is being translated counts as present, so it is never requested twice. The bottom of the dialog adds up the characters of text and lyrics tracks of the request, and says whether a finished item applies at once or waits for review. **Translate** queues one Translate with AI run for the work. Each item takes effect as soon as it finishes; the **Results** tab of the same dialog and the [Translation page](translation.md) follow the run.

### Tracks without lyrics

Translate with AI does not transcribe. A track without lyrics in any language has nothing to translate from: the **Lyrics** tab says how many tracks have none, or that no track of the work has lyrics, and **Transcribe in Manage lyrics** closes the dialog and opens [Manage lyrics → Transcribe](#transcribe) for them. Once a transcription is added to the track's lyrics, the track translates from it like from any other lyrics file. The other categories translate either way.

### Results

Each item is written as soon as it finishes. Before writing it, Kikoto checks again that the source is unchanged, that the content safety policy allows it, that the requester still has permission, and that the provider configuration is the one the item was sent to; an item that fails a check is not written and stops with the reason, and the run's other items continue.

- A title or description becomes the language's AI translation, marked LLM in the metadata editor, separately from provider and manual values. **Revoke** there removes it from display, and **Restore** brings back an earlier value while its source still matches. A changed original field retires that field's translation, and ordinary metadata sync keeps the rest.
- A tag name becomes the tag's shared name in that language without changing tags or which works have them; manual, dictionary and provider names take precedence.
- A display name is written unless the file or folder has gained a name in that language meanwhile, and carries an LLM mark in **Edit display names** until someone edits or clears it.
- Lyrics become a file in the target language's lyrics folder inside the track's work folder, under the track's own path with the source file's extension, such as `lyrics_kikoto/zh-hans/mp3/Track 01.lrc`, and are assigned to the track. The original lyrics file is never changed. A different file or a folder already at that name is kept, and the new file is saved beside it with a numbered name. A file or folder Kikoto did not create where the lyrics folder belongs stops the lyrics from being written; the result is kept, and **Send again** writes it once the place is free, without another request. AI-made lyrics files can be unassigned or deleted in **Manage lyrics** like any other.

The **Results** tab records what the work's items did. Items waiting for review, which exist only while automatic acceptance is off, come first with **Accept** and **Discard**, then items that stopped, with the reason, **Send again** and **Dismiss**. Items in progress follow, with a bar for how far the running runs have got. **Applied** lists what was written by language and then by category, each item as its original beside its translation and each lyrics item beside the file it became; every category links to where it can be changed or undone: the metadata editor for a title or description, **Metadata → Tags** for tag names, **Edit display names**, and **Manage lyrics**. The tab shows a spinner while items run and the number of items waiting for review or stopped. **Preview** shows a lyrics file's first lines with the same timing check as other lyrics.

### Lyrics attribution

Lyrics files written by speech recognition or translation start with one line in the lyrics' own language naming the models: "当前歌词由 example-model 翻译" for a Simplified Chinese translation, or "Lyrics generated by example-asr" for an English transcription. Only model names appear. LRC files take a `[00:00.00]` line; WebVTT and SRT take a cue from 0 until the first line; ASS takes a dialogue line; plain text takes the first line. When the first line starts at 0, the attribution shows with it, above it. A file used as a translation source loses this line before its text is sent, and the translation gets its own; the preview's timing check leaves it out. The player marks such lyrics as AI-made and names the models. Administrators turn the line off under [System → ASR & LLM](settings.md#ai-lyrics); the setting applies to files written afterwards.

### How runs proceed

A Translate with AI run sends the work's title, description and tag names in one request per language, display names in batches of short names, and lyrics in bounded parts, keeping each finished part. LRC, WebVTT, SRT, standard ASS dialogue and plain text keep their timing and cue order; only the text of each line is translated. Lyrics input and output are limited to 128 KiB, 4,000 source lines and 4,096 bytes per text line. Before every request, Kikoto checks again the requester's permissions, the provider configuration, the content safety policy and the source. The [content safety policy](settings.md#content-safety-policy) checks the complete text before it is translated. A request the provider rejects, or a source file that is briefly unavailable, fails that item; **Send again** on the Translation page queues it again. An item whose source, provider or content policy changed is translated again by a new request from the work. A request interrupted by a restart or a cancellation has an unknown result: **Send again** asks you to confirm that the provider may charge for it twice. Cancelling the run stops everything not yet sent. Workflows keeps the run's diagnostics for administrators.

## Transcribe

**Manage lyrics → Transcribe** turns the speech of local tracks into timed lyrics with a configured [speech recognition service](settings.md#asr-services), one language at a time; [Translate with AI](#translate-with-ai) then translates the added lyrics into other languages. The tab lists the work's local audio files with the languages each one has lyrics in, grouped by folder. The filter above the list shows the tracks with **No lyrics**, which it starts on, the tracks without lyrics in the work's original language when that language is known, or **All tracks**. Select tracks, or every listed track from the head of the list, and the bar at the bottom chooses, in this order, the **Audio language**, the **Model** and the **Lyrics language**; **Transcribe** queues one transcription per selected track. The audio language is the language spoken in the audio. It starts as the work's original language and is sent to the service as a hint; **Detect automatically** lets the service decide and saves the result as fallback lyrics. The model list then offers the enabled models of every service that work from that audio language, and the model decides the lyrics language, the language the result is saved and assigned in:

- A model that transcribes, as Kikoto Helper declares its models, is offered when it hears the audio language or any language, and writes the audio language.
- A model that translates, such as Kikoto Helper's model that writes Simplified Chinese from Japanese speech, is offered when its source is the audio language, never for **Detect automatically**. The list names its direction, such as Japanese → Simplified Chinese, and it writes its target language.
- A model whose service does not declare its languages, such as one on an OpenAI-compatible service or a model ID entered by hand, is always offered. Its lyrics language starts as the audio language and can be changed; the service is asked for it, and a note says the service may ignore it.

When no enabled model works from the audio language, the bar says so and **Transcribe** is unavailable. The shared [content safety policy](settings.md#content-safety-policy) checks the work's metadata against the service's receive maximum, without inspecting the audio itself. **Check rating** beside the filter shows the work's class without sending anything and marks the services that may not receive it; the check runs only when you press it. A track already being transcribed is not queued twice, and a track's row shows the state of its open transcription.

Transcription is a workflow run in Workflows. Kikoto decodes the track itself and sends it in parts of at most five minutes of 16 kHz mono audio, each cut at the quietest moment of its last minute so a cut falls between words. Each finished part is kept, and the workflow hands the queue to other waiting work between parts, so a long track does not hold up scans or Fetch. Before every part, Kikoto checks again that the service settings, the content policy, your permissions and the audio file are unchanged. A service that reports writing another language than the lyrics language, comparing base languages so that `zh` counts as Simplified Chinese, stops the transcription without keeping its text. A request interrupted by a restart, or a part the service rejects, stops the transcription; **Retry** on its run in Workflows continues after the last finished part and sends the interrupted part again. Cancelling the run stops it.

The finished transcription waits in the list below the tracks. **Preview** shows its first lines with the same timing check as other lyrics. **Add to lyrics** saves it as a WebVTT file in the language's lyrics folder inside the track's work folder, under the track's own path, such as `lyrics_kikoto/ja/mp3/Track 01.vtt`, and assigns it to the track; the file starts with the [attribution line](#lyrics-attribution) while that is on. A different file or a folder already at that name is kept, and the transcription is saved beside it with a numbered name. A file or folder Kikoto did not create where the lyrics folder, or a folder inside it, belongs stops **Add to lyrics** until you rename or move it; the transcription is kept. **Discard** drops a transcription that is not wanted. If adding to the lyrics does not finish, the result is kept and **Add to lyrics** tries again.

Demo shows this tab with sample transcriptions of the work's tracks and an example service. It sends no audio, **Preview** shows sample text, and **Check rating**, **Transcribe**, **Add to lyrics** and **Discard** are unavailable.

## Editing metadata

The Hero's **Metadata** button opens the editor directly; it is there for
users who edit or refresh metadata. **Refresh metadata**
is at the bottom left and runs the usual DLsite refresh. When an enabled remote
source supports metadata, the adjacent arrow opens `From <source name>`
choices. Selecting one requests fresh metadata for this work from that source;
manual edits and DLsite values keep their precedence, and unsaved editor drafts
remain in place. This explicit refresh does not require automatic remote
fallback to be enabled.

**Fetch for edit** opens a private comparison for the current work with Current,
Fetched, and Expected save columns. The language scope offers All languages and
the actual available editions, marking the canonical edition as Original. Using
a fetched value accepts provider metadata and removes an older manual override;
changing the expected value saves that field as a manual override. The preview
expires and cannot be applied after the work changes.
Tags can be merged by stable metadata tag identity. Accepting a fetched DLsite
family is a separate action; saving ordinary fields does not add sibling
editions to the library.

Admin and super_admin can edit work metadata with `library:write`. Save sends only fields changed from the initial editor values; selecting a cover alone preserves automatic titles, circles, series, and voice credits. Clearing a field resets only its override.

The editor groups fields into Title, Description, Cover, Tags, Credits, Age rating, and Links sections; a dot marks each section with unsaved changes, and the footer lists them. The footer also holds **Refresh metadata** and **More**, which opens **Fetch for edit** and [Translate with AI](#translate-with-ai). Every change stays a draft until Save, including Revert on a manual circle, series, voice actor list, or cover and a new or removed metadata link, so switching sections never loses an edit. Cancel asks before discarding drafts. Clicking outside or pressing Escape closes the editor only while nothing is typed or changed; otherwise the editor pulses and stays open. Circle, series, and voice actors offer suggestions that link a known entry; their identifiers stay visible beneath the name and remain editable under Edit IDs. Covers are picked from a thumbnail grid of the work's local images. Ctrl+Enter saves.

The **Description** section lists Japanese, Simplified Chinese, Traditional Chinese, English, and Korean, each with a field that accepts several lines, then **Fallback**: the introduction every language without a description of its own shows in place of the provider introduction. Each field starts from the introduction its language currently shows. Saving changed text stores a manual description that survives metadata refreshes: a language's own description replaces the provider and LLM introductions in that language, and the fallback replaces them in every language without its own. A language with only a manual description gets its own choice in the language menu, with its usual title. Keeping or clearing an inherited introduction saves nothing. Clearing a manual description, or choosing its Revert, restores what that language inherits when you save. The field does not need **Fetch for edit**, so a work without provider metadata can still have an introduction.

The **Age rating** section chooses All ages, R15, or R18 and names the provider's rating. A manual rating fills in a rating the provider does not give, such as for a custom work or a product DLsite no longer lists, or makes the provider's rating stricter; ratings less strict than the provider's cannot be chosen. The work shows its manual rating, is found by it in the Library, and is assessed by it for [content safety](settings.md#content-safety-policy), unless the provider's rating is stricter. Revert removes the manual rating when you save.

The **Metadata language** strip at the top of the Title, Description, and Tags sections, the only values saved per language, chooses the language they show: **All languages**, then Japanese, Simplified Chinese, Traditional Chinese, English, and Korean, whether or not the work has an edition in them, and **Fallback**. **More** opens the work's editions in other languages, including an original edition whose language is not declared; choosing one selects the tab and names it, such as `More - German`. Titles, descriptions, and tag names are saved only in the five listed languages, so an edition under More shows its provider title and introduction and each tag's fallback name. One of the five languages shows only its own title, description, and tag names, and **Fallback** shows only the fallback title, description, and tag names. The tags on a work, its cover, credits, age rating, and links are the same in every language.

The Tags section searches shared metadata tags, adds or removes them for this work, and can create a custom tag even when the work has no DLsite metadata. Restore DLsite tags clears the work’s tag additions/removals. Shared names follow your preferred metadata language, using manual names and learned genre names; a Japanese-only work can show a known Chinese tag name. After background updates complete, hidden tags remain absent everywhere. Personal “My tags” are separate account-owned tags. Demo shows the editor read-only.

The work's tags form a table below the Add tag field, one row per tag. **All languages** shows a column for each of the five languages and a **Fallback** column, the name a language without its own name shows; one language or Fallback shows only that column. A name a language inherits is greyed, and a tag added to this work is marked **Added**. Each tag's language button opens its names beneath the row, with separate rows for each supported language and its fallback name, or only the selected language and the fallback: a manual name is editable text and a provider or learned name stays a grey hint. Tag names are shared, so a renamed tag changes on every work that has it; the panel shows how many works share it. A new custom tag keeps the typed name as its fallback name and can receive names for other languages before it is created. Name edits are drafts like every other change and are written when you save.

New custom names remain drafts until Save creates or reuses the shared tag and attaches it to this work in one transaction. Cancel leaves no shared entry. A name matching any known language after trimming and ignoring case reuses that tag, so repeated clicks and duplicate names do not create duplicate concepts.

Tag names follow your [preferred metadata language](settings.md#language-and-appearance), as they do on cards, whatever language the work or its title is in. Switching metadata language changes the title and introduction only: every version shows the same tags, taken from the original edition, under the same names. Additions, removals, final-target hiding, and merge mappings still apply. Snapshot-only tags stay visible until their own projection completes; removing every tag produces an intentionally empty display.

A Japanese-only work shows its tags in a preferred language once the background **Learn tag names** workflow has learned those names; until then a tag falls back to its Japanese name. Its title stays Japanese.

Completion shows merged names as their final tag. A hidden match, including a merge into a hidden target, is labelled and cannot be added; unhide it in Metadata first. Names follow the language precedence described in [Settings](settings.md).

Until a background update finishes, the work keeps its last saved tag set, including an empty set, even when metadata refreshes. The voice actor page’s list of remote works shows remote tags alongside manually added shared tags.

## Custom works

A [custom work](settings.md#metadata) has no provider metadata and no remote source. Its detail shows no DLsite link, DLsite rating, sales, or metadata notice, and offers no metadata refresh, remote source tabs, or source checks; the directory lists only its local folders. The metadata editor has no **Fetch for edit** and no Links section, so a custom work takes no metadata link, purchase bonus parent, or bundle contents; its title, description, age rating, cover, tags, and credits are edited by hand. **Manage files** and the **Lyrics files** tab of **Manage lyrics** list only local folders and editions. When its folder is missing, the directory explains that a scan finds the work again once a folder's name carries its KT code in brackets, such as `[KT00000001]`. Its cover is one of its local images; resetting the cover shows the work code in its place.

## Purchase bonuses

A purchase bonus, such as an early purchase bonus (`【早期購入特典】`), is its own DLsite product with its own files, but DLsite does not say which work it belongs to. Metadata sync can link it to that parent work (see [purchase bonuses](settings.md#purchase-bonuses)), and a library editor can enter or remove the parent's code under **Purchase bonus** in the editor's Links section. A linked bonus stays a separate work: it keeps its own title, cover, files, playback progress, and library card, and takes the tags, voice actors, and series it lacks from the parent. Its detail shows **Bonus for** with the parent work, or the parent code with a DLsite link when the parent is not in the library, and the parent's detail lists its **Bonuses** that are in the library, including bonuses linked to another edition of its family. The parent code never becomes a library work. Removing the link also stops automatic detection for that work, and the next refresh drops the inherited values.

## Bundles

An official bundle, such as a complete pack (`コンプリートパック`) or a set, is its own DLsite product that contains works also sold on their own. DLsite names the contents of only some bundles, and metadata sync lists those automatically. For the others, a library editor lists the works under **Bundle contents** in the editor's Links section: enter a work code, or add one of the works from the bundle's DLsite series that the section suggests when the title looks like a bundle (**Show** reveals them otherwise). The changes apply on Save. A bundle's detail shows **Includes** with its works, and each work's detail shows **Included in** with the bundle; a code that is not in the library shows with a DLsite link. Searching the Library for a work's code or title also finds the bundles that include it. The bundle and each of its works stay separate works with their own files, playback progress, and library cards, and a work in a bundle never plays from the bundle's files. A work you remove is not listed again by metadata sync.

## Current Behavior

- Loads by work code and resolves translated DLsite-family routes.
- Shows cover, title, code, circle, tags, rating, voice metadata, and DLsite
  link.
- Shows your own rating beside the Mark action as a star with its number, or
  an empty star labeled **Rate** while the work is unrated. Choosing it opens
  five stars that rate the work from one to five, and **Clear your rating**
  when it has one. [Work cards](library.md#current-behavior) carry the same
  control without the **Rate** label. Your
  rating is personal, separate from the DLsite rating, and is the main
  evidence for your [recommendations](library.md).
- Shows known language editions for a logical work family.
- Keeps the metadata-language and directory-edition selectors as two separate
  compact chips beside the work code. Each chip names its current choice and
  opens its own list; an Origin directory edition reads `Origin · <language>`.
  A chip shows only when there is something to choose: the metadata chip when
  the work has more than one metadata language, and the edition chip when it
  has another edition or a base work. A work with one version in one language
  shows neither.
  On a phone the metadata chip starts the title, inline with its text, and the
  directory edition joins the source in the Directory row: the row adds the
  edition's language code after the source's name, and the first row of the
  source menu opens the edition list. Languages show by code (`JA`, `EN`, `SC` for
  Simplified Chinese, `TC` for Traditional Chinese, `KO`), and the metadata
  chip leaves out the original-language marker. The lists keep full language
  names.
  Metadata defaults to your preferred metadata language. A temporary switch
  changes the displayed title and introduction without being persisted. A
  remote-only work has one title in every language, so it shows no metadata
  chip. The Origin variant is always listed first while the configured default remains
  selected.
- Treats directory editions as file availability, not metadata availability.
  In a persisted local context, the collapsed selector shows only editions with
  local folders or local media; the disclosure expands it to all known editions.
  A remote sibling is selectable only when that source reports it in its own
  database; a locally available sibling remains selectable through its local
  directory even when the selected remote source does not contain it. Remote
  contexts default to source-reported availability instead.
- Shows metadata-only, remote-only, and unavailable editions without implying
  local playback.
- Renders a card-provided or code-resolved preview first, then loads base detail
  and the media tree as separate stages.
- Retains a known work id in card/history previews so Favorites and other
  collection routes cannot race Library loading against a redundant code
  resolution.
- Uses one responsive page composer for persisted and remote-only identity
  controllers. Both share Back, Hero, mobile Info/Directory, desktop Directory,
  and modal placement without granting remote-only previews persisted state.
- Treats the mobile Back control as Up to the last server-and-user-scoped
  Library list location, while wide layouts retain the source-aware history
  return.
- Lazily indexes local media files only when the media stage needs a concrete
  tree. A completed empty scan is remembered until a library scan invalidates
  that state.
- Coalesces concurrent indexing of the same media-bearing work and reduces the
  first-index database statements per file. Slow collection and write phases
  are logged separately for diagnosis.
- Loads source availability through a backend aggregate check.
- Opens remote source trees lazily after availability is known. An explicit
  persisted remote-source route can load its identified source before an
  aggregate Check and marks a successful load available in the current detail.
- Wraps complete folder and file names in variable-height directory rows,
  including long names without spaces, without horizontal page overflow.
- Keeps the directory breadcrumb on one line. Mobile collapses intermediate
  ancestors into a menu while desktop bounds each visible segment and keeps the
  current folder scrolled into view; complete names remain available through
  rows, ancestor commands, titles, and accessible labels.
- Lists the selected source's actions (Track, Fork, Untrack, Fetch, the
  origin link, and Manage cache) in one place, inline in Source info: beside
  the Directory on wide pages, below it on narrower ones, and in the Info tab
  on compact screens. Each action shows only to a user allowed to run it; the
  origin link shows to everyone.
- Aggregates tracked presences into one Tracked tab. When a work is tracked by
  more than one file source, the tab exposes a dropdown that switches the
  active tracked directory without adding source names to the tab row; a
  phone lists those sources under Tracked in its source menu instead.
- Keeps the selected tracked source in the detail URL.
- Opens with a Hero whose background is tinted from the cover. Beside the
  cover it shows the work code with the DLsite link and any language chips,
  the title, circle, and series, a CV credit line, one tag row, a stat strip
  below a thin line that is only as wide as its figures (DLsite rating, your rating, age rating, sales, release
  date, and playable duration; on phones one row with no line), any metadata notice, and
  the Hero actions at the bottom. On wide pages the
  tag row lists provider tags first and then the user's personal tags in a
  distinct accent style, ending with the add or edit icon; long provider tag
  lists collapse behind a `+N` control. Selecting a provider tag or a personal
  tag adds a `tag:` or `mytag:` clause to the library search the detail was
  opened from; a personal tag selected after opening the detail from another
  page starts a new local library search. The Directory fills the main column
  below. Beside it on wide pages, and after it on narrower ones, come the
  work description, a Credits card, and Source info, in that order. Source info
  and the metadata update time share one panel. Source info reports file/audio counts, size and duration coverage, and labels a
  metadata-duration fallback instead of silently replacing source duration.
  The Credits card lists the staff DLsite credits besides the
  voice actors: author, scenario, illustration, music, and other staff. It
  shows only the roles the work credits and is absent when DLsite names no
  staff. Selecting a name adds a `staff:` clause to the library search the
  detail was opened from, which finds the name in any staff role.
  On compact screens, the app header shows the work code with the DLsite link
  after the section name, and the Hero opens with a smaller title led by any
  metadata-language chip, with the circle and the CV credit line close
  below it. The
  tag row, stat strip, and any metadata notice follow, and the Hero actions
  come last, on one row that scrolls sideways when they do not fit, right
  above the Info and Directory tabs. The tag row stays on one line that
  scrolls sideways: personal tags first, then the provider tags, with the add
  or edit icon pinned at its end, and **No tags** when the work has neither.
  Mark and Manage show as
  icons there, and List as on wide pages. Info shows the description, the
  Credits card, and the source panel, which lists the selected source's
  actions. A phone shows at most three lines of the title; tapping a
  shortened title shows all of it. The button at the end of the title hides
  the work details and leaves the title on one line, any metadata notice, and
  the actions. The choice is remembered on that device and holds for every
  work opened there.
- Leads the Hero actions with one primary action, which follows the player.
  While the player's current track belongs to the work, in any edition and from
  any source, the action is **Pause** as it plays and **Resume** once it is
  paused, also for a queue restored after a reload. Resume then continues in
  place and leaves the queue as it is. When the player holds another work or
  nothing, has played this one to its end, or holds a restored track without a
  saved position, **Resume** continues the work's saved playback; without it,
  **Play** plays the folder the Directory opens on, from its first track, from
  the shown source.
  When nothing can play, the place of the action says why: no files are
  linked to the work, the disk holding them is not mounted, they cannot be
  loaded, or the source has no audio or video. Mark, your rating, and List
  follow as quiet controls without a border. While the work is in lists, List
  names the one you added it to most recently beside its icon, shortening a
  long name, with `+N` for the others; a work in no list shows the list icon
  alone. **Metadata** follows and opens the metadata editor. While the local
  source is selected, Source info lists **Manage files**, **Manage lyrics**,
  **Edit display names**, and **Translate with AI** after the source's own
  actions. Each entry shows only to a user allowed to use it, so a user
  allowed none sees neither **Metadata** nor these entries.
- Presents Directory as one panel that opens on its underline source tabs with
  status dots, or on the name of its only source, with the source controls at
  the end of that row, followed by a folder explorer.
  On a phone, the Directory has no source row: the slim Info and Directory row
  names the shown source by its short name with its status dot, then shows
  **Display names** and **Full names** as icons at its end. Selecting the
  source opens the Directory with a source menu that lists every source to
  switch to by name, whatever the source tab visibility on wider screens, then
  **Check sources**. File and folder names stop at two lines there until
  **Full names** shows them in full; the choice is remembered on that device.
  When the directory is wide enough and the work has folders, a sticky folder
  column sits beside the selected folder's contents; otherwise a Folders button
  opens the same navigator as a bottom sheet on phones or a popover elsewhere.
  **Hide folder panel** in the column's header gives the contents the full
  width and leaves **Show folder panel** beside the Folders button; the choice
  is remembered on that device.
  The navigator lists naturally sorted folders with their playable or image
  counts, opens small trees completely and larger ones toward the selected,
  recommended, and playing folders, merges a folder that holds only one
  subfolder into a single row, and marks the recommended folder and the folder
  that is playing.
- Opens on the folder recommended by the folder routing rules. The contents
  toolbar shows an up control and breadcrumb, the folder's track count and
  duration, a Recommended badge (or a command that returns to the recommended
  folder), and the folded-lyrics count. Opening a track plays the folder's
  playable files in order from that track, so its first track plays the whole
  folder. A video opens in the viewer instead, so a folder whose first track
  is a video shows **Play folder** in the toolbar, which plays the folder's
  tracks in order from the first.
- Groups a folder's contents into subfolder tiles, an album-style track list,
  an image gallery, documents, and other files, labelling the groups when more
  than one is present. Subfolder tiles summarize what they contain and offer a
  direct play command when they hold playable files. Tracks are numbered in
  folder playback order with the name above size and the work's resume
  position, and precise duration in a trailing column on wide pages and on
  the size line on compact screens, leaving the name more width; they show a
  play cue on hover and mark the current track with an accent row and a live
  icon. The resume marker follows playback saves without reloading. Local and
  cached images show lazily loaded thumbnails; remote images load only when
  previewed.
- Folds matched same-folder lyrics sidecars out of the default directory rows
  while keeping unmatched text visible. Audio rows expose lyrics choice,
  preview, and reveal actions, and a directory control can show all folded
  lyrics. File management and Fetch selection do not fold lyrics.
- Shows a local file or folder by its display name in the first of your
  metadata languages that has one, and by its real name otherwise. While a
  directory has such names, a **Display names** button sits at the top right
  of Directory, highlighted while they show; its tooltip says that they are
  not the real file names, and turning it off shows the real names. The choice
  is remembered on that device, and a renamed entry keeps its real name in its
  tooltip. The player, its queue, screen lyrics, and the system media controls
  name tracks the same way and follow the same choice. Queued tracks take the
  new names when you change your metadata language or names are saved, without
  interrupting playback. The real
  names still decide the order, track numbers, the recommended folder, and
  lyrics matching, and file management, Fetch, previews, and downloads use
  them. A user with library write access edits the names with **Edit display
  names** in Source info, offered while the local source is selected. Its list groups the files under
  their folders and edits one language at a time; each language shows how
  many entries it names and marks unsaved changes, and Enter moves to the
  next name. An empty field shows the real name, and a file keeps its own
  extension. **Text** shows the same names as one text, a line per entry
  beside its real name, to paste a list translated elsewhere or edit it in
  place; it says when the lines and the entries differ in number, and
  **Copy** above the real names copies them, one per line. On a wide screen
  the selected file or folder shows its names in every language beside the
  list. A file or folder that **Manage files** moves keeps its names; one
  renamed outside Kikoto loses them. Demo offers the editor to try, and
  **Save** is unavailable.
- **Manage lyrics** in Source info lists every local audio file
  with a lyrics choice. A user with library write access can assign any local
  lyrics file of the work, including translated lyrics whose names do not
  match the audio, or align a lyrics folder to the tracks by track number (or
  by position when both folders hold the same number of files). Each folder
  and the language strip show how many tracks have lyrics, and a dashed choice
  marks a track left to a file-name match or without lyrics. On a wide screen
  the selected track's lyrics appear beside the list; on a narrow one each row
  previews the first lines. Both warn when the last timed line starts after the
  track ends. Assignments are shared by every listener and become the Auto
  choice; a listener's own choice still takes priority.
- A track keeps one assigned lyrics file per language. The **Lyrics language**
  strip switches between **Fallback** and Japanese, Simplified Chinese,
  Traditional Chinese, English, and Korean, and shows how many tracks have
  lyrics in each. **Fallback** lyrics are used when none of a listener's
  languages has lyrics, and only there does a track without an assignment fall
  back to a file-name match. Playback uses the first of a listener's metadata
  languages that has lyrics, then the fallback lyrics, then any other language.
  You declare a file's language yourself; Kikoto does not guess it from the
  file.
- **Manage lyrics** has a **Lyrics files** tab for users who manage local files.
  Kikoto manages the lyrics in one `lyrics_kikoto` folder inside a work folder,
  in a folder named after their language: `ja`, `en`, `zh-hans`, `zh-hant`,
  `ko`, or `fallback` for fallback lyrics, such as `lyrics_kikoto/ja`. Kikoto
  marks the `lyrics_kikoto` folder it creates as its own. A lyrics folder the
  work ships, such as `lyrics`, is one of the work's files: its lyrics are
  listed under **Other lyrics in this folder**, and Kikoto never adds lyrics to
  it or deletes from it as managed lyrics. A `lyrics_kikoto` folder that Kikoto
  did not create, or a file of that name, stops lyrics from being added until
  you rename or move it. The tab edits them in three
  columns, like **Manage files**: the places lyrics can come from on the left, the
  lyrics files of the chosen place in the middle, and the managed lyrics as they
  will be on the right. When the work has several local folders, the right
  column chooses the one to edit; with a single folder, it shows once the
  folder has managed lyrics or the edit adds some.
- The places are **Managed lyrics**, where clearing a file deletes it; **Other
  lyrics in this folder**, whose selected files are copied into a lyrics folder
  and stay in their own place, or move there when **The work's own files** is
  set to **Move into lyrics_kikoto**; the choice starts on the administrator's
  [default](settings.md#library), which copies unless changed; the
  work's other local folders, including other editions in the library, whose
  files are copied; and the editions that configured remote sources offer, whose
  files are downloaded. Selected files go to the lyrics folder of the language
  chosen under **Language of these lyrics** for their place. Another edition's
  lyrics start in that edition's language; Kikoto does not guess the language of
  the work's own files, so you choose it before anything is previewed. To change
  the language of managed lyrics, turn on **Also list the managed lyrics, to
  change their language** in **Other lyrics in this folder** and select them
  there; they move to their new language even while copying. A file keeps its path below its place, without the lyrics folder it may
  already be in.
- The right column previews the result. A file that is already there with the
  same content is left alone. A different file with the same name is a conflict
  you resolve in that column: keep the existing file, replace it, keep both, or
  rename the incoming file; nothing has to be deleted first. Folders and files
  in the way are handled as in **Manage files**. **Apply changes**
  asks for confirmation before it deletes files. With library write access,
  **Assign added lyrics to matching tracks** assigns each added file in its
  language to the track it matches by file name, then by track order; a track
  that already has lyrics in that language keeps them. Assignments that already
  use a moved file follow it to its language; a copied file is a new file, and
  the work's own file keeps its assignments. A remote edition you read from is
  not added to the library.
- **Manage lyrics** has a **Transcribe** tab for users with library write and
  workflow permission; without a [speech recognition
  service](settings.md#asr-services) the tab says that none is configured. See
  [Transcribe](#transcribe). Demo shows it with samples.
- **Manage files** on a local work opens the file workspace for users who
  manage local files. It changes one local folder of the work, **This
  folder**; every other place is a source it copies or downloads from. Its
  places are **This folder**, every other local folder of the work's editions,
  and every edition a configured remote source was last found to offer, and
  each is marked by what the edit may do there, in words, an icon, and a
  color of its own: **This folder** is **Edited**, another local folder
  offers **Copy** or **Merge**, and a remote edition is **Read-only**. A place's files load
  when it is first shown, so **This folder** shows at once and a remote
  edition is read only when you open it. **Check sources** beside **Remote**,
  for users who may check sources, asks every remote source that answers
  again about each edition of the work and refreshes the list. Anyone else,
  and **Manage cache** on a tracked source, gets a list of the source's files
  to select and delete. While **This folder** is the only place, the
  workspace shows no other places, and **Check sources** is with
  **Refresh**. Demo opens the workspace too: files can be arranged
  and the final folder shows a sample preview, but **Check sources** and
  **Apply changes** change nothing.
- On a phone and a narrow window the workspace has two views: **Select** with
  the files of the chosen place and **Final folder** with the folder as it will
  be. **Sources** joins them when the work has other places, **To delete** once
  the edit deletes something, and **Identical** once **Find identical files**
  finds some. In **Select**, a selected file of **This folder** is kept and a
  cleared one is deleted when the edit is applied. A selected file anywhere
  else is added. **Final folder** marks each file the edit moves, copies,
  downloads, replaces, or removes, and one that is already there; a file just
  selected shows as checking until the preview includes it. The **More folder
  actions** menu beside the title holds **Find identical files**, **Refresh**,
  **Check sources**, and **Delete folder**.
- From about 1280 pixels of width, the workspace shows its places side by
  side: **This folder**, the other places on its left when the work has any,
  and **To be deleted** on its right once the edit deletes something. **This
  folder** always shows the folder as it will be and marks only the files the
  edit changes, leaving a file it keeps as it is unmarked. The left column starts
  with one prompt for the work's other local
  folders and one for all its remote editions, whichever sources offer them,
  each with how many there are; the local folders' prompt names each folder
  with **Copy** or **Merge**. Opening one shows the files of one folder or
  edition, its picker switches to another of the same kind, and its back
  button returns to the prompts; a remote edition loads only when you open
  it. Dragging files or folders from the left into **This folder** copies
  them there, or downloads them from a remote edition; dragging within **This
  folder** moves them. While a drag is over a folder, the folder names what
  releasing it does, and **This folder** says what the drop added. Any other
  place takes no drops and offers no move or delete, and its menu says why:
  the edit changes only **This folder**.
- **Undo all changes** drops every change of the edit at once, from
  selections, deletions, moves, and new folders to merges and conflict
  choices, and starts again from the folder as it is. Nothing on disk
  changes, so it asks nothing first; until you change something again,
  **Restore** beside the status brings the undone changes back.
- Dragging is a shortcut. Each row has a menu for touch screens and keyboards:
  in **This folder**, **Move to** and **Delete** for a file, **Do not add**
  for a file the edit adds, or **Keep** for a file the edit deletes, and for a
  folder **New folder**, **Rename**,
  **Move to**, and **Delete folder**; in another place, **Copy to This
  folder** or **Download to This folder**, which chooses the folder it goes
  to. Deleting a folder that holds something asks first, then moves what it
  held up one level. A name already taken where a file or folder lands gets a
  number, such as `01 (2).mp3`. A file you clear gives up the place you moved
  it to, so selecting it again returns it to its own path. When two files
  would still end up at one path, the edit names that path and waits until
  you move or clear one of them. A moved file keeps its playback progress,
  lyrics, and other references. Folders the edit empties are removed, and
  folders you create stay even when empty.
- **To be deleted** lists everything the edit deletes, by folder, with their
  number and size: the files of **This folder** you cleared or deleted, a file
  an incoming file replaces, and each folder merged into this one. **Keep**
  takes an item back out of the edit. It is the edit before it is applied, not
  a place deleted files go to: nothing is deleted until you apply the edit,
  and what it deletes cannot be restored.
- **Quick select** in **Select** keeps or deletes the files of **This folder**
  by format, or every file with **Keep all** and **Delete all**. The wide
  **This folder** column shows the formats without opening it.
- **Find identical files**, in the head of the wide **This folder** column or
  the **More folder actions** menu, compares the local
  files of every edition and folder of the work by content, so a translated
  edition's renamed audio is recognized as the original's. Large files take
  longer, **Stop** ends the comparison, and it only marks files. When it
  finishes, a line says how many
  files of **This folder** have an identical copy and how much the suggested
  deletions free, or that none has. Each such file is marked with how many
  copies there are and whether another copy is in another folder (**Also
  elsewhere**) or in **This folder** (**Repeated**), in words, with an icon,
  and in the color of that place; each folder says how many identical files
  it holds and opens when the comparison finishes. **Only identical files**
  shows only them, including the ones the edit deletes, struck through, each
  with **Keep**. In the wide workspace, selecting a mark opens the folder that
  holds the other copy on the left and shows the file there. Files that only
  resemble each other, such as the same track encoded again, are not
  identical and are not marked.
- **Review identical files** lists each set of identical files with every
  copy and where it is: on the left of the wide workspace, and as the
  **Identical** view otherwise. **Also in another folder** lists files whose
  content another folder or edition also has: the copies here go to **To be
  deleted** and the other copy stays, so no content is lost. The other copy is
  only shown for reference, because the edit changes only **This folder**.
  **Repeated in This folder** keeps the one copy you choose in each set.
  Kikoto suggests the copy whose name has no copy mark such as `(1)`,
  `(copy)`, or ` - Copy`, then the one in the fewest folders, then the first by
  name. **Add to To be deleted** adds a set as chosen and **Keep** takes it
  back; **Add the suggested copies to To be deleted** does so for every set.
  They change the edit like any other choice, so **To be deleted**, **Undo all
  changes**, and **Restore** follow them, and a set whose every copy is to be
  deleted says that its content is lost.
- Kikoto's `lyrics_kikoto` folder is marked **Lyrics managed by Kikoto**, and
  its **Manage lyrics** opens **Manage lyrics** on its **Lyrics files** tab over
  the workspace; the workspace keeps its changes and shows the folder as it is
  afterwards. The folder is arranged only in **Manage lyrics**, so a dragged
  selection that holds it is not dropped. When **This folder** has other
  lyrics files (`.lrc`, `.vtt`, `.srt`, `.ass`, `.ssa`, or `.txt`), a note
  counts them, and its **Manage lyrics** opens **Lyrics files** on
  **Other lyrics in this folder**, where they become lyrics of a language.
- Another local folder has **Copy** and **Merge** where its mark would be,
  chosen for each folder and starting on **Copy**. **Copy** takes the files
  you select and leaves that folder unchanged. **Merge** turns on once the
  folder's files have loaded, and a folder on an offline storage pool is never
  merged. A merged folder takes all its files when none are selected yet,
  says that the whole folder is deleted, and is listed under **To be
  deleted**; once this folder holds what the edit copies, the merged folder is
  deleted with everything it still holds. Switching back to **Copy** keeps the
  folder. Files from a remote
  edition are downloaded, which also needs permission to fetch, and the
  edition is not added to the library. A lyrics file from another place is
  added like any other file, at its own path; lyrics of a language come in
  through **Manage lyrics** → **Lyrics files**. A file that would land
  on a different file of the same name is a conflict: keep the file in the
  folder, replace it, keep both, or rename the incoming file. A folder or
  link already at that name is never replaced, so only the other choices are
  offered. A file where a folder of the incoming path belongs leaves only
  keeping that file or renaming the incoming file to another path.
- **Apply changes** lists the files it deletes when files are removed, and
  deletes them once you select **I understand this cannot be undone** and then
  **Delete files**. With a merged folder it first compares every file of the
  merged folders by content with the folder as it will be and lists each file
  that has no identical copy there and is lost when its folder is deleted; the
  same checkbox accepts that. Files downloaded from a remote source are not
  compared. Metadata that a NAS or the system keeps beside files, such as
  `@eaDir` folders and `Thumbs.db`, is not compared and goes with the merged
  folder. When a merged folder or this folder changes after the comparison,
  the edit is not applied and asks you to review the merge again. The edit
  runs as one workflow run that collects every added file before it
  removes, moves, or adds anything, removes a file only while it is unchanged
  since you applied the edit, and deletes a merged folder last, only if it
  still holds exactly the files the review listed, unchanged, and every file
  the review found a copy of still has that identical copy in this folder;
  otherwise it stops and asks you to review the merge again. A stopped edit
  that you retry continues where it stopped. A merged folder of a work that a
  Fetch is still filling is not merged. The directory reloads when it
  finishes.
- **Refresh**, in the head of the wide **This folder** column or the **More
  folder actions** menu, reads **This folder** from disk again for
  files added, changed, or removed outside Kikoto, and the workspace then
  lists what the folder holds. The work's other folders keep what is indexed.
  It waits until the edit has no changes, and nothing in the workspace can be
  changed while it runs. A folder deeper than the
  [scan depth](settings.md#library) is not refreshed until the scan depth
  reaches it.
- **Delete folder**, in the **More folder actions** menu, deletes the whole
  folder, apart from the edit's file changes. **Keep the work's metadata**, the
  default, deletes only the files: the work stays in the library with its
  metadata, playback history, Quick mark, and Lists, and has its files again
  once a scan or a Fetch brings them back. **Forget the work's metadata** also
  deletes the cached copies of its files, then forgets the work if no source
  remains; it is offered to users who may forget works while the work has a
  single local folder. Changing the choice clears **I understand this cannot be undone**. A
  folder on an offline storage pool shows a notice instead of its files until
  its disk is mounted, and cannot be deleted until then.
- A work whose code a scan finds in several local folders keeps all of them.
  The directory then shows one folder per copy, **Manage files** lists one
  folder at a time with a **Folder** choice, in the head of **This folder** in
  the wide workspace, and the work can be forgotten
  only once a single folder is left. A library manager, and Demo, sees a notice above the
  directory when the work is in several folders or another edition of it is in
  the library, with **Manage lyrics** and **Manage files** to bring the lyrics
  into one folder and remove what is identical.
- Lists naturally sorted folders before naturally sorted files. Folder playback
  follows that same visible order.
- Keeps available non-playable files such as images and text in Directory while
  counting audio and audio-bearing video together under the Playable source
  metric.
- Opens image and text previews in a file viewer that steps through the
  folder's files of the same kind with header controls, arrow keys, swipes on
  phones, or an image filmstrip. Images sit on a dark stage that fits the window. A local or cached
  image larger than the screen preview opens as that preview, and the first zoom brings in the full image around the same
  point; the viewer reports an image's dimensions once the full image shows, which for a smaller
  image is at once. A click shows actual size around the clicked point and a second
  click fits again; the mouse wheel, a trackpad or two-finger pinch, and the
  `+`, `-`, and `0` keys zoom to any size up to eight times actual size around
  the pointer or fingers, and dragging pans. Text
  opens in a reading view, and LRC,
  WebVTT, and SRT files show time-stamped lines, with LRC header tags and a Raw
  text toggle, parsed the same way as the player's lyrics. The viewer offers
  Copy for text and Set cover for local images, which takes a second click to confirm and resets after a few seconds
  or on another image. It fills the screen on phones and opens above the
  floating desktop player.
- Opens a video in a full-screen player, laid out like the
  [Record player](record-library.md#watching-videos-and-photos). The video
  starts playing when it opens, enters fullscreen only from its **Full
  screen** control, and stays in fullscreen from one video to the next. Back
  or Esc closes the player.
  - On a phone held upright, the picture stands at the top in its own shape.
    Below it are the video's name, its folder and size, **Play as audio**, the
    audio track when the video has several, and **Videos in this folder**,
    where selecting a video plays it. Swiping the picture or the bar above it
    down shrinks the player into the
    [Compact bar](playback.md#current-behavior), where the sound plays on.
  - On a computer, on a phone held sideways, and in fullscreen, the picture
    takes the whole player. The name, the video's place among the folder's
    videos, **Play as audio**, and a button for **Videos in this folder** lie
    over its top and fade with the controls. On a computer, a keyboard button
    beside them lists the shortcuts.
  - **Play as audio** opens the full view of the global audio player, which
    continues the sound from the same moment with the folder's tracks queued in
    order. **Watch video** there leads back.
  - Previous video, back, play or pause, forward, and next video sit in the
    middle of the picture, and the seek bar with the buffered part, the time,
    Subtitles, **Settings**, Mute, and Full screen run along the bottom.
    Picture in picture and AirPlay join them where the browser offers them and
    the player is wide enough. Back and forward use the seek steps from the
    app's Settings.
  - The player's **Settings** hold the audio track, the playback speed (0.5×
    to 2×), and the playback mode, each with its present value.
  - On a touch screen, a tap shows or hides the controls, and a double tap on
    the left or right third of the picture goes back or forward by the same
    steps; each further quick tap adds another step. With a mouse, a click
    plays or pauses and a double click switches fullscreen. While the video
    plays, the controls fade out 3 seconds after the last tap, mouse movement,
    or key press, and they stay while it is paused or loading, a menu is open,
    or a control has keyboard focus.
  - Full screen keeps these controls and menus. iPhone and iPad open the
    system player instead, with its own controls.
  - For a local or cached video, **Playback mode** chooses between **Auto**,
    which names whether the file itself, a copy of its video stream, or a
    conversion plays; **Compatible**, which plays the server's conversion; and
    **Direct**, which plays the file itself. Use Compatible when a video plays without sound, shows a broken
    picture, or stutters, and Direct when the browser plays the file but the
    server converts it. Switching keeps the position and whether the video
    was paused, and the choice lasts until the player moves to another video
    or closes. A mode that would play what Auto already plays cannot be
    chosen. When the browser fails to play a video in Auto, the player
    switches to Compatible, notes that briefly, and the menu says so.
  - WebVTT, SRT, ASS, and SSA files beside the video with the same name, such
    as `clip.vtt` or `clip.mp4.ass` for `clip.mp4`, load as subtitles. SRT
    keeps italic, bold, and underline and shows other text as written. ASS and
    SSA keep their text and timing but not their styles or positions.
  - A local or cached video also lists its embedded text subtitles (SubRip,
    ASS, SSA, WebVTT, and MP4 timed text), named by their language and title.
    The server extracts one the first time it is selected, which takes longer
    for a large file. Extractions run one at a time apart from video and audio
    conversion, so a subtitle loads even while conversions keep the server
    busy, and one may wait for another to finish. Picture subtitles, such as
    PGS, DVD, and DVB, are not listed.
  - An embedded subtitle marked forced shows first, then one marked default,
    and otherwise the first subtitle. The Subtitles menu switches to another
    one or turns them off, marks an embedded subtitle that is still loading,
    and loads one again when it is chosen after a failed load. Subtitles move
    up above the bottom controls while those show.
  - When a local or cached video, or its sound in the audio player, stopped
    part way through, the video continues from that time when you open it
    again. A line at the bottom of the player says so for a few seconds, with
    **Start over** beside it. The browser keeps the position per file and
    account on this device, from 10 seconds in until the last 15 seconds or the
    last 5 percent of the video, whichever is longer.
  - In the player, Space or K plays and pauses, J and L go back
    and forward 10 seconds, the left and right arrows go back and forward 5
    seconds, F switches fullscreen, M mutes, and Shift+, and Shift+. lower and
    raise the speed between 0.5× and 2×. A control in the player keeps the
    keys it uses only when it was reached with Tab, as in the
    [audio player](playback.md#current-behavior).
  - On a phone or tablet, a video wider than it is tall turns the screen to
    landscape while it is fullscreen, where the browser or app lets a page
    lock the screen, and the screen turns back when fullscreen ends. The
    Android app also hides the system bars in fullscreen, and Back leaves
    fullscreen first. iPhone and iPad play fullscreen video in the system
    player, which follows the device rotation.
- Converts local, cached, and remote text previews to UTF-8 on demand, using byte-order
  marks, declared charsets, and automatic legacy-encoding detection without
  rewriting the source file.
- Reserves bottom scroll space while the desktop Compact player is active so the
  final queue action remains reachable.

## Actions

- Lead with one primary action: Pause or Resume in place while the player
  holds the work, otherwise Resume with a positive unfinished work cursor, or
  Play for the folder the Directory opens on. Direct file activation starts
  from the beginning.
- Update quick listening status.
- Manage favorite-list membership. While the work is in no list, the List
  button shows a list icon with a plus. Otherwise it
  names the list that holds the work; when several do, it names the one the
  work was added to most recently and counts the rest, and its tooltip names
  them all, newest first. A smart list that holds the work only through its
  rule comes after the lists you added the work to. It opens
  **Add to list**, described in [Library](library.md#current-behavior).
- Edit personal work tags separately from provider metadata tags.
- Sync metadata.
- Sync/cache/fetch from compatible remote sources.
- Fetch records the selected source as available when it is accepted and reuses
  an existing queued or running Fetch for the same canonical work.
- Opens Login before any Fetch preparation request when the current visitor is
  anonymous.
- Local files chosen in the Fetch dialog are copied into the fetched folder,
  and once the Fetch is published the folders they came from are archived for
  review; **After Fetch** lists those folders. A Fetch of remote files alone
  leaves every existing folder in place.
- Fetch says first which language editions of the work the library already
  has, each with its folder. Fetching another edition saves a separate copy
  and does not change the existing folder.
- On a narrow screen the Fetch dialog is one page with the conflicts to
  resolve, the edition, the remote files, and the edition's own local files.
  The edition and the save location open in sheets, and the save location's
  sheet shows the folder after the Fetch. The selection stays editable while
  the files are checked, and the button says what the Fetch waits for.
- **Fetch** on a remote source of a work that has a local folder opens
  **Manage files** on that source's edition, for users who may manage local
  files and fetch. For those users, a work without a local folder opens a
  Fetch into a new folder in the same three columns: the source's edition
  comes first with all its files selected, and the work's other editions,
  sources, and local folders can add files. Its **Final folder** is arranged
  as in **Manage files**, except that a folder holding no file is not created. The edition's own files are one Fetch.
  Everything else is added by a
  folder edit workflow once the Fetch has published the folder, so a file
  that would land on one the Fetch publishes is a conflict to resolve first.
  While a storage pool it reads or writes is offline, it waits and starts
  once the pool is back. If it cannot be queued at all, the Fetch's run in
  [Workflows](workflows.md) says why, and the folder keeps only the Fetch's
  files.
  When the destination folder needs review, **Review in the standard Fetch**
  opens the Fetch dialog. Anyone else gets the Fetch dialog.
- Open source-specific Track, Fork, Fetch, Origin, and cache commands from
  Source info, followed for the local source by the work's file, lyrics,
  name, and translation management; the Hero's **Metadata** opens the
  metadata editor.
- Track the selected remote source, persist its browsable tree, and open the
  corresponding source inside the aggregated Tracked context without requiring
  a second Fork.
- Edit manual overrides when available.
- Link the work's metadata to another DLsite code from the metadata editor,
  for example when a bonus edition is no longer sold and the regular edition
  has a different code. Metadata refreshes then read the linked code and store
  its metadata, tags, and cover on this work; the linked code does not become
  a separate work. When the work's own code has no record, the unavailable
  metadata notice opens the editor directly.

## Detail Loading Model

Work detail loads known local database state first, then loads slower
remote-derived state separately:

1. Route preview from any work-card surface, or a lightweight code resolve for
   direct URLs.
2. Basic work metadata, user state, editions, and credits.
3. Local media and directory tree.
4. Source availability summary.
5. Selected remote source tree, if the user opens one.

This keeps remote source failures from blocking the local detail shell.
The directory stage uses a stable, directory-shaped skeleton. A media error
replaces only that skeleton and leaves the loaded metadata and actions intact.
Fetch path selection and file-management trees are derived only after their
corresponding Options command is selected.

## Related Docs

- [Library](library.md)
- [Sources](sources.md)
- [Playback](playback.md)
- [Source presence](../../architecture/source-presence.md)
