package domain

import (
	"slices"
	"time"

	notificationsdomain "quizzivy/internal/modules/notifications/domain"
)

const (
	// NoticeWindow is how long the changes to one class's sessions join the
	// notice the first of them opened.
	NoticeWindow = 10 * time.Minute
	// NoticeKept is how long a class's notice is kept: long past the day its
	// email may wait for the daily limit.
	NoticeKept = 30 * 24 * time.Hour
)

// Telling is whether a writer asked to tell the class about a change (the
// contract's notify), and the short note that goes with a change to a weekly
// series, which keeps none itself.
type Telling struct {
	Notify bool
	Note   *string
}

// Meeting is when and where a class meets, as its students know it.
type Meeting struct {
	StartsAt        time.Time `json:"startsAt"`
	DurationMinutes int       `json:"durationMinutes"`
	Room            *string   `json:"room"`
	Note            *string   `json:"note"`
}

func (m *Meeting) over(now time.Time) bool {
	return !m.StartsAt.Add(time.Duration(m.DurationMinutes) * time.Minute).After(now)
}

// Entry is one session, or one weekly series, in a class's notice. Before is
// how it met when the notice took it in and After how it meets now, nil while it
// does not; for a series each is its first date under the change that is still
// to come. Told is how the notice last said it meets, where that has changed
// since. Key names it, and changes with a series that a change gives a new row.
//
// Restores is set where the session was cancelled before, and not new. Stands
// is when the stored session starts, cancelled or not. LastDate is the last date
// a series that stops meets. By is who changed it, the latest last.
type Entry struct {
	Key      string     `json:"key"`
	Weekly   bool       `json:"weekly"`
	Before   *Meeting   `json:"before"`
	After    *Meeting   `json:"after"`
	Told     *Meeting   `json:"told"`
	Restores bool       `json:"restores"`
	Stands   time.Time  `json:"stands"`
	LastDate *time.Time `json:"lastDate"`
	Note     *string    `json:"note"`
	By       []string   `json:"by"`
}

// Move is one write to a class's sessions as a notice takes it in: the entry it
// makes, which replaces the one under Was. With Anew it says all there is to
// say, else what the class knew before stays from the one it replaces. The
// entries of the dates that the write to a series drops (Drops) go with it.
type Move struct {
	Entry
	Was   string
	Anew  bool
	Drops *Cut
}

// Cut is a series' dates from From on.
type Cut struct {
	SeriesID string
	From     time.Time
	Starts   time.Time
}

func (c *Cut) holds(e Entry) bool {
	if c == nil || e.Weekly {
		return false
	}
	id, err := ParseSessionID(e.Key)
	return err == nil && id.SeriesID == c.SeriesID && !id.Date.Before(c.From) && !e.Stands.Before(c.Starts)
}

// Notice is what a class is told about its sessions during one NoticeWindow.
type Notice struct {
	ID       string
	Entries  []Entry
	Authors  []string
	OpenedAt time.Time
}

// Take takes m in, made by a writer who asked to tell the class or not, and
// reports whether the notice changed. A change nobody asked to tell joins only
// when it corrects something the notice already says, so that the class is never
// left with what no longer holds; and one with nothing to say, to a session that
// is over or was cancelled already, joins only then too.
func (n *Notice) Take(m Move, by string, notify bool, now time.Time) bool {
	var held *Entry
	dropped := false
	kept := make([]Entry, 0, len(n.Entries)+1)
	for i := range n.Entries {
		switch e := n.Entries[i]; {
		case m.Was != "" && e.Key == m.Was:
			held = &n.Entries[i]
		case m.Drops.holds(e):
			dropped = true
		default:
			kept = append(kept, e)
		}
	}
	if held == nil && !dropped && (!notify || len(m.changes(now)) == 0) {
		return false
	}
	entry := m.Entry
	switch {
	case held != nil && m.Anew && len(m.changes(now)) == 0:
		// It took nothing away that the notice has not said.
		if !dropped {
			return false
		}
		entry = *held
	case held != nil:
		entry = held.then(m)
	}
	entry.By = latest(entry.By, by)
	n.Entries, n.Authors = append(kept, entry), latest(n.Authors, by)
	return true
}

func latest(ids []string, id string) []string {
	return append(slices.DeleteFunc(slices.Clone(ids), func(other string) bool { return other == id }), id)
}

func (e Entry) then(m Move) Entry {
	next := m.Entry
	if !m.Anew {
		next.Before, next.Restores = e.Before, e.Restores
		if next.LastDate == nil {
			next.LastDate = e.LastDate
		}
	}
	if next.Weekly && next.Note == nil {
		next.Note = e.Note
	}
	next.Told, next.By = e.Told, e.By
	if e.After != nil {
		next.Told = e.After
	}
	return next
}

// Author is the latest writer of n who is not except, and empty for none.
func (n Notice) Author(except string) string {
	for _, id := range slices.Backward(n.Authors) {
		if id != except {
			return id
		}
	}
	return ""
}

// Change is one line of what a class is told, in the words of a notification's
// SessionChange: what the session is now and, where it was edited, what it was.
// Net is false for a line that only takes back what the same notice said, which
// the app shows, since somebody may have read it, and the email, which is sent
// once and at the end, does not. By is who made it.
type Change struct {
	Change   string
	Meeting  Meeting
	Previous *Meeting
	Fields   []string
	LastDate *time.Time
	Note     *string
	Net      bool
	By       []string
}

// Over reports whether nothing c tells of is still to come at now.
func (c Change) Over(now time.Time) bool {
	return c.Meeting.over(now) && (c.Previous == nil || c.Previous.over(now))
}

// Theirs reports whether somebody other than userID made c.
func (c Change) Theirs(userID string) bool {
	return slices.ContainsFunc(c.By, func(id string) bool { return id != userID })
}

// Changes is what n tells at now, by when each session meets.
func (n Notice) Changes(now time.Time) []Change {
	var out []Change
	for _, e := range n.Entries {
		out = append(out, e.changes(now)...)
	}
	slices.SortStableFunc(out, func(a, b Change) int { return a.Meeting.StartsAt.Compare(b.Meeting.StartsAt) })
	return out
}

func (e Entry) changes(now time.Time) []Change {
	line := func(single, weekly string, m Meeting, net bool) Change {
		c := Change{Change: single, Meeting: m, Note: e.Note, Net: net, By: e.By}
		if e.Weekly {
			c.Change = weekly
		}
		return c
	}
	var out []Change
	switch {
	case e.Before != nil && e.After != nil:
		c := line(notificationsdomain.SessionRestored, notificationsdomain.SessionRestored, *e.After, false)
		if c.Fields = altered(*e.Before, *e.After); len(c.Fields) > 0 {
			c = line(notificationsdomain.SessionEdited, notificationsdomain.WeeklyChanged, *e.After, true)
			c.Previous, c.Fields = e.Before, altered(*e.Before, *e.After)
		}
		out = append(out, c)
	case e.After != nil && e.Restores:
		out = append(out, line(notificationsdomain.SessionRestored, notificationsdomain.SessionRestored, *e.After, true))
	case e.After != nil:
		out = append(out, line(notificationsdomain.SessionAdded, notificationsdomain.WeeklyAdded, *e.After, true))
	default:
		for _, m := range e.missed() {
			c := line(notificationsdomain.SessionCancelled, notificationsdomain.WeeklyEnded, m, e.Before != nil)
			if e.Weekly {
				c.LastDate = e.LastDate
			}
			out = append(out, c)
		}
	}
	return slices.DeleteFunc(out, func(c Change) bool { return c.Over(now) })
}

// missed is when a class that comes to e no more may still think it meets: the
// time its timetable had, and the other that this notice said.
func (e Entry) missed() []Meeting {
	var out []Meeting
	if e.Before != nil {
		out = append(out, *e.Before)
	}
	if e.Told != nil && (e.Before == nil || !e.Before.StartsAt.Equal(e.Told.StartsAt)) {
		out = append(out, *e.Told)
	}
	return out
}

func altered(a, b Meeting) []string {
	var out []string
	if !a.StartsAt.Equal(b.StartsAt) {
		out = append(out, notificationsdomain.SessionTime)
	}
	if a.DurationMinutes != b.DurationMinutes {
		out = append(out, notificationsdomain.SessionLength)
	}
	if !SameText(a.Room, b.Room) {
		out = append(out, notificationsdomain.SessionRoom)
	}
	if !SameText(a.Note, b.Note) {
		out = append(out, notificationsdomain.SessionNote)
	}
	return out
}

func meeting(s *Series, f Fields) *Meeting {
	if f.CancelledAt != nil {
		return nil
	}
	m := &Meeting{StartsAt: f.StartsAt, DurationMinutes: f.DurationMinutes, Room: f.Room, Note: f.Note}
	if m.Room == nil && s != nil {
		m.Room = s.Room
	}
	return m
}

// upcoming is the first of s's meetings from the date from on that is not over
// at now, or nil.
func (s Series) upcoming(from, now time.Time) *Meeting {
	if from = Day(from); from.Before(s.StartsOn) {
		from = s.StartsOn
	}
	for day := from.AddDate(0, 0, (int(s.Weekday)-int(WeekdayOf(from))+7)%7); s.EndsOn == nil || !day.After(*s.EndsOn); day = day.AddDate(0, 0, 7) {
		m := &Meeting{StartsAt: s.StartsAt(day), DurationMinutes: s.DurationMinutes, Room: s.Room}
		if !m.over(now) {
			return m
		}
	}
	return nil
}

// lastBy is the last date s meets no later than day, or nil when it has not met
// by then.
func (s Series) lastBy(day time.Time) *time.Time {
	if day = Day(day); s.EndsOn != nil && s.EndsOn.Before(day) {
		day = *s.EndsOn
	}
	day = day.AddDate(0, 0, -((int(WeekdayOf(day)) - int(s.Weekday) + 7) % 7))
	if day.Before(s.StartsOn) {
		return nil
	}
	return &day
}

func (s Series) cut(from time.Time) *Cut {
	return &Cut{SeriesID: s.ID, From: Day(from), Starts: s.DayStart(from)}
}

// Move is a new session, or a new weekly one, as its class's notice takes it.
func (c Created) Move(by Writer) Move {
	if c.Series != nil {
		return Move{Entry: Entry{Key: c.Series.ID, Weekly: true, After: c.Series.upcoming(c.Series.StartsOn, by.Now), Note: by.Tell.Note}}
	}
	return Move{Entry: Entry{Key: OneOffID(c.Row.ID).String(), After: meeting(nil, FieldsOf(*c.Row)), Stands: c.Row.StartsAt, Note: c.Row.Note}}
}

// Moved is what the edit e of f is in the class's notice.
func (f Found) Moved(e Edit) Move {
	held, key := f.Fields(), f.ID.String()
	return Move{Was: key, Entry: Entry{
		Key: key, Before: meeting(f.Series, held), After: meeting(f.Series, e.Fields),
		Restores: held.CancelledAt != nil, Stands: e.Fields.StartsAt, Note: e.Fields.Note,
	}}
}

// Deleted is what the one-off f is in the class's notice once it is deleted.
func (f Found) Deleted() Move {
	held, key := f.Fields(), f.ID.String()
	return Move{Was: key, Entry: Entry{Key: key, Before: meeting(nil, held), Restores: held.CancelledAt != nil, Stands: held.StartsAt}}
}

// Moved is what the change p makes of s, stored as next, is in the class's
// notice: one entry for the whole series. A series that had not begun is the one
// the notice may already hold.
func (s Series) Moved(p Split, next Series, by Writer) Move {
	m := Move{Drops: s.cut(p.From), Entry: Entry{
		Key: next.ID, Weekly: true, Before: s.upcoming(p.From, by.Now), After: next.upcoming(p.From, by.Now), Note: by.Tell.Note,
	}}
	if p.InPlace {
		m.Was = s.ID
		return m
	}
	m.LastDate = s.lastBy(p.From.AddDate(0, 0, -1))
	return m
}

// Ended is what the ending e of s is in the class's notice. One that leaves s
// no date it met is the end of the series the notice may already hold; else the
// series stays as the notice has it, and its end is told beside it.
func (s Series) Ended(e Ending, by Writer) Move {
	after := e.LastDate.AddDate(0, 0, 1)
	last := s.lastBy(e.LastDate)
	if e.Remove || last == nil {
		return Move{Was: s.ID, Drops: s.cut(s.StartsOn), Entry: Entry{
			Key: s.ID, Weekly: true, Before: s.upcoming(s.StartsOn, by.Now), Note: by.Tell.Note,
		}}
	}
	key := s.ID + ".end"
	return Move{Was: key, Anew: true, Drops: s.cut(after), Entry: Entry{
		Key: key, Weekly: true, Before: s.upcoming(after, by.Now), LastDate: last, Note: by.Tell.Note,
	}}
}
