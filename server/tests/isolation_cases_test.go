//go:build e2e

package e2e

import (
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (p *party) with(kind, id string) *party {
	q := *p
	q.ids = maps.Clone(p.ids)
	q.ids[kind] = id
	return &q
}

func imageDoc(own *party) map[string]any {
	return map[string]any{"format": "semantic_v1", "blocks": []any{
		map[string]any{"type": "image", "assetId": own.id("media"), "alt": "Hình minh hoạ"},
	}}
}

func textDoc(text string) map[string]any {
	return map[string]any{"format": "semantic_v1", "blocks": []any{
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text, "marks": []any{}}}},
	}}
}

func optionDoc(own *party, slot string) map[string]any {
	if strings.Contains(slot, "/options/") {
		return imageDoc(own)
	}
	return textDoc("giáo viên")
}

func choiceInput(own *party) map[string]any {
	return map[string]any{
		"type": "single_choice", "prompt": "Từ nào là danh từ?", "points": 1, "mediaAssetId": own.id("media"),
		"options": []any{
			map[string]any{"text": "nhanh", "isCorrect": false},
			map[string]any{"text": "giáo viên", "isCorrect": true},
		},
	}
}

// withProseMedia gives a question input an image, first, in its prompt or
// explanation when slot is that image's asset, its prose otherwise matching
// its text, so the media block is the only thing the bank can refuse (D-064
// ruling 7).
func withProseMedia(input map[string]any, own *party, slot string) map[string]any {
	image := map[string]any{"type": "image", "assetId": own.id("media"), "alt": ""}
	switch {
	case strings.HasSuffix(slot, "/promptContent/blocks/-/assetId"):
		doc := textDoc(input["prompt"].(string))
		doc["blocks"] = append([]any{image}, doc["blocks"].([]any)...)
		input["promptContent"] = doc
	case strings.HasSuffix(slot, "/explanationContent/blocks/-/assetId"):
		doc := textDoc("Giải thích")
		doc["blocks"] = append([]any{image}, doc["blocks"].([]any)...)
		input["explanation"], input["explanationContent"] = "Giải thích", doc
	}
	return input
}

func groupBundle(own *party, groupID, slot string) map[string]any {
	questionID := uuid.NewString()
	group := map[string]any{
		"id": groupID, "title": "Nhóm cách ly",
		"members":    []any{map[string]any{"questionId": questionID, "optionOrder": "fixed"}},
		"stimuli":    []any{map[string]any{"id": uuid.NewString(), "title": "Bài đọc", "content": imageDoc(own), "gaps": []any{}}},
		"recordings": []any{},
	}
	if strings.HasPrefix(slot, "/bundle/group/recordings/") {
		group["stimuli"].([]any)[0].(map[string]any)["content"] = map[string]any{"format": "semantic_v1", "blocks": []any{
			map[string]any{"type": "audio", "assetId": own.id("audio"), "label": "Bài nghe"},
		}}
		group["recordings"] = []any{map[string]any{
			"id": uuid.NewString(), "assetId": own.id("audio"),
			"policy": map[string]any{"maxPlays": 2, "allowSeek": false, "showTranscriptAfterSubmit": false},
		}}
	}
	return map[string]any{"group": group, "questions": []any{map[string]any{"id": questionID, "input": withProseMedia(choiceInput(own), own, slot)}}}
}

func (x *iso) testUpdatedAt(own *party) string {
	return own.c.must(http.StatusOK, http.MethodGet, "/teacher/tests/"+own.id("test"), nil)["updatedAt"].(string)
}

func assignmentBody(own *party) map[string]any {
	now := time.Now()
	return map[string]any{
		"testVersionId":   own.id("test-version"),
		"targets":         map[string]any{"classIds": []any{own.id("class")}, "studentIds": []any{own.id("student")}},
		"window":          map[string]any{"opensAt": rfc3339(now.Add(-time.Minute)), "closesAt": rfc3339(now.Add(2 * time.Hour))},
		"durationMinutes": 30, "maxAttempts": 1,
		"review": map[string]any{"showScore": true, "showCorrectAnswers": false, "showExplanations": false},
		"integrity": map[string]any{
			"requireFullscreen": false, "blockCopyPaste": true, "maxFocusLoss": 0, "onLimitExceeded": "flag", "minAwayMs": 3000,
		},
	}
}

func reviewBody(own *party, slot string) map[string]any {
	origins := map[string]any{"type": "teacher_entered", "prompt": "teacher_entered", "options": "teacher_entered", "answer": "teacher_entered", "points": "teacher_entered"}
	question := func(id string) map[string]any {
		return map[string]any{
			"id": id, "label": "1", "type": "single_choice", "prompt": imageDoc(own),
			"options": []any{map[string]any{"id": "a", "label": "A", "content": optionDoc(own, slot)}},
			"blanks":  []any{},
			"answer":  map[string]any{"state": "known", "optionIds": []any{"a"}, "evidence": []any{}},
			"points":  "1", "origins": origins, "source": []any{},
		}
	}
	item := map[string]any{"question": question("q1")}
	if strings.Contains(slot, "/group/") {
		item = map[string]any{"group": map[string]any{
			"id": "g1", "stimulus": imageDoc(own), "gaps": []any{}, "source": []any{}, "questions": []any{question("q2")},
		}}
	}
	return map[string]any{
		"expectedRevision": 1, "title": "Ôn tập", "acknowledged": []any{},
		"sections": []any{map[string]any{"id": "s1", "title": "Phần 1", "origin": "teacher_entered", "source": []any{}, "items": []any{item}}},
	}
}

func freshGroup(_ *iso, own *party) *party {
	created := own.c.must(http.StatusCreated, http.MethodPost, "/teacher/question-groups", map[string]any{
		"bundle": map[string]any{
			"group":     map[string]any{"id": uuid.NewString(), "title": "Nhóm dùng một lần", "members": []any{}, "stimuli": []any{}, "recordings": []any{}},
			"questions": []any{},
		},
	})
	return own.with("question-group", created["bundle"].(map[string]any)["group"].(map[string]any)["id"].(string))
}

func freshTest(_ *iso, own *party) *party {
	return own.with("test", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/tests", map[string]any{"title": "Đề dùng một lần"})))
}

func freshQuestion(_ *iso, own *party) *party {
	return own.with("question", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/questions", choiceInput(own))))
}

func freshImport(_ *iso, own *party) *party {
	return own.with("import", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/imports", map[string]any{"requestId": uuid.NewString(), "title": "Nhập dùng một lần"})))
}

func freshReviewedImport(x *iso, own *party) *party {
	return own.with("reviewed-import", x.w.reviewedImport(own.c, own.userID, "dung-mot-lan-"+nonce(x.t)))
}

func freshMedia(x *iso, own *party) *party {
	upload := own.c.send(http.MethodPost, "/teacher/media", new(filePayload(x.t, "dung-mot-lan.png", tinyPNG(x.t))))
	if upload.status != http.StatusCreated {
		x.t.Fatalf("fresh media: %d %s", upload.status, upload.body)
	}
	return own.with("media", upload.json["id"].(string))
}

func freshAssignment(_ *iso, own *party) *party {
	body := assignmentBody(own)
	body["draft"] = true
	body["targets"] = map[string]any{"classIds": []any{}, "studentIds": []any{}}
	return own.with("assignment", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/assignments", body)))
}

func freshStudent(x *iso, own *party) *party {
	created := own.c.must(http.StatusCreated, http.MethodPost, "/teacher/students", map[string]any{
		"email": "dung-mot-lan-" + nonce(x.t) + "@example.com", "fullName": "Học viên dùng một lần", "classIds": []any{own.id("class")},
	})
	return own.with("student", created["user"].(map[string]any)["id"].(string))
}

func freshOverride(x *iso, own *party) *party {
	student := freshStudent(x, own).id("student")
	own.c.must(http.StatusOK, http.MethodPut, "/teacher/assignments/"+own.id("assignment")+"/student-overrides", map[string]any{
		"studentIds": []any{student}, "extraAttempts": 1, "reason": "Dùng một lần",
	})
	return own.with("override", student)
}

func freshAttempt(x *iso, own *party) *party {
	created := own.c.must(http.StatusCreated, http.MethodPost, "/teacher/students", map[string]any{
		"email": "lam-bai-" + nonce(x.t) + "@example.com", "fullName": "Học viên làm bài", "classIds": []any{own.id("class")},
	})
	user := created["user"].(map[string]any)
	learner := x.w.settledIn(user["email"].(string), created["temporaryPassword"].(string))
	session := learner.must(http.StatusOK, http.MethodPost, "/app/assignments/"+own.id("assignment")+"/attempts", nil)
	attempt := id(session["attempt"].(map[string]any))
	learner.must(http.StatusOK, http.MethodPost, "/app/attempts/"+attempt+"/submit", map[string]any{"sessionId": session["sessionId"], "reason": "manual"})
	return own.with("attempt", attempt)
}

// lateSitting is B's assignment sat by a student of their own whose time ran
// out before they handed it in, with an answer they have sent since. Doing the
// same to that answer again changes nothing, so an operation's requests share
// the one sitting.
func lateSitting(x *iso, own *party, operation string) *party {
	if made := x.late[operation]; made != nil {
		late := own.with("attempt", made.id("attempt")).with("version-question", made.id("version-question")).with("option", made.id("option"))
		late.session, late.mate = made.session, made.mate
		return late
	}
	created := x.b.c.must(http.StatusCreated, http.MethodPost, "/teacher/students", map[string]any{
		"email": "nop-tre-" + nonce(x.t) + "@example.com", "fullName": "Học viên gửi trễ", "classIds": []any{x.b.id("class")},
	})
	user := created["user"].(map[string]any)
	learner := x.w.settledIn(user["email"].(string), created["temporaryPassword"].(string))
	session := learner.must(http.StatusOK, http.MethodPost, "/app/assignments/"+x.b.id("assignment")+"/attempts", nil)
	question := session["questions"].([]any)[0].(map[string]any)
	late := own.with("attempt", id(session["attempt"].(map[string]any))).with("version-question", id(question)).
		with("option", id(question["options"].([]any)[0].(map[string]any)))
	late.session = session["sessionId"].(string)
	x.w.runOut(late.id("attempt"))
	learner.must(http.StatusOK, http.MethodPost, "/app/attempts/"+late.id("attempt")+"/late-answers", lateAnswer(late, late.id("version-question")))
	late.mate = learner
	if x.late == nil {
		x.late = map[string]*party{}
	}
	x.late[operation] = late
	return late
}

func lateSession(x *iso, own *party) *party {
	late := lateSitting(x, own, "sendLateAnswers")
	late.c = late.mate
	return late
}

func lateAttempt(x *iso, own *party) *party { return lateSitting(x, own, "acceptLateAnswers") }

func lateAnswer(own *party, question string) map[string]any {
	return map[string]any{"sessionId": own.session, "answers": map[string]any{
		question: map[string]any{"answer": map[string]any{"type": "choice", "optionIds": []any{own.id("option")}}},
	}}
}

func freshSet(_ *iso, own *party) *party {
	return own.with("question-set", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/question-sets", map[string]any{
		"name": "Bộ dùng một lần", "questionIds": []any{own.id("question")},
	})))
}

func freshWordList(_ *iso, own *party) *party {
	return own.with("word-list", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/word-lists", map[string]any{"name": "Danh sách dùng một lần"})))
}

func freshGivenList(x *iso, own *party) *party {
	own = freshWordList(x, own)
	own.c.must(http.StatusOK, http.MethodPost, "/teacher/word-lists/"+own.id("word-list")+"/classes", map[string]any{
		"classIds": []any{own.id("class")}, "newWordsPerDay": 5, "dailyReminder": false,
	})
	return own
}

func freshWord(_ *iso, own *party) *party {
	return own.with("word", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/word-lists/"+own.id("word-list")+"/words", map[string]any{
		"term": "dùng một lần " + uuid.NewString(),
	})))
}

func freshCourse(_ *iso, own *party) *party {
	return own.with("course", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/courses", map[string]any{"title": "Khoá dùng một lần"})))
}

func freshPublishedCourse(x *iso, own *party) *party {
	own = freshLesson("reading")(x, own)
	own.c.must(http.StatusOK, http.MethodPatch, "/teacher/lessons/"+own.id("lesson"), map[string]any{"body": imageDoc(own)})
	own.c.must(http.StatusOK, http.MethodPost, "/teacher/courses/"+own.id("course")+"/publish", map[string]any{"withFinishedDrafts": true})
	return own
}

func freshGivenCourse(x *iso, own *party) *party {
	own = freshPublishedCourse(x, own)
	own.c.must(http.StatusOK, http.MethodPost, "/teacher/courses/"+own.id("course")+"/classes", map[string]any{
		"classIds": []any{own.id("class")}, "startsOn": "2026-12-01", "pace": "self_paced",
	})
	return own
}

func freshUnit(x *iso, own *party) *party {
	own = freshCourse(x, own)
	return own.with("unit", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/courses/"+own.id("course")+"/units", map[string]any{
		"title": "Chương dùng một lần", "releaseRule": "open",
	})))
}

func freshLesson(kind string) func(*iso, *party) *party {
	return func(x *iso, own *party) *party {
		own = freshUnit(x, own)
		return own.with("lesson", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/units/"+own.id("unit")+"/lessons", map[string]any{
			"kind": kind, "title": "Bài dùng một lần",
		})))
	}
}

func scheduleDay(days int) string {
	zone, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		zone = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)
	}
	return time.Now().In(zone).AddDate(0, 0, days).Format("2006-01-02")
}

func oneOffSession() map[string]any {
	return map[string]any{"date": scheduleDay(3), "startTime": "08:30", "durationMinutes": 60, "repeatWeekly": false}
}

func freshOneOff(_ *iso, own *party) *party {
	return own.with("session", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/classes/"+own.id("class")+"/sessions", oneOffSession())))
}

// freshStartedOneOff and freshStartedOccurrence give the caller a session of
// yesterday, a one-off and the first occurrence of a weekly series, which
// takes attendance: the world's own sessions are ahead, and a save refuses
// those before it reads the marks.
func freshStartedOneOff(_ *iso, own *party) *party {
	return own.with("session", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/classes/"+own.id("class")+"/sessions", map[string]any{
		"date": scheduleDay(-1), "startTime": "08:00", "durationMinutes": 60, "repeatWeekly": false,
	})))
}

func freshStartedOccurrence(_ *iso, own *party) *party {
	return own.with("occurrence", id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/classes/"+own.id("class")+"/sessions", map[string]any{
		"date": scheduleDay(-1), "startTime": "08:00", "durationMinutes": 60, "repeatWeekly": true,
	})))
}

// oneMark is the minimal register a save takes: one student, present.
func oneMark() map[string]any {
	return map[string]any{"marks": []any{map[string]any{"studentId": "", "status": "present"}}}
}

func shareBody(kind string) func(*iso, *party, string) any {
	return func(*iso, *party, string) any {
		return map[string]any{"kind": kind, "resourceId": "", "granteeIds": []any{uuid.NewString()}, "access": "use", "notify": false}
	}
}

func freshShare(x *iso, own *party) *party {
	test := freshTest(x, own).id("test")
	return own.with("share", own.shareWith(own.c, test, own.mateID))
}

func freshSharedWithMe(x *iso, own *party) *party {
	test := id(own.mate.must(http.StatusCreated, http.MethodPost, "/teacher/tests", map[string]any{"title": "Đề chia sẻ dùng một lần " + nonce(x.t)}))
	return own.with("shared-with-me", own.shareWith(own.mate, test, own.userID))
}

func freshPublishedTest(_ *iso, own *party) *party {
	question := id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/questions", choiceInput(own)))
	test := own.c.must(http.StatusCreated, http.MethodPost, "/teacher/tests", map[string]any{"title": "Đề đã phát hành dùng một lần"})
	test = own.c.must(http.StatusOK, http.MethodPatch, "/teacher/tests/"+id(test), map[string]any{
		"expectedUpdatedAt": test["updatedAt"],
		"sections":          []map[string]any{{"title": "Phần 1", "questionIds": []string{question}}},
	})
	section := test["sections"].([]any)[0].(map[string]any)["id"].(string)
	version := id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/tests/"+id(test)+"/publish", nil))
	return own.with("test", id(test)).with("section", section).with("test-version", version).with("question", question)
}

// freshDraftQuestion is a question of the caller's in the draft of a test of
// theirs, both new, so an edit in the test's context (editTestQuestion) never
// changes the world's question that later cases edit.
func freshDraftQuestion(_ *iso, own *party) *party {
	question := id(own.c.must(http.StatusCreated, http.MethodPost, "/teacher/questions", choiceInput(own)))
	test := own.c.must(http.StatusCreated, http.MethodPost, "/teacher/tests", map[string]any{"title": "Đề sửa câu dùng một lần"})
	own.c.must(http.StatusOK, http.MethodPatch, "/teacher/tests/"+id(test), map[string]any{
		"expectedUpdatedAt": test["updatedAt"],
		"sections":          []map[string]any{{"title": "Phần 1", "questionIds": []string{question}}},
	})
	return own.with("test", id(test)).with("question", question)
}

func freshGroupedTest(x *iso, own *party) *party {
	published := freshPublishedTest(x, own)
	group := own.c.must(http.StatusCreated, http.MethodPost, "/teacher/question-groups", map[string]any{
		"bundle": groupBundle(published, uuid.NewString(), ""), "ownerSectionId": published.id("section"), "expectedTestUpdatedAt": x.testUpdatedAt(published),
	})
	return published.with("question-group", group["bundle"].(map[string]any)["group"].(map[string]any)["id"].(string))
}

func freshClass(x *iso, own *party) *party {
	return own.with("class", own.c.class("Lớp dùng một lần "+nonce(x.t)))
}

// freshAttachment uploads a file the caller has not sent, for a post to
// name: each post sends the one it names, so every request gets its own.
func freshAttachment(x *iso, own *party) *party {
	return own.with("attachment", uploadAttachment(x.t, own.c, "tep-"+nonce(x.t)+".pdf"))
}

func freshMembership(x *iso, own *party) *party {
	return freshStudent(x, freshClass(x, own))
}

func reason(string) map[string]any { return map[string]any{"reason": "Kiểm tra cách ly"} }

const (
	promptAsset       = "body /sections/-/items/-/question/prompt/blocks/-/assetId"
	stimulusAsset     = "body /sections/-/items/-/group/stimulus/blocks/-/assetId"
	memberPromptAsset = "body /sections/-/items/-/group/questions/-/prompt/blocks/-/assetId"
	optionAsset       = "body /sections/-/items/-/question/options/-/content/blocks/-/assetId"
	memberOptionAsset = "body /sections/-/items/-/group/questions/-/options/-/content/blocks/-/assetId"

	storedUnchecked = "a review stores asset references unchecked, whoever owns them; the commit check proves they resolve in the owner's scope"
	textOnly        = "an option holds one text paragraph, so an asset is refused whatever it names"
	notMember       = "removing someone who is not a member answers as removing a member does"
	outsideEvent    = "an event naming a question outside the attempt's paper is kept without it; the cross-reference scan proves the id is not stored"
	outsideAnswer   = "an answer to a question outside the attempt's paper is dropped; the cross-reference scan proves no row names it"
	noLateAnswer    = "a question names its own late answer on this attempt, so every other id is refused as having none, whoever it belongs to"
	ownOnly         = "marks only the caller's own notifications; any other id is skipped"

	clientMade     = "a clientId is made by the client for its own message and names no resource; a repeat answers the message it made, and another sender's clientId is another key (messages_sender_client_key)"
	inThread       = "a read pointer names a message checked against the thread, so another thread's message answers 422 as a missing one does; the DM case below proves it for another teacher's thread"
	cursorID       = "a page's cursor compares in uuidv7 order and names no resource; another thread's message bounds the page as any id does"
	teacherChecked = "a user id whose eligibility the handler checks, not an owned resource: a teacher of a class the student is in now, or one they have a thread with; the student-pair case below proves another student's thread, a teacher never had and a teacher of a class left answer 404 as a missing id"

	// F2 (T-F2.3): a messaging-peer is any student, so another teacher's
	// student is one too, and naming them opens the caller's own thread with
	// them, never the teacher's. directThreadsStayWithTheirParticipants
	// proves it (D17).
	anyStudent = "any student may be written to; the thread read is the caller's own"

	// F2 (T-F2.4): a messaging-colleague is any staff member who opens the
	// teacher workspace, so another teacher's colleague is the caller's too,
	// and naming them opens the caller's own thread with them, never another
	// pair's. colleagueThreadsStayWithTheirParticipants proves it (D17).
	anyColleague = "any colleague may be written to; the thread read is the caller's own"
	// The picker refuses a class for colleagues (400) whatever it names.
	noClassForColleagues = "audience=colleagues takes no class filter, so any classId answers 400 VALIDATION_FAILED, the caller's own included"

	notInSet = "removing a question the set does not hold answers as removing one it holds does; the snapshot proves the other teacher's question is untouched"

	reportedPerWord = "answers 200 and reports each word the list does not hold as not_in_list, another teacher's as a missing one's; the snapshot proves the other teacher's word is untouched"

	anyTeacher = "names no owned resource: any teacher the directory returns is a valid recipient, and a recipient who is not answers 201 with a skip code (NOT_A_TEACHER for a missing account), so the slot is kind none and never substituted"

	notBesideAList     = "a session names a list or a lesson, never both, so the other variant tries this one"
	reportedPerStudent = "answers 200 and reports each student it cannot reset as NOT_FOUND, another teacher's as a missing one's; the bulk reset flow test proves the rows stay untouched"
	budgetSpent        = "the third call in a minute is refused 429 (two a minute per user), so the caller's own id cannot be tried here; the bulk reset flow test resets the caller's own students beside another teacher's in one batch"
)

func isolationCases() map[string]isoCase {
	messagePost := func(_ *iso, _ *party, slot string) any {
		post := map[string]any{"clientId": uuid.NewString(), "body": "Chào em, cô gửi lịch học tuần sau."}
		if slot == "/attachmentId" {
			post["attachmentId"] = ""
		}
		return post
	}
	posted := map[string]string{"body /clientId": clientMade}
	paged := map[string]string{"query before": cursorID, "query after": cursorID}
	pointed := map[string]string{"body /lastReadMessageId": inThread}
	with := func(excuses map[string]string, slot, reason string) map[string]string {
		out := maps.Clone(excuses)
		out[slot] = reason
		return out
	}
	messageRead := func(*iso, *party, string) any {
		return map[string]any{"lastReadMessageId": uuid.NewString()}
	}
	fixed := func(v map[string]any) func(*iso, *party, string) any {
		return func(*iso, *party, string) any { return v }
	}
	session := func(v map[string]any) func(*iso, *party, string) any {
		return func(_ *iso, own *party, _ string) any {
			out := maps.Clone(v)
			out["sessionId"] = own.session
			return out
		}
	}
	seq := 0
	events := func(v map[string]any) func(*iso, *party, string) any {
		return func(_ *iso, own *party, _ string) any {
			seq++
			out := maps.Clone(v)
			out["sessionId"] = own.session
			out["events"] = []any{map[string]any{"kind": "tab_hidden", "occurredAt": rfc3339(time.Now()), "clientSeq": seq, "questionId": ""}}
			return out
		}
	}
	later := rfc3339(time.Now().Add(24 * time.Hour))
	return map[string]isoCase{
		"listQuestionGroups": {},
		"createQuestionGroup": {fresh: freshPublishedTest, as: map[string]string{"body /bundle/group/recordings/-/assetId": "audio"}, link: map[string][]string{"body /bundle/group/recordings/-/assetId": {"/bundle/group/stimuli/-/content/blocks/-/assetId"}}, body: func(x *iso, own *party, slot string) any {
			body := map[string]any{"bundle": groupBundle(own, uuid.NewString(), slot)}
			if slot == "/ownerSectionId" {
				body["ownerSectionId"] = own.id("section")
				body["expectedTestUpdatedAt"] = x.testUpdatedAt(own)
			}
			return body
		}},
		"getQuestionGroup": {},
		"updateQuestionGroup": {
			fresh: freshGroup,
			as:    map[string]string{"body /bundle/group/recordings/-/assetId": "audio"},
			body: func(_ *iso, own *party, slot string) any {
				return map[string]any{"bundle": groupBundle(own, own.id("question-group"), slot), "expectedRevision": 1}
			},
			link: map[string][]string{"path id": {"/bundle/group/id"}, "body /bundle/group/recordings/-/assetId": {"/bundle/group/stimuli/-/content/blocks/-/assetId"}},
		},
		"deleteQuestionGroup":  {query: map[string]string{"expectedRevision": "1"}, fresh: freshGroup},
		"archiveQuestionGroup": {body: fixed(map[string]any{"archived": true, "expectedRevision": 1}), fresh: freshGroup},
		"copyQuestionGroup": {fresh: freshPublishedTest, body: func(x *iso, own *party, slot string) any {
			body := map[string]any{"expectedRevision": 1}
			if slot == "/ownerSectionId" {
				body["ownerSectionId"] = own.id("section")
				body["expectedTestUpdatedAt"] = x.testUpdatedAt(own)
			}
			return body
		}},

		"listTests":  {query: map[string]string{"limit": "100"}},
		"createTest": {},
		"deleteTest": {fresh: freshTest},
		"getTest":    {},
		"updateTest": {
			fresh: freshPublishedTest,
			body: func(x *iso, own *party, slot string) any {
				section := map[string]any{"id": own.id("section"), "title": "Phần 1", "questionIds": []any{own.id("question")}}
				body := map[string]any{"expectedUpdatedAt": x.testUpdatedAt(own), "sections": []any{section}}
				if slot == "/sections/-/units/-/id" {
					body["outlineFormat"] = "group_v1"
					section["units"] = []any{map[string]any{"kind": "question", "id": own.id("question")}}
				}
				return body
			},
			link: map[string][]string{"body /sections/-/units/-/id": {"/sections/-/questionIds/-"}},
		},
		"publishTest":        {},
		"duplicateTest":      {},
		"listTestVersions":   {},
		"deleteTestVersion":  {params: map[string]string{"version": "1"}, fresh: freshPublishedTest},
		"getTestVersionDiff": {params: map[string]string{"version": "1"}, query: map[string]string{"against": "draft"}, fresh: freshPublishedTest},
		"setCurrentTestVersion": {params: map[string]string{"version": "1"}, fresh: freshPublishedTest, body: func(x *iso, own *party, _ string) any {
			return map[string]any{"expectedUpdatedAt": x.testUpdatedAt(own)}
		}},
		"createDraftFromTestVersion": {params: map[string]string{"version": "1"}, fresh: freshPublishedTest, body: func(x *iso, own *party, _ string) any {
			return map[string]any{"expectedUpdatedAt": x.testUpdatedAt(own)}
		}},
		"previewTest": {},
		"moveTestQuestion": {
			fresh: freshGroupedTest,
			body: func(x *iso, own *party, _ string) any {
				return map[string]any{
					"expectedUpdatedAt": x.testUpdatedAt(own), "questionId": own.id("question"),
					"to":                     map[string]any{"sectionId": own.id("section"), "groupId": own.id("question-group"), "index": 0},
					"expectedGroupRevisions": []any{map[string]any{"groupId": own.id("question-group"), "revision": 1}},
				}
			},
		},

		"listQuestions": {query: map[string]string{"limit": "100"}},
		"createQuestion": {body: func(_ *iso, own *party, slot string) any {
			return withProseMedia(choiceInput(own), own, slot)
		}},
		"tagQuestions": {excuse: map[string]string{"*": "tags only the questions the caller reaches"}, body: fixed(map[string]any{"questionIds": []any{""}, "tags": []any{"đã kiểm tra"}})},
		"getQuestion":  {},
		"updateQuestion": {body: func(_ *iso, own *party, slot string) any {
			body := withProseMedia(choiceInput(own), own, slot)
			body["expectedUpdatedAt"] = own.c.questionRevision(own.id("question"))
			return body
		}},
		"deleteQuestion":    {fresh: freshQuestion},
		"duplicateQuestion": {},

		"listQuestionSets":    {},
		"createQuestionSet":   {body: fixed(map[string]any{"name": "Bộ mới", "questionIds": []any{""}})},
		"getQuestionSet":      {},
		"updateQuestionSet":   {body: fixed(map[string]any{"name": "Bộ đã đổi tên"})},
		"deleteQuestionSet":   {fresh: freshSet},
		"addQuestionSetItems": {body: fixed(map[string]any{"questionIds": []any{""}})},
		"removeQuestionSetItems": {
			fresh:  freshSet,
			excuse: map[string]string{"body /questionIds/-": notInSet},
			body:   fixed(map[string]any{"questionIds": []any{""}}),
		},
		"copyQuestionSet": {body: fixed(map[string]any{"questionIds": []any{""}})},

		"listWordLists":     {},
		"createWordList":    {body: fixed(map[string]any{"name": "Danh sách mới"})},
		"importNewWordList": {format: "words"},
		"getWordList":       {},
		"updateWordList":    {body: fixed(map[string]any{"name": "Danh sách đã đổi tên"})},
		"deleteWordList":    {fresh: freshWordList},
		"copyWordList":      {},
		"importWords":       {format: "words"},
		"listWords":         {query: map[string]string{"limit": "100"}},
		"addWord": {as: map[string]string{"body /audioAssetId": "audio"}, body: func(_ *iso, own *party, _ string) any {
			return map[string]any{"term": "từ " + uuid.NewString(), "audioAssetId": own.id("audio")}
		}},
		"updateWord": {as: map[string]string{"body /audioAssetId": "audio"}, body: func(_ *iso, own *party, _ string) any {
			return map[string]any{"meaning": "nghĩa mới", "audioAssetId": own.id("audio")}
		}},
		"deleteWord": {fresh: freshWord},
		"bulkWords": {
			fresh: freshWord, as: map[string]string{"body /targetListId": "second-word-list"},
			excuse: map[string]string{"body /wordIds/-": reportedPerWord},
			body: func(_ *iso, own *party, _ string) any {
				return map[string]any{"action": "move", "wordIds": []any{own.id("word")}, "targetListId": own.id("second-word-list")}
			},
		},
		"getWordListStats":     {},
		"listWordListClasses":  {},
		"listWordListStudents": {},
		"addWordListClasses":   {body: fixed(map[string]any{"classIds": []any{""}, "newWordsPerDay": 10, "dailyReminder": true})},
		"updateWordListClass":  {body: fixed(map[string]any{"dailyReminder": false})},
		"removeWordListClass":  {fresh: freshGivenList},

		"listCourses":   {},
		"createCourse":  {body: fixed(map[string]any{"title": "Khoá mới"})},
		"getCourse":     {},
		"updateCourse":  {body: fixed(map[string]any{"title": "Khoá đã đổi tên"})},
		"deleteCourse":  {fresh: freshCourse},
		"copyCourse":    {},
		"publishCourse": {body: fixed(map[string]any{"withFinishedDrafts": false})},
		"saveCourseOutline": {body: func(_ *iso, own *party, _ string) any {
			return map[string]any{"units": []any{map[string]any{"id": own.id("unit"), "lessonIds": []any{own.id("lesson")}}}}
		}},
		"addCourseClasses":   {fresh: freshPublishedCourse, body: fixed(map[string]any{"classIds": []any{""}, "startsOn": "2026-12-01", "pace": "unit_per_week"})},
		"updateCourseClass":  {fresh: freshGivenCourse, body: fixed(map[string]any{"pace": "unit_per_week"})},
		"removeCourseClass":  {fresh: freshGivenCourse},
		"listCourseClasses":  {as: map[string]string{"path id": "given-course"}},
		"listCourseStudents": {as: map[string]string{"path id": "given-course"}},
		"getCourseProgress":  {as: map[string]string{"path id": "given-course"}},
		"previewCourse":      {},
		"addCourseUnit":      {fresh: freshCourse, body: fixed(map[string]any{"title": "Chương mới", "releaseRule": "after_previous"})},
		"updateCourseUnit":   {body: fixed(map[string]any{"title": "Chương đã đổi tên"})},
		"deleteCourseUnit":   {fresh: freshUnit},
		"addCourseLesson":    {fresh: freshUnit, body: fixed(map[string]any{"kind": "reading", "title": "Bài mới"})},
		"getCourseLesson":    {},
		"updateCourseLesson": {each: []isoCase{
			{
				fresh: freshLesson("reading"), only: []string{"path id", "body /body/blocks/-/assetId", "body /unitId"},
				body: func(_ *iso, own *party, _ string) any {
					return map[string]any{"body": imageDoc(own), "unitId": own.id("unit")}
				},
			},
			{
				fresh: freshLesson("listening"), only: []string{"body /mediaAssetId"}, as: map[string]string{"body /mediaAssetId": "audio"},
				body: fixed(map[string]any{"mediaAssetId": ""}),
			},
			{fresh: freshLesson("flashcards"), only: []string{"body /wordListId"}, body: fixed(map[string]any{"wordListId": ""})},
			{fresh: freshLesson("test"), only: []string{"body /testId"}, body: fixed(map[string]any{"testId": ""})},
		}},
		"deleteCourseLesson": {fresh: freshLesson("reading")},

		"searchTeacherDirectory": {query: map[string]string{"q": "lan"}},
		"listShares": {each: []isoCase{
			{query: map[string]string{"kind": "test"}},
			{query: map[string]string{"kind": "question_set"}, as: map[string]string{"query resourceId": "question-set"}},
		}},
		"createShares": {each: []isoCase{
			{body: shareBody("test"), excuse: map[string]string{"body /granteeIds/-": anyTeacher}},
			{body: shareBody("question_set"), excuse: map[string]string{"body /granteeIds/-": anyTeacher}, as: map[string]string{"body /resourceId": "question-set"}},
		}},
		"updateShare":        {body: fixed(map[string]any{"access": "edit"})},
		"deleteShare":        {fresh: freshShare},
		"listSharedWithMe":   {},
		"removeSharedWithMe": {as: map[string]string{"path shareId": "shared-with-me"}, fresh: freshSharedWithMe},

		"editTestQuestion": {fresh: freshDraftQuestion, body: func(_ *iso, own *party, slot string) any {
			return withProseMedia(choiceInput(own), own, slot)
		}},
		"copyTest":             {},
		"copyQuestionsForTest": {body: fixed(map[string]any{"questionIds": []any{""}})},

		"createWordImport": {},
		"listWordImports":  {},
		"getWordImport":    {},
		"pasteImportSource": {body: func(*iso, *party, string) any {
			return map[string]any{"uploadId": uuid.NewString(), "expectedRevision": 1, "text": "Question 1. Plain text"}
		}},
		"uploadImportSource":        {query: map[string]string{"role": "exam", "expectedRevision": "1"}, format: "docx"},
		"downloadImportSource":      {},
		"getWordImportCapabilities": {},
		"getWordImportLimits":       {},
		"processWordImport": {body: func(*iso, *party, string) any {
			return map[string]any{"requestId": uuid.NewString(), "expectedRevision": 1}
		}},
		"cancelWordImport":    {body: fixed(map[string]any{"expectedRevision": 1}), fresh: freshImport},
		"getWordImportReview": {as: map[string]string{"path id": "reviewed-import"}},
		"saveWordImportReview": {
			as: map[string]string{"path id": "reviewed-import"}, fresh: freshReviewedImport,
			excuse: map[string]string{
				promptAsset: storedUnchecked, stimulusAsset: storedUnchecked, memberPromptAsset: storedUnchecked,
			},
			blind: map[string]string{
				promptAsset: storedUnchecked, stimulusAsset: storedUnchecked, memberPromptAsset: storedUnchecked,
				optionAsset: textOnly, memberOptionAsset: textOnly,
			},
			body: func(_ *iso, own *party, slot string) any { return reviewBody(own, slot) },
		},
		"adoptWordImportReprocessed": {as: map[string]string{"path id": "reviewed-import"}, body: fixed(map[string]any{"expectedRevision": 1})},
		"getWordImportSource":        {query: map[string]string{"role": "exam"}},
		"commitWordImport": {body: func(*iso, *party, string) any {
			return map[string]any{"requestId": uuid.NewString(), "draftRevision": 1}
		}},

		"listMedia":    {},
		"uploadMedia":  {},
		"updateMedia":  {fresh: freshMedia, body: fixed(map[string]any{"displayName": "Tên đã đổi"})},
		"deleteMedia":  {fresh: freshMedia},
		"replaceMedia": {fresh: freshMedia, format: "png"},

		"listAssignments":        {excuse: map[string]string{"query classId": "a filter by a missing class lists nothing"}},
		"createAssignment":       {body: func(_ *iso, own *party, _ string) any { return assignmentBody(own) }},
		"deleteAssignment":       {fresh: freshAssignment},
		"getAssignment":          {},
		"updateAssignment":       {body: func(_ *iso, own *party, _ string) any { return assignmentBody(own) }},
		"listAnswersForQuestion": {},
		"reopenAssignment":       {body: fixed(map[string]any{"closesAt": later, "reason": "Kiểm tra cách ly"})},
		"getAssignmentMonitor":   {},
		"extendAssignment":       {body: fixed(map[string]any{"minutes": 10, "notify": false})},
		"duplicateAssignment":    {body: fixed(map[string]any{"classIds": []any{""}})},
		"getItemAnalysis":        {},
		"exportResultsCsv":       {},
		"listStudentOverrides":   {},
		"setStudentOverrides": {body: fixed(map[string]any{
			"studentIds": []any{""}, "extraAttempts": 1, "reason": "Kiểm tra cách ly",
		})},
		"deleteStudentOverride": {fresh: freshOverride},

		"listGradingQueue":    {},
		"listAttempts":        {},
		"getAttemptForReview": {},
		"getAttemptEvents":    {},
		"extendAttempt":       {body: fixed(map[string]any{"minutes": 10, "reason": "Kiểm tra cách ly"})},
		"resetAttempt":        {body: fixed(reason("")), fresh: freshAttempt},
		"voidAttempt":         {body: fixed(reason("")), fresh: freshAttempt},
		"setAttemptNote":      {body: fixed(map[string]any{"note": "Ghi chú cách ly"})},
		"flagAttempt":         {body: fixed(map[string]any{"flagged": true})},
		"gradeAttempt":        {body: fixed(map[string]any{"items": []any{map[string]any{"questionId": "", "points": 1}}})},
		"finishGrading":       {},
		"acceptLateAnswers": {
			fresh: lateAttempt, excuse: map[string]string{"body /questionIds/-": noLateAnswer},
			body: fixed(map[string]any{"questionIds": []any{""}}),
		},
		"getDashboard":      {},
		"getTeacherSummary": {},
		"listStudents":      {excuse: map[string]string{"query classId": "a filter by a missing class lists nothing"}},
		"createStudent": {body: func(x *iso, _ *party, _ string) any {
			return map[string]any{"email": "tao-" + nonce(x.t) + "@example.com", "fullName": "Học viên mới", "classIds": []any{""}}
		}},
		"getStudent":           {},
		"updateStudent":        {body: fixed(map[string]any{"fullName": "Tên đã sửa"})},
		"resetStudentPassword": {fresh: freshStudent},
		"resetStudentsPasswords": {
			excuse: map[string]string{"body /studentIds/-": reportedPerStudent},
			blind:  map[string]string{"body /studentIds/-": budgetSpent},
			body:   fixed(map[string]any{"studentIds": []any{""}}),
		},

		"listClasses":      {},
		"createClass":      {},
		"deleteClass":      {fresh: freshClass},
		"getClass":         {},
		"updateClass":      {body: fixed(map[string]any{"name": "Lớp đã đổi tên"})},
		"listClassMembers": {excuse: map[string]string{"path id": "a missing class lists no members"}},
		"addClassMember":   {body: fixed(map[string]any{"userId": ""})},
		"removeClassMember": {
			fresh:  freshMembership,
			excuse: map[string]string{"path userId": notMember},
			blind:  map[string]string{"path userId": notMember},
		},
		"getJoinCode":    {},
		"rotateJoinCode": {body: fixed(map[string]any{})},
		"revokeJoinCode": {},

		"listMyClasses":        {student: true},
		"joinClass":            {student: true},
		"listMyAssignments":    {student: true},
		"getMyAssignment":      {student: true},
		"startOrResumeAttempt": {student: true, body: fixed(map[string]any{"resume": ""})},
		"getAttempt":           {student: true},
		"saveAnswers": {
			student: true,
			excuse:  map[string]string{"body /events/-/questionId": outsideEvent, "body /answers/+": outsideAnswer},
			blind:   map[string]string{"body /events/-/questionId": outsideEvent, "body /answers/+": outsideAnswer},
			body:    events(map[string]any{"answers": map[string]any{"": map[string]any{"type": "choice", "optionIds": []any{}}}}),
		},
		"flushEvents": {
			student: true,
			excuse:  map[string]string{"body /events/-/questionId": outsideEvent},
			blind:   map[string]string{"body /events/-/questionId": outsideEvent},
			body:    events(map[string]any{}),
		},
		"sendLateAnswers": {
			student: true, fresh: lateSession,
			excuse: map[string]string{"body /answers/+": outsideAnswer},
			body:   func(_ *iso, own *party, _ string) any { return lateAnswer(own, "") },
		},
		"recordAudioPlay": {student: true, body: fixed(map[string]any{"questionId": ""})},
		"recordGroupAudioPlay": {student: true, body: func(_ *iso, own *party, _ string) any {
			return map[string]any{"recordingId": "", "playId": uuid.NewString(), "sessionId": own.session}
		}},
		"getFlashcards": {student: true},
		"getFlashcardSession": {each: []isoCase{
			{
				student: true, omit: []string{"lessonId"},
				excuse: map[string]string{"query lessonId": notBesideAList}, blind: map[string]string{"query lessonId": notBesideAList},
			},
			{
				student: true, omit: []string{"listId"},
				excuse: map[string]string{"query listId": notBesideAList}, blind: map[string]string{"query listId": notBesideAList},
			},
		}},
		"reviewFlashcard": {
			student: true,
			body: func(_ *iso, _ *party, slot string) any {
				body := map[string]any{"reviewId": uuid.NewString(), "wordId": "", "grade": "good"}
				if slot == "/lessonId" {
					body["lessonId"] = ""
				}
				return body
			},
		},
		"listStudentCourses": {student: true},
		"getStudentCourse":   {student: true, as: map[string]string{"path id": "given-course"}},
		"getStudentLesson":   {student: true, as: map[string]string{"path id": "open-lesson"}},
		"completeLesson":     {student: true, as: map[string]string{"path id": "open-lesson"}},

		"submitAttempt":    {student: true, body: session(map[string]any{"reason": "manual"})},
		"getAttemptResult": {student: true},
		"getMediaUrl":      {student: true},

		"generateAiQuestions": {
			as: map[string]string{"body /testId": "listening-test"},
			body: func(_ *iso, own *party, _ string) any {
				group := own.c.must(http.StatusOK, http.MethodGet, "/teacher/question-groups/"+own.id("listening-group"), nil)
				stimuli := group["bundle"].(map[string]any)["group"].(map[string]any)["stimuli"].([]any)
				return map[string]any{
					"testId": "", "stimulusId": stimuli[0].(map[string]any)["id"], "types": []any{"short_answer"},
					"count": 3, "level": "b1", "explanations": false, "language": "en",
				}
			},
		},
		"checkTestWithAi":          {body: fixed(map[string]any{"checks": []any{"key"}})},
		"makeTestVariant":          {body: fixed(map[string]any{"changes": []any{"reword"}, "difficulty": "same"})},
		"writeAiExplanation":       {body: fixed(map[string]any{"language": "en"})},
		"suggestAiDistractors":     {},
		"suggestAiGapDistractors":  {},
		"generateWords":            {},
		"suggestAiScore":           {as: map[string]string{"path attemptId": "ai-attempt", "path questionId": "ai-question"}},
		"explainAssignmentResults": {},
		"cleanUpQuestionBank":      {},
		"getAiUsage":               {},
		"requestAiCredits":         {},

		"listNotifications": {},
		"markNotificationsRead": {
			excuse: map[string]string{"body /ids/-": ownOnly},
			blind:  map[string]string{"body /ids/-": ownOnly},
			body:   fixed(map[string]any{"ids": []any{""}}),
		},
		"getMySummary":               {},
		"getNotificationPreferences": {},

		"createClassSession": {body: fixed(oneOffSession())},
		"updateClassSession": {each: []isoCase{
			{body: fixed(map[string]any{"note": "Phòng 3 tuần này"})},
			{as: map[string]string{"path sessionId": "occurrence"}, body: fixed(map[string]any{"note": "Phòng 3 tuần này"})},
		}},
		"deleteClassSession": {each: []isoCase{
			{fresh: freshOneOff},
			{as: map[string]string{"path sessionId": "occurrence"}},
		}},
		"updateSessionSeries":    {body: fixed(map[string]any{"fromDate": scheduleDay(7), "durationMinutes": 120})},
		"endSessionSeries":       {body: fixed(map[string]any{"lastDate": scheduleDay(70)})},
		"getCalendar":            {query: map[string]string{"from": scheduleDay(0), "to": scheduleDay(14)}},
		"listAttendanceSessions": {},
		"getSessionAttendance": {each: []isoCase{
			{},
			{as: map[string]string{"path sessionId": "occurrence"}},
		}},
		"saveSessionAttendance": {each: []isoCase{
			{fresh: freshStartedOneOff, body: fixed(oneMark())},
			{fresh: freshStartedOccurrence, as: map[string]string{"path sessionId": "occurrence"}, body: fixed(oneMark())},
		}},
		"getStudentWeek":   {student: true, query: map[string]string{"start": scheduleDay(3)}},
		"getGradebook":     {omit: []string{"termId"}},
		"exportGradebook":  {omit: []string{"termId"}},
		"getReports":       {},
		"getStudentGrades": {student: true},

		"listStaffThreads":          {query: map[string]string{"tab": "all"}},
		"getStaffDirectThread":      {omit: []string{"after"}, excuse: paged, exempt: map[string]string{"path studentId": anyStudent}},
		"postStaffDirectMessage":    {fresh: freshAttachment, excuse: posted, body: messagePost, exempt: map[string]string{"path studentId": anyStudent}},
		"markStaffDirectThreadRead": {excuse: pointed, body: messageRead, exempt: map[string]string{"path studentId": anyStudent}},
		"getStaffClassThread":       {omit: []string{"after"}, excuse: paged},
		"postClassAnnouncement":     {fresh: freshAttachment, excuse: posted, body: messagePost},
		"markStaffClassThreadRead":  {excuse: pointed, body: messageRead},
		"listMessageRecipients": {each: []isoCase{
			{query: map[string]string{"audience": "students"}},
			{query: map[string]string{"audience": "colleagues"}, blind: map[string]string{"query classId": noClassForColleagues}},
		}},
		"listColleagueThreads":        {},
		"getColleagueThread":          {omit: []string{"after"}, excuse: paged, exempt: map[string]string{"path colleagueId": anyColleague}},
		"postColleagueMessage":        {fresh: freshAttachment, excuse: posted, body: messagePost, exempt: map[string]string{"path colleagueId": anyColleague}},
		"markColleagueThreadRead":     {excuse: pointed, body: messageRead, exempt: map[string]string{"path colleagueId": anyColleague}},
		"listStudentThreads":          {student: true},
		"getStudentDirectThread":      {student: true, omit: []string{"after"}, excuse: with(paged, "path teacherId", teacherChecked)},
		"postStudentDirectMessage":    {student: true, excuse: with(posted, "path teacherId", teacherChecked), body: messagePost},
		"markStudentDirectThreadRead": {student: true, excuse: with(pointed, "path teacherId", teacherChecked), body: messageRead},
		"getStudentClassThread":       {student: true, omit: []string{"after"}, excuse: paged},
		"markStudentClassThreadRead":  {student: true, excuse: pointed, body: messageRead},
		"uploadMessageAttachment":     {format: "png"},
		"getStaffMessageAttachmentUrl": {each: []isoCase{
			{},
			{as: map[string]string{"path id": "colleague-attachment"}},
		}},
		"getStudentMessageAttachmentUrl": {student: true},
		"updateNotificationPreferences":  {},
		"updatePreferences":              {},
		"setAvatar":                      {format: "avatar"},
		"deleteAvatar":                   {},
	}
}
