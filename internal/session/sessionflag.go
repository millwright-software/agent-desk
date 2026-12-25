package session

// SessionFlag is a manual marker the user cycles with the `u` key. It is a
// quiet visual overlay on the status dot only — it never affects automatic
// status detection, and a flagged session does not count as needing attention.
//
// The values are persisted (in the tool_data blob), so their numeric order is
// a stable contract: append new states, don't reorder existing ones.
type SessionFlag int

const (
	FlagNone       SessionFlag = iota // no marker; dot shows live status
	FlagUnread                        // bright green: "come back to this"
	FlagParkedRed                     // dim red: shelved / skip visually
	FlagParkedBlue                    // dim blue: shelved, second bucket
	FlagSnoozed                       // dim red + wake time: parked until SnoozeUntil, then unread
	FlagArchived                      // put away with no wake time; kept, out of the live list
)

// Next returns the next flag in the u-key cycle:
// none → unread → parked-red → parked-blue → none. A snoozed session leaves
// the cycle at none (the u key cancels the snooze); snoozed is only ever
// entered through the s key.
func (f SessionFlag) Next() SessionFlag {
	switch f {
	case FlagNone:
		return FlagUnread
	case FlagUnread:
		return FlagParkedRed
	case FlagParkedRed:
		return FlagParkedBlue
	default:
		return FlagNone
	}
}

// IsSet reports whether any marker is applied.
func (f SessionFlag) IsSet() bool { return f != FlagNone }

// IsParked reports whether the flag is one of the shelved/dimmed states.
func (f SessionFlag) IsParked() bool {
	return f == FlagParkedRed || f == FlagParkedBlue || f == FlagSnoozed || f == FlagArchived
}

// IsFolded reports whether the session is drawn in a fold at the bottom of
// the list (Snoozed or Archived) instead of in its group's rows.
func (f SessionFlag) IsFolded() bool { return f == FlagSnoozed || f == FlagArchived }

// IsSkipped reports whether attached Shift+Left/Right switching should pass
// over the session: red parking and snoozing both mean "not now".
func (f SessionFlag) IsSkipped() bool {
	return f == FlagParkedRed || f == FlagSnoozed || f == FlagArchived
}
