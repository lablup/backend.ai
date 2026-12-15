package app

// loginHistorySlot is the slot of the LoginHistory (REST tag loginhistory). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type loginHistorySlot struct{ emptySlot }
