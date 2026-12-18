package domain

import "time"

// A test lesson's assignment is open for AssignmentWindow at a time, and gains
// as much again once less than WindowMargin of it is left, so a course never
// closes on a class that still has it.
const (
	AssignmentWindow = 365 * 24 * time.Hour
	WindowMargin     = 30 * 24 * time.Hour
)
