# 2026-12-07 — Dense list, group saves safe across windows, Archive (v1.0.32, v1.0.33)

## Dense list (v1.0.32)

**Ask (12/6):** "there's like just too much empty white space to show that
hierarchy ... the color dot doesn't need to be there ... some sort of other
visual way to save the column width." Shown three options, he picked the
color bar ("option C"), and added: drop the numbers in front of group names,
"why not have the little arrow on the tick?" Read as: the group arrow in the
same column as the session ticks. Not yet confirmed by him.

A session row was six columns of prefix (selection arrow, `├─`, space, dot,
space). It is now one: a tick in the state color (`▍`; idle a thinner `▏`;
error keeps `✕` plus a space), in its group arrow's column. Selection is the
highlighted title only; the tick keeps its state color. Sub-sessions sit two
columns in. Group headers lost the `1·`–`9·` prefix; the keys still work. The
per-session color swatch became `▪` so it is not read as a second tick.
`TestDenseListRows` renders rows and asserts the shape (`SHOW_ROWS=1` prints
them). `TreeConnectorStyle`, `TreeConnectorSelStyle`, `SessionSelectionPrefix`
and `GroupHotkeyStyle` are now unused in styles.go and can go.

## Group saves (v1.0.32)

**Ask:** "number one quick" (the multi-window data-loss item); he runs one
window mostly, sometimes two or three.

The July survey's worst item was already fixed here: `SaveInstances` is
upsert-only and refuses an empty list. Two gaps were left:

- `SaveGroups` did `DELETE FROM groups` and rewrote the table from the saving
  window's tree, and `SaveGroupsOnly` runs on every expand or collapse. A
  group created in window B was erased by window A. Now an upsert
  (`ON CONFLICT(path) DO UPDATE`) plus an explicit removed list.
- The tree records paths it deleted or renamed away (`markRemoved` in
  `DeleteGroup` and `RenameGroup`); `RemovedPaths` leaves out any path that is
  live again. The TUI saves from `ShallowCopyForSave`, on a goroutine, so the
  copy carries a snapshot of the list and `ForgetRemoved` on the copy clears
  the real tree under a mutex. Without that the real tree would re-delete the
  same paths on every save, including a group another window later created
  with that name.
- `RenameGroup` onto a path another group held replaced that group in the
  map; its sessions left the list until restart. It returns an error now and
  the dialog shows it.

Still open: a window saving a whole session row from an old snapshot can
overwrite a newer title, group or marker from another window. The storage
watcher's reload makes it rare. `UPSTREAM-PORT-CANDIDATES.md` has a status
block for all of this.

## Archive (v1.0.33)

**Ask:** his snooze tally was 13 "In a month", 12 "In 2 weeks", 11 "Next
Monday" of 44. Asked what the month picks meant: "there's stuff that I just
like park ... and I just want to be able to retrieve later."

- `FlagArchived` (appended, value 5, so stored flags keep their meaning).
  `Instance.Archive()` sets it with a zero wake time. `IsParked`, `IsSkipped`
  and the new `IsFolded` include it; `SnoozeDue` never fires for it.
- Entry is the snooze picker's last row, "Archive" (`pickerRows` in
  snooze_dialog.go; a zero `At`, which `snoozeSession` reads as archive). No
  new key. The pick is tallied as "Archive", so `agent-desk snooze` will show
  whether it replaces the month picks.
- `flatten` emits a second fold, `ArchiveFoldKey`, under Snoozed, through one
  `emitFold`. Open state is the same `SnoozeOpen` map under its own key.
- Back out: attaching (the existing "attach clears any marker") or `u`
  (`Next()` lands on none). Both rebuild the list.
- An older binary reading flag 5 draws the session as unmarked and `u` clears
  it. Nothing breaks, but a machine on an older version shows archived
  sessions in their groups.

## List margin and mark shapes (v1.0.34)

**Ask (after seeing v1.0.33 live):** "put like a slight padding margin on the
left? The ticks are all the way to the left, so a little bit hard to read.
But yeah, the thin gray ones are fine. The thick ones are good ... smaller
circles or anything ... I saw that tiny X. I'm all for that, just kind of some
visual separator, the different statuses."

`listMargin` (one space) leads every row: group headers, session rows, the
fold rows. A bar is now only what the agent is doing (thick running or
waiting, thin idle); marks set with `u` are shapes (`•` unread, `▪` parked
red or blue); `✕` stays for error. Every mark is followed by a space so titles
share a column, which gives back one of the five columns the dense list
saved. Running and waiting still differ by color alone; offered a separate
glyph for waiting, not asked for.

## Decided against

Read-only transcript outline in the preview (the Juggler-survey idea). Shown
as a sketch 12/7; Eric: "I don't know if that number five is useful for me at
all." Not building it.

## Not verified

None of the three has been seen on screen by anyone. The tests cover row
shape, order, counts and the two-window save; colors and the fold rows'
look are untested by eye.
