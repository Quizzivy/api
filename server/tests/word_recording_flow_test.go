//go:build e2e

package e2e

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"testing"
)

func TestAWordsRecordingPlaysForWhoeverReadsTheList(t *testing.T) {
	w := bootWithStorage(t)
	owner, mate := w.signedIn(w.createStaff("teacher")), w.signedIn(w.createStaff("teacher"))
	listening, err := os.ReadFile("testdata/unit5-listening.mp3")
	if err != nil {
		t.Fatal(err)
	}
	uploaded := replacementSend(t, owner, http.StatusCreated, "/teacher/media", new(filePayload(t, "customs.mp3", listening)))
	list := "/teacher/word-lists/" + id(owner.must(http.StatusCreated, http.MethodPost, "/teacher/word-lists", map[string]any{"name": "Sân bay " + nonce(t)}))
	added := owner.must(http.StatusCreated, http.MethodPost, list+"/words", map[string]any{"term": "customs", "audioAssetId": id(uploaded)})
	if at(added, "audio", "originalFilename") != "customs.mp3" || at(added, "audio", "durationMs") == nil {
		t.Errorf("the word added answers the recording %v", added["audio"])
	}

	mate.must(http.StatusNotFound, http.MethodGet, list+"/words", nil)
	owner.shares("word_list", list[len("/teacher/word-lists/"):], "use", id(mate.must(http.StatusOK, http.MethodGet, "/auth/me", nil)))
	if owned, shared := owner.must(http.StatusOK, http.MethodGet, list, nil), mate.must(http.StatusOK, http.MethodGet, list, nil); owned["sharedWith"] != 1.0 || shared["sharedWith"] != 0.0 {
		t.Errorf("the owner reads %v teachers and the colleague %v, want 1 and 0", owned["sharedWith"], shared["sharedWith"])
	}
	words := mate.must(http.StatusOK, http.MethodGet, list+"/words", nil)["items"].([]any)
	response, err := http.Get(at(words[0].(map[string]any), "audio", "url").(string))
	if err != nil {
		t.Fatal(err)
	}
	played, err := io.ReadAll(response.Body)
	if closing := response.Body.Close(); err != nil || closing != nil || response.StatusCode != http.StatusOK || !bytes.Equal(played, listening) {
		t.Errorf("the colleague plays %d bytes with status %d: %v, %v", len(played), response.StatusCode, err, closing)
	}

	class := mate.class("Lớp của đồng nghiệp " + nonce(t))
	w.enrolledStudent(mate, class)
	mate.must(http.StatusOK, http.MethodPost, list+"/classes", map[string]any{"classIds": []string{class}, "newWordsPerDay": 5, "dailyReminder": false})
	students := list + "/classes/" + class + "/students"
	if all, none := mate.must(http.StatusOK, http.MethodGet, students, nil), mate.must(http.StatusOK, http.MethodGet, students+"?q=khongcoai", nil); all["total"] != 1.0 || none["total"] != 0.0 {
		t.Errorf("the class has %v students and the search finds %v, want 1 and 0", all["total"], none["total"])
	}
	if stats := mate.must(http.StatusOK, http.MethodGet, list+"/stats?classId="+class, nil); stats["hardestWord"] != nil {
		t.Errorf("a class that has not practised finds %v the hardest", stats["hardestWord"])
	}
}
