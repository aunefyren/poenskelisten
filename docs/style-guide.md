# Style guide

How Pønskelisten looks, and the rules new UI follows. It covers `web/css`,
`web/html`, and the markup that `web/js` builds. Read it before any UI work;
`docs/development.md` covers the code conventions (registered actions, no
inline script) that apply on top of it.

The rules describe the system the app already mostly follows. Where existing
code breaks a rule, it's listed under [Known deviations](#known-deviations):
don't copy it, and fix it when you're already changing that code.

Some of what this guide names arrives with PR #197 (phone layouts and the
single-screen wish form): the form classes (`.form-label`,
`.form-label-optional`, `.form-error`, `button.button-secondary`), the phone
layout and its pinned bottom action bar, larger touch targets, and the
current-page menu item. The rules apply either way.

## Character

A calm, flat interface: eggshell surfaces outlined in dark-blue ink, with
small blue pills for facts (dates, prices, counts) and line icons for actions.
Nothing floats, glows or moves unless the user asked it to. Hierarchy comes
from outlines, spacing and type size, not from shadows or color washes.

## Color

Use only the tokens in `:root` (`web/css/main.css`). Don't write raw hex or
`rgb()` values; for a tint or a transparent version of a token, use
`color-mix(in srgb, var(--token) 30%, transparent)`.

| Token | Hex | Role |
|---|---|---|
| `--darkblue` | `#0d1b2a` | Ink: every outline, the navbar, selected/active fills |
| `--eggshell` | `#e0e1dd` | Surfaces: page background, cards, forms, modals; text on dark fills |
| `--white` | `#ffffff` | The card that holds a page, inputs, buttons |
| `--black` | `#181818` | Body text |
| `--blue` | `#1c87c9` | Fact pills: dates, prices, configured values |
| `--mediumblue` | `#415a77` | Secondary text, quantity pills, "off" chips, selected segments |
| `--lightblue` | `#778da9` | Hover and unselected fills on dark surfaces |
| `--green` | `#003e1f` | Success text, "on" chips |
| `--red` | `#d00000` | Errors and destructive warnings |
| `--yellow` | `#ffd500` | Reserved; not used yet |

**Contrast.** Text must reach 4.5:1 against its background (3:1 for text at
1.25rem and up, and for icons and focus outlines). The pairs that pass for
body-size text:

| Text | On | Ratio |
|---|---|---|
| `--black` / `--darkblue` | `--eggshell` or `--white` | 13–18:1 |
| `--mediumblue` | `--eggshell` / `--white` | 5.4 / 7.1:1 |
| `--green` | `--eggshell` | 9.4:1 |
| `--red` | `--white` | 5.7:1 |
| `--white` | `--mediumblue` / `--green` / `--darkblue` | 7.1 / 12.3 / 17.4:1 |
| `--eggshell` | `--darkblue` | 13.2:1 |

Pairs that **fail** and must not carry text: `--lightblue` on `--eggshell`
(2.6:1), `--blue` on `--eggshell` (3.0:1), `--red` on `--eggshell` (4.3:1,
use it at 1.25rem+ or on white), `--white` or `--eggshell` on `--lightblue`
(3.4 / 2.6:1) and `--white` on `--blue` (3.9:1; see deviations).

## Typography

One family: **Roboto**, loaded from Google Fonts in each page's `<head>`. Two
weights:

- **300 (light)** for everything by default: body text, titles, labels.
- **600** for emphasis: buttons, the wish form's primary action, picker group
  headings.

Don't use other weights or families (`Arial`, `bold`, `200`, `500` and `700`
in the CSS today all render as one of these two, or as a synthesized bold).
Body `line-height` is 1.5.

**Scale** (rem, so it follows the root size):

| Size | Use |
|---|---|
| 0.75rem | Pills, chips, card meta |
| 0.85rem | Hints and secondary text: "(optional)", previews, notes under a field |
| 1rem | Body, inputs, buttons, navbar, field labels (`.form-label`). The minimum for any input, or iOS zooms in on it |
| 1.1rem | Modal titles (`.title-two`), and the one-line prompt of a single-field form |
| 1.25rem | Section titles (`.title`) |
| 1.5 / 1.75 / 2 / 2.5rem | `h4` / `h3` / `h2` / `h1` |

## Shape and lines

- **One outline:** `0.15em solid var(--darkblue)`. Cards, info boxes, inputs,
  buttons and segmented controls all use it. Don't introduce other widths or
  colors for outlines.
- **Hairline:** `1px solid var(--darkblue)` separates pinned chrome (navbar,
  bottom action bar) from the content scrolling under it. `<hr>` is the same
  ink at 25% opacity. On a `--darkblue` surface (the opened phone menu), a
  divider is `1px` of `--eggshell` at 12%, via `color-mix`.
- **Radius** by size, not by component:
  - `1em` for containers and pills: cards, info boxes, the page card, pills,
    segmented controls, thumbnails.
  - `0.5em` for controls: inputs, buttons, forms, modals, alerts.
  - `100%` for round things: avatars, icon buttons.

## Elevation

The app is flat. Layers are told apart by outline and fill, not shadow.

- The **navbar** is the only element with a shadow. Don't add others, including
  on hover or focus.
- A **pinned bottom action bar** (the phone "Create wish" / "Create wishlist"
  / "Create group" button) sits on a `--white` strip with a hairline top
  border, mirroring the navbar, padded for the phone's safe area. No shadow.
- **Modals** use the `0.9` black backdrop; the modal itself has no shadow.

## Spacing

Spacing is in `em`, from this scale: **0.25, 0.5, 0.75, 1, 2em**. Use 0.25–0.5em
inside a component (pill padding, icon gaps), 0.5–1em between fields and
between a component's parts, 2em between sections and between cards.

## Layout and alignment

- **Display content is centered:** page titles, card titles, info boxes,
  modal messages and confirmations.
- **Forms with more than one field are left-aligned**, with a label above each
  field (see [Forms](#forms)). A form with one field may stay centered with a
  placeholder only.
- Full-width controls stop at **25em** (buttons); modals at **700px** wide.
- Wish, wishlist and group cards are a row: meta pill on the left, title in
  the centre, action icons on the right. On phones the title takes the first
  row and the pill and icons share the second.
- **Left and right are the line's start and end.** Pages in a right-to-left
  language (`<html dir="rtl">`, set from the language) are laid out mirrored,
  so "left" above means the start of the line. Write CSS with logical
  properties (`text-align: start`, `margin-inline-start`, `inset-inline-end`,
  `float: inline-start` after a `left`/`right` fallback), not `left` and
  `right`.
- **User-written text keeps its own direction.** Put a name, description or
  note into its element with `userText()` rather than `escapeHTML()`, or an
  English one loses its punctuation to the wrong end on an Arabic page. Inside
  a sentence, use `isolate()` (see `docs/translations.md`).

## Breakpoints and input modes

Use only these, in `em`:

| Query | What changes |
|---|---|
| `(max-width: 36em)` | Phone layout: stacked cards, full-width sort controls, pinned bottom action bar |
| `(max-width: 36em), (max-height: 36em)` | Modals take the whole screen (phones, landscape, an open keyboard) |
| `(max-width: 65em)` | The navbar collapses into the menu button |
| `(hover: hover)` | Every `:hover` style goes inside this query, so a tapped control doesn't stay half transparent on touch screens |
| `(pointer: coarse)` | Touch targets grow: icon buttons to 2.5em (40px), checkboxes to 1.25em. Combine it with `(min-width: 22em)` where a row of targets would no longer fit (a card's icons beside its date); below that they keep 2em. Never below 1.5em (24px) |

The viewport meta tag on every page is
`width=device-width, initial-scale=1, shrink-to-fit=no, interactive-widget=resizes-content`.

## Components

Reuse these before writing new CSS. Class names are in `web/css/main.css`.

### Buttons

- **Primary** (`button`): `--white` fill, the outline, 600 weight, full width
  up to 25em. Hover dims to 0.5 opacity; disabled is 0.5 opacity. One primary
  button per form or modal.
- **Secondary** (`button.button-secondary`): a quiet underlined text button
  for the alternative to the primary action, usually "Cancel".
- **Destructive** (`button.button-danger`): a primary button with `--red`
  text (5.7:1 on its `--white` fill) for an action that deletes something,
  e.g. "Delete user". The outline stays `--darkblue`; the text color alone sets
  it apart, and the button says what it deletes. It always asks `confirm()`
  first. A modal that offers several independent actions on one thing (the
  admin's account modal) may stack them as primary buttons; the destructive
  one comes last.
- **Icon button** (`.profile-icon` holding an `.icon-img`): a 2em circle with a
  24px icon. Always give it a `title` (the tooltip) and an accessible name.
- **Avatar** (`.profile-icon.icon-border` holding `user.svg` until the picture loads): a
  circle the user's picture fills, through `GetProfileImage(userID, id)` in
  `functions.js`. Without a picture the icon fills the circle to its border
  at any size, as a picture would. The large one at the top of a person's
  details is `.profile-icon-large` (5em).
- **Card button** (`button.claim-plan-button`): a compact primary button,
  sized to its text, for the one action a card exists for, such as "Plan this
  gift" on a claim. It sits in the card's action column, before its icons.
  Use it when the action is the point of the page; anything else on a card
  stays an icon. A card that asks a question has one for each answer.
- **Card action** (`button.icon-button` holding an `.icon-img` with `alt=""`):
  a bare 24px icon with no button chrome, for the actions at a card's or info
  box's bottom right. Give the button a `title` and an `aria-label`.
- **Segmented control** (`.button-grouping` of `button.button-grouping-part`):
  for picking one of a few options, e.g. Keep / Replace / Remove an image. Real
  `<button>`s with `aria-pressed`; the selected part fills `--mediumblue`.
  It is as wide as its options and centered, also in a form, whose other
  wrappers span it, but never wider than its container. Labels are as long
  as the reader's language makes them ("Planlagt", "Remplacer"), so never
  size a part to fit its English label (no fixed widths, no `flex-basis: 0`
  with `min-width: 0`). When the parts don't fit side by side, they narrow
  and their labels wrap: on phones a part's side padding drops to `0.5em`
  first, and a word breaks (hyphenated where the browser can, by the page's
  `lang`) only as a last resort. A label is never cut off by the control's
  rounded edge.
- **Progress track** (`.button-grouping.claim-progress-track`): a segmented
  control for steps that come in order, such as a claim's planned → bought →
  given. Steps not yet reached are `--white` with `--darkblue` text, the steps
  passed fill `--mediumblue` with `--white` text, and the current one fills
  `--darkblue` with `--eggshell` text at 600, so it reads as how far something
  has got. The steps are equal columns (a grid of `1fr` columns) as wide as
  the longest label, so the track looks the same whichever step is longest
  in the reader's language. Use it only where the options really are a
  sequence; for a plain choice, use the segmented control above.

Interactive elements are `<button>`, `<a>`, `<input>` or `<select>`, never a
clickable `<div>`, so they can be reached and used from the keyboard.

A `<button>` holds only phrasing content (`<span>`, `<img>`): build its
layout from spans, with `display: block` or `flex` where a part needs its own
line, never from `<div>`s or `<p>`s.

### Pills and chips

Rounded (`1em`) 0.75rem labels for facts, never for actions:

- `--blue`: dates (`.wish-updatedat-date`), prices (`.wish-price`), configured
  values (`.server-info-value`).
- `--mediumblue`: quantities (`.wish-quantity`), "off" chips.
- `--green`: "on" chips (`.is-on`).
- A claim's progress (`.claim-progress`): planned `--mediumblue`, bought
  `--darkblue` with `--eggshell` text, given `--green`. The pill always says
  the step in words; the fill only repeats it.
- No fill: absent values (`.is-muted`, italic `--mediumblue`) and warnings
  (`.is-warn`, `--red` text).

### Cards and info boxes

- **Card** (`.wish-wrapper`, `.wishlist-wrapper`, `.group-wrapper`):
  `--eggshell`, the outline, `1em` radius, 2em apart. A wish's note and image
  expand inside the card, below its row.
- **Info box** (`.wishlist-info`, `.group-info`, `.server-info`): the same
  surface, used for a page's own details above its list.
- **Claim card** (`.wish-wrapper.claim-card`, on "My claims"): a wish card
  with the claim's progress pill in the date's place, its price pill showing
  what the claim costs in all (the price its buyers set, else the wishlist's
  price × the units claimed), a "Plan this gift" card
  button (opening "Your claim") among its actions, and under its row who
  is buying it (0.85rem `--mediumblue`) and the shared note. Claims are grouped
  in sections, one per wishlist (the one the claim was made through, while
  you can see it), under a plain centered heading (the
  wishlist's name as a 1.25rem section title, then who it's for and its date),
  not under another outlined box, which would read as one more card. Past
  occasions fold away in a `<details>` below the coming ones, and given gifts
  in another below those. Gifts only the user can say whether they gave come
  first, under "Need an answer", each with its answers as card buttons.
- **Front row** (`a.front-row`, on the front page): a link to one item, the
  same in every list there: an icon, its name in body text with one line of
  0.85rem `--mediumblue` secondary text under it (whose it is, or who it's
  for), and at most one pill on the right (a date, or a claim's progress). Rows
  are left-aligned and fill their column; "Recently updated wishlists" and
  "Gifts to buy" (up to five claims still to buy, each opening its plan) sit
  side by side from 18em a column, stacking on phones, and a list with nothing
  in it is hidden rather than empty. The shortcuts above them are the same row,
  compact, with an icon and a label only.
- **List row** (`.invitation-object`, in an `.invite-list` that scrolls inside
  its module): one item of an admin list. A row that opens the item's details
  is a single `button.invitation-object` with a `title`, laid out as avatar,
  then the name in body text with secondary text (0.85rem `--mediumblue`)
  under it, then its chips; `button.admin-user` undoes the full-width,
  600-weight button look. A row that has an action of its own (deleting an
  invite, revoking an app) is a `div.invitation-object.admin-row` with the
  same layout: an icon where the avatar goes (`user-plus.svg` for an invite,
  `link.svg` for an app), the text, then the action as a card action
  (`button.icon-button.admin-row-action`) at its right end; a link in its
  secondary text (who used an invite) opens that item. The list spans its
  module and every row fills the list, so all rows are one width with their
  text on one line, lined up with the module's fields and button; never size
  a row to its text. An empty list shows one row with a centered
  0.85rem note saying so ("No one has signed in with single sign-on yet.").

### Forms

- `<form>` is an `--eggshell` column. Inputs are 3em tall, `--white`, the
  outline, `0.5em` radius, 1rem text; textareas resize vertically.
- A form's buttons share one left and right edge with its fields (up to the
  buttons' 25em). A form drawn with the outline (`form.icon-border`, the login
  and account forms) is padded so that edge is 1em inside the outline, and the
  last control sits as far from the bottom as the first from the top. Never
  let a control touch the outline.
- A wrapper `<div>` inside a form (a section that's shown or hidden) spans the
  form, so the fields in it are as wide as the others.
- **Labels** (`.form-label`) sit above their field, left-aligned. Mark
  optional fields with `<span class="form-label-optional">(optional)</span>`
  rather than marking required ones.
- **Hints** that explain a field go right under it, in a `<p class="form-hint">`
  (0.85rem, `--mediumblue`, left-aligned). Keep them to a sentence or two;
  don't use them for errors, which go in the `.form-error`.
- **One screen.** Put every field of a form on one screen. Don't split it into
  Next / Back steps.
- **Errors** appear inside the form, in a `.form-error.alert.alert-danger`
  above the buttons, and the form stays open with what was typed. Don't close
  the modal or use `alert()` for a validation or server error.
- **While saving**, disable the submit button, so a double tap can't send the
  form twice; enable it again if the save fails.
- **Buttons** end the form: the primary action, then a secondary "Cancel".

### Modals

`toggleModal(html)` shows content in `.modalContent`: `--eggshell`, `0.5em`
radius, up to 700px wide, scrolling inside when tall, full screen (less 0.5em)
on small or short screens. A page gets the dialog's markup from
`modalMarkup()` in `functions.js`; don't copy it.

**Corner controls.** The × sits in the dialog's top-right corner. A dialog
with steps also has a back arrow in the top-left corner, from
`modalBackButton(action, ...args)`, put first in its content. A dialog without
steps has none. Both are a 24px Feather icon (`x.svg`, `arrow-left.svg`) in
a 2.5rem round target, 0.5rem from the dialog's edges, so the icons line up
with the content's 1em edge and with each other. They scroll with the
content, so on a tall dialog they never sit on top of a field. A title at the top shares their row and keeps 2.5rem clear
on each side (as does the admin's avatar and details of a user); anything
else that starts a dialog starts below them.

The frame sets the space at its edges: 1em on every side (sideways, 0.5em of
padding plus the 0.5em margin fields, labels and buttons bring), with the top
margin of the first thing in it and the bottom margin of the last trimmed off,
one level into a `<form>` too. So a dialog is its content and nothing more:
a `.title-two` title first (sentence case, spaced from what follows by the
frame), then the fields, the primary button, and "Cancel" last. Don't pad or
space a dialog's edges by hand.

It opens with the zoom animation (none under reduced motion) and closes with
the × (a `<button class="close">` with an `aria-label`), Cancel, a click on
the backdrop or Escape. While it is open the page behind it is `inert`: focus starts on the dialog's first field (or its title,
when it has none), Tab and Shift+Tab stay inside it, and closing it returns
focus to the control that opened it. `toggleModal` does all of this, so a new
dialog only needs to go through it. Use `confirm()` only to confirm a
destructive action ("Remove the image from this wish?"), not to confirm a
save.

A dialog about one thing that can also end it (unclaiming a gift) puts that
destructive button last, under a 0.05em `--darkblue` rule below the form's
Cancel (`.claim-dialog-leave`), so it never reads as the form's own submit.

**Claim dialogs** (`web/js/claimFunctions.js`, shared by the wishlist page and
My claims): claiming, chipping in and "Your claim" are dialogs built from the
same fields, in this order: how many and "Others can chip in" (only for a new
claim or its organizer), the progress track, the shared note, then your share.
"Your claim" is the one place a claim is changed, from either page, and saves
the claim and its plan in one request. In it, your share gives way to the
claim's budget:

- **What it costs** (`#claim_price`), optional, with the wishlist's price for
  the units claimed as its placeholder and named in its hint. It is for the
  whole claim, so a price written in it doesn't follow a change to how many;
  the hint says so once the units change.
- **Who pays what** (`.claim-shares`): a row per person, their name on the
  left. A share you may change (your own; everyone's you can see, as
  organizer) is an amount field and a percentage field
  (`.claim-share-percent`, with a `%` after it) that fill each other in;
  anyone else's is their amount as a price pill and its percentage in
  0.85rem `--mediumblue`. On phones the name takes its own line, with the
  fields under it. The organizer's rows end in a `user-minus.svg` card action
  that takes that person off; their own row keeps the same room empty, so
  the fields line up.
- **Autofill.** Once something changes, the shares nobody chose an amount for
  are filled in with what's left of the cost; a share someone typed, even
  emptied, stays as they left it. Someone whose share you can't change and
  who hasn't set one still counts for an equal part of what's left, which
  stays theirs to fill, so it isn't all handed to you. Someone buying alone counts as paying all
  of it without that being saved, shown as the fields' placeholders. The
  percentage fields are disabled until the cost is known.
- **The coverage bar** (`.claim-coverage`): one outlined bar, a 1em pill
  0.75em tall, `--white` where nothing covers it, each share a part of it,
  the parts alternating `--mediumblue` and `--darkblue` with a 1px `--white`
  line between them. It is `aria-hidden`: the sentence under it ("$850 of
  $1200 covered.") says the same and is announced as it changes. Use the bar
  only for parts of one known whole.
- **Split evenly** (`button.button-secondary`), for the organizer when the
  cost is known and two or more shares can change.
- **Add someone buying it with you**, for the organizer when anyone can be
  added: a `<select>` and a `user-plus.svg` card action beside it. People
  added or taken off show at once and are saved with the rest. When every
  list the organizer could add someone through hides who claims and someone
  else is buying the wish, a refusal would name that buyer, so the picker
  gives way to a `form-hint` pointing to chipping in instead.

### Alerts

`.alert` with `.alert-success`, `.alert-danger` or `.alert-info`: `0.5em`
radius, the outline, text in `--green`, `--red` or `--black`.

### Navbar

`--darkblue` bar with `--eggshell` items; hover and the current page's item
fill `--mediumblue`.

## Icons

[Feather](https://feathericons.com/) icons only: 24px grid, 2px round stroke,
no fill. They live in `web/assets/` and are used as `<img class="icon-img">`.
Add a missing one from the Feather set, unchanged. On a dark surface use the
`-white` file or `.color-invert`.
Icons that point along the line (back and forward arrows, a collapsed
section's chevron, log out) are mirrored on right-to-left pages; add a new one
to that rule in `web/css/main.css`.

## Motion

Motion only answers something the user did: the modal's zoom on open, a card
expanding, a hover dimming. No motion on page load, no looping animation.
Keep state transitions at 0.3s or less, and disable new animations under
`@media (prefers-reduced-motion: reduce)`.

## Focus and accessibility

- Every interactive element shows a visible focus outline when reached by
  keyboard: `:focus-visible { outline: 0.15em solid var(--mediumblue);
  outline-offset: 0.15em; }`. Never remove an outline without replacing it.
- An icon-only control needs an accessible name: `alt` on its `<img>`, or
  `aria-label`. A `title` alone isn't enough.
- Text meets the contrast table above; nothing is told apart by color alone
  (a claimed wish says so in words, not only with a different icon color).
- Every page works from 320px wide with no horizontal scrolling.

## Writing

- **Sentence case** everywhere, no trailing colon on titles or labels ("Edit
  wish", not "Edit wish:").
- **Buttons say what happens**, with a verb and the object: "Create wish",
  "Save wish", "Remove from this wishlist". An action keeps one name through
  its flow: the button that opens a form and the form's submit button use the
  same words.
- **Errors say what went wrong and how to fix it**, without apologizing: "The
  name of the wish must be five or more letters."
- **Hints are plain and specific**: "Others can buy up to 3 × “Lego set”, so
  the name should describe one of them."
- Name things the way users see them: wishlists, wishes, claims, groups, not
  placements, records or objects.
- A claim's progress is **planned**, **bought** or **given**; what one person
  pays toward a shared claim is their **share**, and what the gift costs the
  people buying it is **what it costs** (the wishlist's is its **price**). The
  page that lists your claims is **My claims**.
- You **claim** a gift, **chip in** on someone's open claim, and **unclaim**
  (the organizer) or **leave this claim** (anyone else). The dialog for a claim
  you're on is **Your claim**; a claim icon's name says what it opens ("Your
  claim: You are buying 2 of 3.", "Chip in: …", "Claim this gift").

- Once the occasion is over, whoever manages a wish says **Got it** or **Still
  want it**. A wish they got is on their **Received gifts** page, from where it
  can be **put back**; the buyer sees it among their **given gifts**. A buyer
  who is asked answers **I gave this**, **Still giving it** or **I didn't give
  it**. Only say a gift was given when its buyer said so, or had bought it for
  an occasion that has passed.
- Offer **Still want it** only when no wishlist the wish is on has its date to
  come: it ends any claim, and someone may be about to give the gift. Without
  a date, say what it does and `confirm()` it.
- An answer about a gift takes one tap, and shows what was answered in the
  place of the card with an **Undo** button (`.claim-answered`) that gets the
  focus. Prefer this to a `confirm()` where the answer can be taken back.
- **Never hint to whoever manages a wish that it was, or wasn't, claimed.**
  Offer the same actions with the same words on every wish, and give the same
  answer. Where a claim has to be mentioned, say "in case someone had claimed
  it".

## Checking UI work

Before calling a UI change done:

1. Run it in headless Chromium (see `CLAUDE.md`) at **320, 375 and 1440px**
   wide and in landscape (812×375), with touch emulation for the phone sizes.
2. No horizontal scrolling on any page you touched; no JavaScript errors.
3. In every language in `i18n/locales`, not only English: no text runs
   outside the control or pill that holds it. Set the test account's language
   (`POST /api/auth/users/language`); the language cookie alone is overridden
   by the account's at sign-in.
4. Desktop pages you didn't mean to change are pixel-identical to `main`.
5. Keyboard: every new control can be reached with Tab, shows focus, and works
   with Enter or Space.
6. The change follows this guide, or updates it in the same PR when it
   deliberately sets a new rule.

## Known deviations

Existing code that breaks the rules above. Don't copy these; fix one when
you're already working on that code, or in a PR of its own.

| Where | Deviation | Fix |
|---|---|---|
| `.card`, `.card-header` | Use `var(--grey)`, which isn't defined | Remove the dead borders or use the hairline |
| Fact pills (`.wish-price`, `.wish-updatedat-date`, `.server-info-value`) | White on `--blue` is 3.9:1 at 0.75rem | Darken `--blue` until white text passes 4.5:1, then re-check its other uses |
| `.button-grouping-part`, navbar hover | `--white` (3.4:1) and `--eggshell` (2.6:1) text on `--lightblue` | Fill with `--mediumblue` instead |
| `.is-warn` | `--red` on `--eggshell` at 0.72rem (4.3:1) | Show it on `--white` or at 1.25rem |
| Every page `<head>` | Loads Roboto at weight 300 only, so 600 is synthesized | Load `wght@300;600` |
| `pre`, `body` | `font-family: Arial` before Roboto | Remove Arial |
| `button` | `border-radius: 5px` | `0.5em` |
| `.alert-success`, `.alert-danger`, `.modal`, `.close`, `#caption`, `.server-info-group-title` | Raw hex/rgba colors | Tokens or `color-mix` |
| `button:hover`, `.clickable:hover`, `.hoverable-*`, `.nav-item:hover` | Hover outside `(hover: hover)`; `.hoverable-*` transition over 1–2s | Move into the query; 0.3s at most |
| `.btn`, `.form-control`, `.container` breakpoints, `.chat_modul_right`, `table` | Bootstrap leftovers and unused rules | Delete when unused |
| `.modal-content` rule (`max-width: 700px`) | Targets a class that doesn't exist | Use the modal breakpoint above |
| Public wishlist's image viewer (`public.js`) | Its own modal markup, a `<span class="close">` at 40px/15px over the backdrop | Use `modalMarkup()` and the dialog's × |
| Wishlist and group dialog steps | Centered checkbox rows whose long labels wrap left-aligned on phones | Move to the form rules above (labels above fields, `.form-check`) |
| `.profile-icon`, `.clickable`, wishlist and group card actions (a wish card's claim icons are buttons) | Clickable `<div>`s and `<img>`s, named only by `title` | `<button type="button">` with an accessible name |
| Whole app | No `:focus-visible` styles | Add the focus rule above |
| Wish (until #197), login and account forms | Placeholder-only, centered, several steps, errors close the modal | Move to the form rules above |
| Wishlist and group forms (their name step until #212) | Several steps; the steps after the name have no title, field labels or Cancel, and editing a wishlist still asks `confirm()` before saving | Move to one screen with the form rules above |
| Form and modal titles in `web/js` | Trailing colons ("Add group members:") | Drop the colon |
