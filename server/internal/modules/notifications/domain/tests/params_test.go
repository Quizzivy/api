package domain_test

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/notifications/domain"
)

var closes = time.Date(2026, 10, 24, 14, 0, 0, 0, time.UTC)

var everyKind = []struct {
	params domain.Params
	kind   domain.Kind
	names  []string
}{
	{domain.Submitted{Title: "Đề giữa kỳ", Count: 6, ToGrade: 2}, domain.AttemptSubmitted, []string{"count", "title", "toGrade"}},
	{domain.Flagged{StudentName: "Lê Hoàng Nam", Title: "Đề giữa kỳ", FocusLost: 3}, domain.AttemptFlagged, []string{"focusLost", "studentName", "title"}},
	{domain.LateAnswers{StudentName: "Lê Hoàng Nam", Title: "Đề giữa kỳ", Count: 2}, domain.AttemptLateAnswers, []string{"count", "studentName", "title"}},
	{domain.Closing{Title: "Đề giữa kỳ", NotSubmitted: 4}, domain.AssignmentClosing, []string{"notSubmitted", "title"}},
	{domain.Joined{StudentName: "Nguyễn Gia Bảo", ClassName: "IELTS Foundation A"}, domain.ClassJoined, []string{"className", "studentName"}},
	{domain.Opened{Title: "Đề giữa kỳ", ClosesAt: closes}, domain.AssignmentOpened, []string{"closesAt", "title"}},
	{domain.DueSoon{Title: "Đề giữa kỳ", ClosesAt: closes}, domain.AssignmentDueSoon, []string{"closesAt", "title"}},
	{domain.Extended{Title: "Đề giữa kỳ", ClosesAt: closes, TeacherName: "Cô Thương"}, domain.AssignmentExtended, []string{"closesAt", "teacherName", "title"}},
	{domain.Rescheduled{Title: "Đề giữa kỳ", OpensAt: closes.Add(-48 * time.Hour), ClosesAt: closes, TeacherName: "Cô Thương"}, domain.AssignmentRescheduled, []string{"closesAt", "opensAt", "teacherName", "title"}},
	{domain.Reopened{Title: "Đề giữa kỳ", ClosesAt: closes, TeacherName: "Cô Thương"}, domain.AssignmentReopened, []string{"closesAt", "teacherName", "title"}},
	{domain.Deleted{Title: "Đề giữa kỳ", TeacherName: "Cô Thương"}, domain.AssignmentDeleted, []string{"teacherName", "title"}},
	{domain.Missed{Title: "Đề giữa kỳ", ClosesAt: closes, TeacherName: "Cô Thương"}, domain.AssignmentMissed, []string{"closesAt", "teacherName", "title"}},
	{domain.MoreTime{Title: "Đề giữa kỳ", Minutes: 15, TeacherName: "Cô Thương"}, domain.AttemptExtended, []string{"minutes", "teacherName", "title"}},
	{domain.Reset{Title: "Đề giữa kỳ", TeacherName: "Cô Thương"}, domain.AttemptReset, []string{"teacherName", "title"}},
	{domain.Voided{Title: "Đề giữa kỳ", TeacherName: "Cô Thương"}, domain.AttemptVoided, []string{"teacherName", "title"}},
	{domain.MarkChanged{Title: "Đề giữa kỳ", PreviousScore: 0, Score: 7.25, MaxScore: 10, TeacherName: "Cô Thương"}, domain.ResultChanged, []string{"maxScore", "previousScore", "score", "teacherName", "title"}},
	{domain.CourseGiven{Name: "IELTS 5.0", ClassName: "Lớp A", TeacherName: "Cô Thương"}, domain.CourseAssigned, []string{"className", "name", "teacherName"}},
	{domain.Enrolled{ClassName: "Lớp A", TeacherName: "Cô Thương"}, domain.ClassEnrolled, []string{"className", "teacherName"}},
	{domain.Removed{ClassName: "Lớp A", TeacherName: "Cô Thương"}, domain.ClassRemoved, []string{"className", "teacherName"}},
	{domain.SessionsChanged{ClassName: "Lớp A", TeacherName: "Cô Thương", Changes: sessionChanges}, domain.SessionChanged, []string{"changes", "className", "count", "teacherName"}},
	{domain.SessionsChanged{ClassName: "Lớp A", TeacherName: "Quản trị viên", Changes: sessionChanges, ByColleague: true}, domain.SessionChangedByColleague, []string{"changes", "className", "count", "teacherName"}},
	{domain.Ready{Title: "Đề giữa kỳ"}, domain.ResultReady, []string{"title"}},
	{domain.AllowanceWarning{Used: 16_500, Allowance: 20_000}, domain.AIAllowanceWarning, []string{"allowance", "used"}},
	{domain.CreditRequest{TeacherName: "Nguyễn Thị Lan", Credits: 20_000}, domain.AICreditRequest, []string{"credits", "teacherName"}},
	{domain.CreditRequestDecided{Credits: 20_000, Decision: domain.DecisionApproved}, domain.AICreditRequestDecided, []string{"credits", "decision"}},
	{domain.Transferred{TeacherName: "Nguyễn Thị Lan", Count: 42}, domain.ContentTransferred, []string{"count", "teacherName"}},
	{domain.TeacherChanged{ClassName: "IELTS Foundation A"}, domain.ClassTeacherChanged, []string{"className"}},
	{domain.TeacherChanged{ClassName: "IELTS Foundation A", TeacherName: &newTeacher}, domain.ClassTeacherChanged, []string{"className", "teacherName"}},
	{domain.Shared{SharerName: "Nguyễn Thị Lan", ContentKind: domain.ShareTest, Name: "Đề giữa kỳ", Access: domain.ShareEdit}, domain.ContentShared, []string{"access", "contentKind", "name", "sharerName"}},
	{domain.Shared{SharerName: "Nguyễn Thị Lan", ContentKind: domain.ShareQuestionSet, Name: "Bộ ngữ pháp", Access: domain.ShareUse, Message: &sharerMessage}, domain.ContentShared, []string{"access", "contentKind", "message", "name", "sharerName"}},
	{domain.PublishedByCollaborator{EditorName: "Trần Minh Khoa", Title: "Đề giữa kỳ", Version: 3}, domain.TestPublishedByCollaborator, []string{"editorName", "title", "version"}},
	{domain.MessageNotice{SenderName: "Lê Hà My", Count: 2, Excerpt: "Em nộp bài muộn được không ạ?"}, domain.MessageReceived, []string{"count", "excerpt", "senderName"}},
	{domain.TeacherMessageNotice{SenderName: "Cô Thương", Count: 1, Excerpt: "bai-tap.pdf"}, domain.MessageFromTeacher, []string{"count", "excerpt", "senderName"}},
	{domain.TeacherMessageNotice{SenderName: "Cô Thương", Count: 3, Excerpt: "Lớp nghỉ thứ Sáu", ClassName: &announcedIn}, domain.MessageFromTeacher, []string{"className", "count", "excerpt", "senderName"}},
	{domain.Weekly{Count: 1, ToGrade: 1, Flagged: 0, ClassNames: []string{"Lớp A", "Lớp B"}}, domain.SummaryWeekly, []string{"classNames", "count", "flagged", "toGrade"}},
	{domain.Practice{Count: 12}, domain.PracticeReminder, []string{"count"}},
	{domain.Practice{Units: &domain.OpenedUnits{Count: 2, Name: "Unit 3: Travel"}}, domain.PracticeReminder, []string{"count", "unitCount", "unitName"}},
}

// sessionChanges are one change of each sort the contract's SessionChange has.
var sessionChanges = []domain.SessionChange{
	{Change: domain.SessionCancelled, StartsAt: closes, DurationMinutes: 90, Room: new("Phòng 3"), Note: new("Cô ốm, lớp học bù sau.")},
	{Change: domain.SessionEdited, StartsAt: closes, DurationMinutes: 90, PreviousStartsAt: new(closes.Add(-24 * time.Hour)), PreviousRoom: new("Phòng 3"), Fields: []string{domain.SessionTime, domain.SessionRoom}},
	{Change: domain.SessionAdded, StartsAt: closes, DurationMinutes: 45},
	{Change: domain.SessionRestored, StartsAt: closes, DurationMinutes: 90},
	{Change: domain.WeeklyAdded, StartsAt: closes, DurationMinutes: 90},
	{Change: domain.WeeklyChanged, StartsAt: closes, DurationMinutes: 120, PreviousStartsAt: new(closes), Fields: []string{domain.SessionLength}},
	{Change: domain.WeeklyEnded, StartsAt: closes, DurationMinutes: 90, LastDate: new("2026-10-17")},
}

var announcedIn = "IELTS Foundation A"

var sharerMessage = "Cô dùng bộ này cho lớp tối nhé."

var newTeacher = "Trần Minh Khoa"

func distinctKinds() int {
	seen := map[domain.Kind]bool{}
	for _, c := range everyKind {
		seen[c.kind] = true
	}
	return len(seen)
}

func contract(t *testing.T) *openapi3.T {
	t.Helper()
	spec, err := openapi.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func schema(t *testing.T, name string) *openapi3.Schema {
	t.Helper()
	ref := contract(t).Components.Schemas[name]
	if ref == nil || ref.Value == nil {
		t.Fatalf("the contract has no %s", name)
	}
	return ref.Value
}

func encoded(t *testing.T, p domain.Params) map[string]any {
	t.Helper()
	raw, err := domain.Encode(p)
	if err != nil {
		t.Fatalf("%T: %v", p, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%T encodes %s: %v", p, raw, err)
	}
	return out
}

func enum(t *testing.T, s *openapi3.Schema) []string {
	t.Helper()
	out := make([]string, 0, len(s.Enum))
	for _, v := range s.Enum {
		out = append(out, v.(string))
	}
	slices.Sort(out)
	return out
}

func TestEachKindEncodesExactlyItsOwnNames(t *testing.T) {
	for _, c := range everyKind {
		if got := c.params.Kind(); got != c.kind {
			t.Errorf("%T is for %s, want %s", c.params, got, c.kind)
		}
		if got := slices.Sorted(maps.Keys(encoded(t, c.params))); !slices.Equal(got, c.names) {
			t.Errorf("%s encodes %v, want exactly %v", c.kind, got, c.names)
		}
	}
}

func TestTheEncodedParamsAreTheContracts(t *testing.T) {
	params := schema(t, "NotificationParams")
	used := map[string]bool{}
	for _, c := range everyKind {
		object := encoded(t, c.params)
		if err := params.VisitJSON(object); err != nil {
			t.Errorf("%s: the contract refuses %v: %v", c.kind, object, err)
		}
		for name := range object {
			used[name] = true
		}
	}
	declared := slices.Sorted(maps.Keys(params.Properties))
	if got := slices.Sorted(maps.Keys(used)); !slices.Equal(got, declared) {
		t.Errorf("the kinds encode %v, the contract declares %v", got, declared)
	}
	if params.AdditionalProperties.Has == nil || *params.AdditionalProperties.Has {
		t.Error("NotificationParams is not a closed object")
	}
}

var kindRow = regexp.MustCompile("^\\| `([a-z_.]+)` \\| [^|]+ \\| (.+) \\|$")

// optionalName is the param or params after ", and " in a kind's row, which it
// carries only sometimes: one, or two that come together ("`a` with `b`").
var optionalName = regexp.MustCompile("^`([a-zA-Z]+)`(?: with `([a-zA-Z]+)`)? (?:for|when) ")

// kindRemark is a remark in parentheses after a kind's params, such as
// attempt.flagged's on its repeats under a flexible assignment (F1).
var kindRemark = regexp.MustCompile(` \([^|]*\)$`)

// paramName is one listed param. The list ends at the first item that is not
// one, a remark in prose such as message.received's on the threads it comes
// from and the className it never carries (F2).
var paramName = regexp.MustCompile("^`([a-zA-Z]+)`$")

func TestTheContractsKindTableIsWhatEachKindEncodes(t *testing.T) {
	kinds := schema(t, "NotificationKind")
	required, optional := map[string][]string{}, map[string][]string{}
	for _, line := range strings.Split(kinds.Description, "\n") {
		row := kindRow.FindStringSubmatch(strings.TrimSpace(line))
		if row == nil {
			continue
		}
		cells := strings.SplitN(kindRemark.ReplaceAllString(row[2], ""), ", and ", 2)
		var names []string
		for _, item := range strings.Split(cells[0], ", ") {
			name := paramName.FindStringSubmatch(item)
			if name == nil {
				break
			}
			names = append(names, name[1])
		}
		slices.Sort(names)
		required[row[1]] = names
		if len(cells) == 2 {
			optional[row[1]] = slices.DeleteFunc(optionalName.FindStringSubmatch(cells[1])[1:], func(name string) bool { return name == "" })
		}
	}
	var known []string
	encodes := map[string]map[string]bool{}
	for _, c := range everyKind {
		if !slices.Contains(known, string(c.kind)) {
			known = append(known, string(c.kind))
		}
		if !c.kind.Known() {
			t.Errorf("%s is not a kind the domain knows", c.kind)
		}
		want := required[string(c.kind)]
		if extra := len(c.names) - len(want); extra > 0 {
			want = slices.Sorted(slices.Values(append(slices.Clone(want), optional[string(c.kind)]...)))
		}
		if !slices.Equal(want, c.names) {
			t.Errorf("the contract says %s carries %v (and may carry %v), it encodes %v", c.kind, required[string(c.kind)], optional[string(c.kind)], c.names)
		}
		if encodes[string(c.kind)] == nil {
			encodes[string(c.kind)] = map[string]bool{}
		}
		encodes[string(c.kind)][strings.Join(c.names, ",")] = true
	}
	for kind, names := range optional {
		if len(encodes[kind]) != 2 {
			t.Errorf("%s may carry %v: everyKind needs a case with it and one without", kind, names)
		}
	}
	slices.Sort(known)
	if declared := enum(t, kinds); !slices.Equal(declared, known) {
		t.Errorf("the contract's kinds are %v, the domain's %v", declared, known)
	}
	if len(required) != len(known) {
		t.Errorf("the contract's table describes %d kinds, want %d", len(required), len(known))
	}
	if domain.Kind("content.unknown").Known() {
		t.Error("a kind outside the contract is known")
	}
}

func TestATimeIsEncodedInUTC(t *testing.T) {
	saigon := time.FixedZone("ICT", 7*3600)
	object := encoded(t, domain.DueSoon{Title: "Đề giữa kỳ", ClosesAt: time.Date(2026, 10, 24, 21, 0, 0, 0, saigon)})
	if object["closesAt"] != "2026-10-24T14:00:00Z" {
		t.Errorf("closesAt = %v, want 2026-10-24T14:00:00Z", object["closesAt"])
	}
}

func TestParamsOutsideTheContractsBoundsAreRefused(t *testing.T) {
	params := schema(t, "NotificationParams")
	limit := func(name string) int {
		property := params.Properties[name].Value
		if property.MaxLength == nil {
			t.Fatalf("%s has no maxLength in the contract", name)
		}
		return int(*property.MaxLength)
	}
	title, name, excerpt := limit("title"), limit("studentName"), limit("excerpt")
	if limit("senderName") != name {
		t.Fatal("the contract bounds a sender's name unlike the other names")
	}
	if limit("className") != name || int(*params.Properties["classNames"].Value.Items.Value.MaxLength) != name {
		t.Fatal("the contract bounds its three name fields differently")
	}
	names := int(*params.Properties["classNames"].Value.MaxItems)
	text := func(n int) string { return strings.Repeat("ệ", n) }
	classes := func(n int) []string { return slices.Repeat([]string{"Lớp"}, n) }

	for label, c := range map[string]struct {
		params domain.Params
		ok     bool
	}{
		"a title at the limit":         {domain.Ready{Title: text(title)}, true},
		"a title over the limit":       {domain.Ready{Title: text(title + 1)}, false},
		"an empty title":               {domain.Ready{}, false},
		"a name at the limit":          {domain.Joined{StudentName: text(name), ClassName: text(name)}, true},
		"a student name over":          {domain.Joined{StudentName: text(name + 1), ClassName: "Lớp"}, false},
		"a class name over":            {domain.Joined{StudentName: "Nam", ClassName: text(name + 1)}, false},
		"an empty class name":          {domain.Joined{StudentName: "Nam"}, false},
		"zero counts":                  {domain.Submitted{Title: "Đề"}, true},
		"a negative count":             {domain.Submitted{Title: "Đề", Count: -1}, false},
		"a negative to-grade":          {domain.Submitted{Title: "Đề", ToGrade: -1}, false},
		"a negative focus count":       {domain.Flagged{StudentName: "Nam", Title: "Đề", FocusLost: -1}, false},
		"a negative not-submitted":     {domain.Closing{Title: "Đề", NotSubmitted: -1}, false},
		"the most class names":         {domain.Weekly{Count: 1, ClassNames: classes(names)}, true},
		"one class name too many":      {domain.Weekly{Count: 9, ClassNames: classes(names + 1)}, false},
		"no class name":                {domain.Weekly{Count: 1}, false},
		"an overlong name in a list":   {domain.Weekly{Count: 1, ClassNames: []string{text(name + 1)}}, false},
		"an empty name in a list":      {domain.Weekly{Count: 1, ClassNames: []string{""}}, false},
		"no opening time":              {domain.Rescheduled{Title: "Đề", ClosesAt: closes, TeacherName: "Thương"}, false},
		"no teacher":                   {domain.Reset{Title: "Đề"}, false},
		"no minutes":                   {domain.MoreTime{Title: "Đề", TeacherName: "Thương"}, false},
		"the most minutes":             {domain.MoreTime{Title: "Đề", TeacherName: "Thương", Minutes: 600}, true},
		"too many minutes":             {domain.MoreTime{Title: "Đề", TeacherName: "Thương", Minutes: 601}, false},
		"a negative mark":              {domain.MarkChanged{Title: "Đề", TeacherName: "Thương", Score: -0.25, MaxScore: 10}, false},
		"a mark over the most":         {domain.MarkChanged{Title: "Đề", TeacherName: "Thương", Score: 1_000_000, MaxScore: 10}, false},
		"a unit with no name":          {domain.Practice{Units: &domain.OpenedUnits{Count: 1}}, false},
		"a named unit but none":        {domain.Practice{Units: &domain.OpenedUnits{Name: "Unit 1"}}, false},
		"no session change":            {domain.SessionsChanged{ClassName: "Lớp", TeacherName: "Thương"}, false},
		"more changes than are listed": {domain.SessionsChanged{ClassName: "Lớp", TeacherName: "Thương", Changes: slices.Repeat(sessionChanges[2:3], 12)}, true},
		"no closing time":              {domain.Opened{Title: "Đề"}, false},
		"a share of an unknown kind":   {domain.Shared{SharerName: "Lan", ContentKind: "folder", Name: "Đề", Access: domain.ShareUse}, false},
		"a share with no access":       {domain.Shared{SharerName: "Lan", ContentKind: domain.ShareTest, Name: "Đề", Access: "own"}, false},
		"an empty share message":       {domain.Shared{SharerName: "Lan", ContentKind: domain.ShareTest, Name: "Đề", Access: domain.ShareUse, Message: new("")}, false},
		"a share message at the limit": {domain.Shared{SharerName: "Lan", ContentKind: domain.ShareTest, Name: "Đề", Access: domain.ShareUse, Message: new(text(500))}, true},
		"a share message over":         {domain.Shared{SharerName: "Lan", ContentKind: domain.ShareTest, Name: "Đề", Access: domain.ShareUse, Message: new(text(501))}, false},
		"version zero":                 {domain.PublishedByCollaborator{EditorName: "Khoa", Title: "Đề", Version: 0}, false},
		"an excerpt at the limit":      {domain.MessageNotice{SenderName: text(name), Count: 1, Excerpt: text(excerpt)}, true},
		"an excerpt over the limit":    {domain.MessageNotice{SenderName: "My", Count: 1, Excerpt: text(excerpt + 1)}, false},
		"an empty excerpt":             {domain.TeacherMessageNotice{SenderName: "Thương", Count: 1}, false},
		"a sender name over":           {domain.TeacherMessageNotice{SenderName: text(name + 1), Count: 1, Excerpt: "Chào"}, false},
		"an empty announcement class":  {domain.TeacherMessageNotice{SenderName: "Thương", Count: 1, Excerpt: "Chào", ClassName: new("")}, false},
	} {
		raw, err := domain.Encode(c.params)
		if c.ok && err != nil {
			t.Errorf("%s: refused with %v", label, err)
		}
		if !c.ok && !errors.Is(err, domain.ErrInvalidParams) {
			t.Errorf("%s: err = %v, want ErrInvalidParams; encoded %s", label, err, raw)
		}
		if !c.ok {
			continue
		}
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		if err := params.VisitJSON(object); err != nil {
			t.Errorf("%s: the domain accepts what the contract refuses: %v", label, err)
		}
	}
}

// TestASessionChangeIsWhatTheContractSays fails when the domain stores a change
// the contract's SessionChange refuses, or one that says two things at once: an
// old time on a session that was added, an edit that altered nothing.
func TestASessionChangeIsWhatTheContractSays(t *testing.T) {
	change := schema(t, "SessionChange")
	edited, cancelled, ended := sessionChanges[1], sessionChanges[0], sessionChanges[6]
	with := func(c domain.SessionChange, alter func(*domain.SessionChange)) domain.SessionChange {
		alter(&c)
		return c
	}
	for label, c := range map[string]struct {
		change domain.SessionChange
		ok     bool
	}{
		"as each kind is":             {edited, true},
		"an unknown change":           {with(cancelled, func(c *domain.SessionChange) { c.Change = "moved" }), false},
		"no start":                    {with(cancelled, func(c *domain.SessionChange) { c.StartsAt = time.Time{} }), false},
		"too short":                   {with(cancelled, func(c *domain.SessionChange) { c.DurationMinutes = 14 }), false},
		"too long":                    {with(cancelled, func(c *domain.SessionChange) { c.DurationMinutes = 481 }), false},
		"the longest room":            {with(cancelled, func(c *domain.SessionChange) { c.Room = new(strings.Repeat("ộ", 60)) }), true},
		"a room too long":             {with(cancelled, func(c *domain.SessionChange) { c.Room = new(strings.Repeat("ộ", 61)) }), false},
		"the longest note":            {with(cancelled, func(c *domain.SessionChange) { c.Note = new(strings.Repeat("ộ", 200)) }), true},
		"a note too long":             {with(cancelled, func(c *domain.SessionChange) { c.Note = new(strings.Repeat("ộ", 201)) }), false},
		"an edit with no old time":    {with(edited, func(c *domain.SessionChange) { c.PreviousStartsAt = nil }), false},
		"an edit of nothing":          {with(edited, func(c *domain.SessionChange) { c.Fields = nil }), false},
		"an edit of the same twice":   {with(edited, func(c *domain.SessionChange) { c.Fields = []string{"room", "room"} }), false},
		"an edit of an unknown field": {with(edited, func(c *domain.SessionChange) { c.Fields = []string{"teacher"} }), false},
		"an old time on a cancelled":  {with(cancelled, func(c *domain.SessionChange) { c.PreviousStartsAt = &closes }), false},
		"an old room on a cancelled":  {with(cancelled, func(c *domain.SessionChange) { c.PreviousRoom = new("Phòng 1") }), false},
		"a weekly one that never met": {with(ended, func(c *domain.SessionChange) { c.LastDate = nil }), true},
		"a last date that is no day":  {with(ended, func(c *domain.SessionChange) { c.LastDate = new("17/10/2026") }), false},
		"a last date on a cancelled":  {with(cancelled, func(c *domain.SessionChange) { c.LastDate = new("2026-10-17") }), false},
	} {
		raw, err := domain.Encode(domain.SessionsChanged{ClassName: "Lớp A", TeacherName: "Thương", Changes: []domain.SessionChange{c.change}})
		if (err == nil) != c.ok || err != nil && !errors.Is(err, domain.ErrInvalidParams) {
			t.Errorf("%s: err = %v, want accepted %v", label, err, c.ok)
		}
		if err != nil {
			continue
		}
		var object struct{ Changes []map[string]any }
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		if err := change.VisitJSON(object.Changes[0]); err != nil {
			t.Errorf("%s: the contract refuses %v: %v", label, object.Changes[0], err)
		}
	}
	many := encoded(t, domain.SessionsChanged{ClassName: "Lớp A", TeacherName: "Thương", Changes: slices.Repeat(sessionChanges[2:3], 12)})
	if listed := many["changes"].([]any); len(listed) != domain.MaxSessionChanges || many["count"] != 12.0 {
		t.Errorf("twelve changes list %d and count %v, want %d and 12", len(listed), many["count"], domain.MaxSessionChanges)
	}
	if most := schema(t, "NotificationParams").Properties["changes"].Value.MaxItems; most == nil || *most != domain.MaxSessionChanges {
		t.Errorf("the contract lists at most %v changes, the domain %d", most, domain.MaxSessionChanges)
	}
}
