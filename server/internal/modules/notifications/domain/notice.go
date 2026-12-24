package domain

import (
	"time"
	"unicode/utf8"
)

// MaxDedupeKey is the longest dedupe key a notice may carry, in characters.
const MaxDedupeKey = 200

// Merge says what a Notice does to the notification its user already holds
// under the same dedupe key. It is a closed set, and the store applies it
// inside the one statement that writes the row, so that no caller can make a
// merge depend on a row read beforehand. The zero value is not a mode.
type Merge int

const (
	// Replace stores the notice's params in place of the stored ones.
	Replace Merge = iota + 1
	// Add stores the notice's params with count and toGrade, where the notice
	// carries them, added to the stored ones; a stored row without one counts
	// as zero.
	Add
	// Renew writes the notice in place of the stored row as a new
	// notification: a new id, so it lists first, and created now, so
	// domain.Retention counts from its latest write. The count of a notice
	// that carries one is added to the stored one while that row is unread, and
	// starts again from the notice's once the row was read.
	Renew
	// Since joins the notice to a row written less than ChangeWindow ago, and
	// is Renew otherwise. A joined row keeps its id, its place and its
	// previousScore, so that several changes of a mark read as one, from the
	// mark before the first to the mark after the last; it is removed when that
	// leaves the mark as it was.
	Since
)

// ChangeWindow is how long the changes a teacher makes one after another are
// told as one: the email about them waits as long.
const ChangeWindow = 10 * time.Minute

// Notice is one notification as a producer hands it in. DedupeKey names the
// thing it is about for its user: a second notice with the same user and key
// merges into the first and makes it unread again, instead of adding a row.
type Notice struct {
	UserID    string
	Kind      Kind
	Params    Params
	Target    *Target
	DedupeKey string
	Merge     Merge
	// AttemptID is the paper a submission notice is about, or the attempt a
	// teacher extended, reset or voided. The in-app item does not store it;
	// the submissions digest it emails counts the papers its bucket's notices
	// named (T-R7.13), and the email about an attempt reads it.
	AttemptID string
}

// Validate answers the first of ErrNoRecipient, ErrUnknownKind,
// ErrParamsMismatch, ErrInvalidParams, ErrInvalidTarget, ErrInvalidDedupeKey
// and ErrUnknownMerge that applies, and nil for a notice the store can write.
func (n Notice) Validate() error {
	if n.UserID == "" {
		return ErrNoRecipient
	}
	if !n.Kind.Known() {
		return ErrUnknownKind
	}
	if n.Params == nil || n.Params.Kind() != n.Kind {
		return ErrParamsMismatch
	}
	if _, err := Encode(n.Params); err != nil {
		return err
	}
	if n.Target != nil {
		if err := n.Target.Validate(); err != nil {
			return err
		}
	}
	if length := utf8.RuneCountInString(n.DedupeKey); length < 1 || length > MaxDedupeKey {
		return ErrInvalidDedupeKey
	}
	if !idOrNone(n.AttemptID) {
		return ErrInvalidTarget
	}
	if n.Merge < Replace || n.Merge > Since {
		return ErrUnknownMerge
	}
	return nil
}
