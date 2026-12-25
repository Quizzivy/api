//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func refusalOf(body map[string]any) (code string, details map[string]any) {
	e, _ := body["error"].(map[string]any)
	code, _ = e["code"].(string)
	details, _ = e["details"].(map[string]any)
	return code, details
}

// TestAnswersTypedOfflineReachTheTeacherWhoMayAcceptThem walks one paper whose
// time ran out while its student had no connection, from the refused save to
// the mark the teacher let count.
func TestAnswersTypedOfflineReachTheTeacherWhoMayAcceptThem(t *testing.T) {
	w := boot(t)
	email, password := w.createStaff("teacher")
	teacher := w.signedIn(email, password)
	class := teacher.class("Lớp mất mạng " + nonce(t))
	_, version := teacher.publishedVersion("Đề mất mạng " + nonce(t))
	assignment := id(teacher.assign(version, class))
	student := w.studentNamed(teacher, class, "Lê Hoàng Nam")

	session := student.must(http.StatusOK, http.MethodPost, "/app/assignments/"+assignment+"/attempts", nil)
	attempt := id(session["attempt"].(map[string]any))
	question := session["questions"].([]any)[0].(map[string]any)
	questionID := id(question)
	var correct string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM app.test_version_options WHERE test_version_question_id = $1::uuid AND is_correct`, questionID).Scan(&correct); err != nil {
		t.Fatal(err)
	}
	given := map[string]any{"type": "choice", "optionIds": []string{correct}}
	late := func(entry map[string]any) map[string]any {
		return map[string]any{"sessionId": session["sessionId"], "answers": map[string]any{questionID: entry}}
	}
	path := "/app/attempts/" + attempt + "/late-answers"

	status, body := student.call(http.MethodPost, path, late(map[string]any{"answer": given}))
	if code, details := refusalOf(body); status != http.StatusConflict || code != "DEADLINE_NOT_REACHED" || details["deadlineAt"] == nil || details["serverTime"] == nil {
		t.Errorf("sending before the time ran out answered %d %v", status, body)
	}

	w.runOut(attempt)
	status, body = student.call(http.MethodPatch, "/app/attempts/"+attempt+"/answers", map[string]any{"sessionId": session["sessionId"], "answers": map[string]any{questionID: given}})
	if code, _ := refusalOf(body); status != http.StatusConflict || code != "DEADLINE_PASSED" {
		t.Fatalf("saving after the time ran out answered %d %v", status, body)
	}
	typed := time.Now().Add(-3 * time.Minute).UTC().Truncate(time.Millisecond)
	entry := map[string]any{"answer": given, "typedAt": typed.Format(time.RFC3339Nano)}
	taken := student.must(http.StatusOK, http.MethodPost, path, late(entry))
	if ids, _ := taken["late"].([]any); len(ids) != 1 || ids[0] != questionID || taken["receivedAt"] == nil {
		t.Errorf("the student is told %v, want the question that was not counted", taken)
	}

	reviewed := teacher.must(http.StatusOK, http.MethodGet, "/teacher/attempts/"+attempt, nil)
	held, _ := reviewed["lateAnswers"].(map[string]any)
	kept, _ := held[questionID].(map[string]any)
	if kept == nil || kept["answer"] == nil || kept["receivedAt"] == nil || kept["lastHeardAt"] == nil || kept["resultReleased"] != false || kept["acceptedAt"] != nil {
		t.Fatalf("the teacher reads %v", held)
	}
	if at, err := time.Parse(time.RFC3339Nano, kept["typedAt"].(string)); err != nil || !at.Equal(typed) {
		t.Errorf("typed at %v, want the device's %v", kept["typedAt"], typed)
	}
	if _, counted := reviewed["answers"].(map[string]any)[questionID]; counted {
		t.Error("the late answer reads as one that counts")
	}

	accept := "/teacher/attempts/" + attempt + "/accept-late-answers"
	otherEmail, otherPassword := w.createStaff("teacher")
	if status, body := w.signedIn(otherEmail, otherPassword).call(http.MethodPost, accept, map[string]any{"questionIds": []string{questionID}}); status != http.StatusNotFound {
		t.Errorf("another teacher accepting answered %d %v", status, body)
	}
	if status, body := student.call(http.MethodPost, accept, map[string]any{"questionIds": []string{questionID}}); status != http.StatusForbidden {
		t.Errorf("the student accepting answered %d %v", status, body)
	}
	status, body = teacher.call(http.MethodPost, accept, map[string]any{"questionIds": []string{questionID, attempt}})
	if code, details := refusalOf(body); status != http.StatusBadRequest || code != "VALIDATION_FAILED" || details[attempt] == nil || details[questionID] != nil {
		t.Errorf("accepting a question with no late answer answered %d %v", status, body)
	}
	score := teacher.must(http.StatusOK, http.MethodPost, accept, map[string]any{"questionIds": []string{questionID}})
	if score["earned"] != score["total"] {
		t.Errorf("the score is %v, want full marks", score)
	}
	reviewed = teacher.must(http.StatusOK, http.MethodGet, "/teacher/attempts/"+attempt, nil)
	kept = reviewed["lateAnswers"].(map[string]any)[questionID].(map[string]any)
	if kept["acceptedAt"] == nil || kept["acceptedBy"] == nil || reviewed["answers"].(map[string]any)[questionID] == nil {
		t.Errorf("after accepting, the teacher reads %v", kept)
	}

	result := student.must(http.StatusOK, http.MethodGet, "/app/attempts/"+attempt+"/result", nil)
	told, _ := result["questions"].([]any)[0].(map[string]any)["lateAnswer"].(map[string]any)
	if told == nil || told["accepted"] != true || told["receivedAt"] == nil || told["typedAt"] != nil || told["resultReleased"] != nil {
		t.Errorf("the student reads %v", told)
	}
	if taken = student.must(http.StatusOK, http.MethodPost, path, late(entry)); len(taken["late"].([]any)) != 0 {
		t.Errorf("sending again after it was accepted answered %v", taken)
	}
	var wrong string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM app.test_version_options WHERE test_version_question_id = $1::uuid AND NOT is_correct LIMIT 1`, questionID).Scan(&wrong); err != nil {
		t.Fatal(err)
	}
	after := map[string]any{"answer": map[string]any{"type": "choice", "optionIds": []string{wrong}}, "typedAt": time.Now().UTC().Format(time.RFC3339Nano)}
	taken = student.must(http.StatusOK, http.MethodPost, path, late(after))
	if ids, _ := taken["notKept"].([]any); len(ids) != 1 || ids[0] != questionID || len(taken["late"].([]any)) != 0 {
		t.Errorf("an answer typed after the deadline answered %v, want its question under notKept alone", taken)
	}

	teacher.must(http.StatusOK, http.MethodPost, "/teacher/attempts/"+attempt+"/void", map[string]any{"reason": "Làm lại"})
	for who, answered := range map[string]func() (int, map[string]any){
		"the student sending": func() (int, map[string]any) { return student.call(http.MethodPost, path, late(entry)) },
		"the teacher accepting": func() (int, map[string]any) {
			return teacher.call(http.MethodPost, accept, map[string]any{"questionIds": []string{questionID}})
		},
	} {
		status, body := answered()
		if code, _ := refusalOf(body); status != http.StatusConflict || code != "ATTEMPT_VOIDED" {
			t.Errorf("%s on a voided attempt answered %d %v", who, status, body)
		}
	}
}
