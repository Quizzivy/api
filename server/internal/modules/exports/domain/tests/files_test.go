package domain_test

import (
	"slices"
	"strings"
	"testing"

	"quizzivy/internal/modules/exports/domain"
)

func TestTheCatalogueNamesEveryFileAndColumnInBothLanguages(t *testing.T) {
	seen := map[string]bool{}
	for _, file := range domain.Files(true) {
		if seen[file.Name] {
			t.Errorf("%s is listed twice", file.Name)
		}
		seen[file.Name] = true
		if !strings.HasSuffix(file.Name, ".csv") {
			t.Errorf("%s is not a CSV file", file.Name)
		}
		if strings.TrimSpace(file.VI) == "" || strings.TrimSpace(file.EN) == "" {
			t.Errorf("%s lacks a sentence in one language", file.Name)
		}
		if len(file.Columns) == 0 {
			t.Errorf("%s has no columns", file.Name)
		}
		names := map[string]bool{}
		for _, c := range file.Columns {
			if c.Name == "" || strings.TrimSpace(c.VI) == "" || strings.TrimSpace(c.EN) == "" {
				t.Errorf("%s: column %q lacks a name or a sentence in one language", file.Name, c.Name)
			}
			if names[c.Name] {
				t.Errorf("%s: column %s is listed twice", file.Name, c.Name)
			}
			names[c.Name] = true
			if c.Name != strings.ToLower(c.Name) || strings.ContainsAny(c.Name, " -") {
				t.Errorf("%s: column %q is not snake_case", file.Name, c.Name)
			}
		}
		if got := file.Header(); len(got) != len(file.Columns) || got[0] != file.Columns[0].Name {
			t.Errorf("%s: the header %v is not the columns in order", file.Name, got)
		}
	}
}

func TestNoFileHoldsASecret(t *testing.T) {
	banned := []string{"hash", "token", "secret", "session", "code", "key", "salt"}
	allowed := map[string]bool{"must_change_password": true, "password_changed_at": true, "builtin_key": true}
	for _, file := range domain.Files(true) {
		for _, c := range file.Columns {
			if allowed[c.Name] {
				continue
			}
			for _, word := range banned {
				if strings.Contains(c.Name, word) {
					t.Errorf("%s: column %s looks like a secret (%q)", file.Name, c.Name, word)
				}
			}
			if strings.Contains(c.Name, "password") {
				t.Errorf("%s: column %s looks like a credential", file.Name, c.Name)
			}
		}
	}
}

func TestAnswersAreFilesOnlyWhenAsked(t *testing.T) {
	without := domain.Files(false)
	with := domain.Files(true)
	if len(with) != len(without)+2 {
		t.Fatalf("asking for answers added %d files, want 2", len(with)-len(without))
	}
	for _, file := range without {
		if file.Name == domain.AnswersFile || file.Name == domain.LateAnswersFile {
			t.Fatalf("%s is in an export that did not ask for answers", file.Name)
		}
	}
	if late, last := with[len(with)-2], with[len(with)-1]; late.Name != domain.LateAnswersFile || last.Name != domain.AnswersFile {
		t.Fatalf("the last files are %s and %s, want %s and %s", late.Name, last.Name, domain.LateAnswersFile, domain.AnswersFile)
	}
	if again := domain.Files(false); len(again) != len(without) {
		t.Fatal("asking for answers changed the catalogue for the next export")
	}
}

func TestEveryJoiningColumnPointsAtAnotherFilesID(t *testing.T) {
	ids := map[string]bool{}
	for _, file := range domain.Files(true) {
		ids[strings.TrimSuffix(file.Name, ".csv")] = true
	}
	for _, file := range domain.Files(true) {
		for _, c := range file.Columns {
			if !strings.Contains(c.EN, ".csv)") {
				continue
			}
			target := c.EN[strings.LastIndex(c.EN, "(")+1 : len(c.EN)-1]
			if !ids[strings.TrimSuffix(target, ".csv")] {
				t.Errorf("%s.%s points at %s, which is not a file of the export", file.Name, c.Name, target)
			}
			if !strings.Contains(c.VI, "("+target+")") {
				t.Errorf("%s.%s names %s in English but not in Vietnamese: %s", file.Name, c.Name, target, c.VI)
			}
		}
	}
}

func TestTheReadmeIsVietnameseThenEnglishAndDescribesEveryColumn(t *testing.T) {
	files := domain.Files(true)
	readme := domain.Readme(files)
	split := strings.Index(readme, "\r\n==========\r\n")
	if split < 0 {
		t.Fatal("the README has no divider between its two languages")
	}
	vi, en := readme[:split], readme[split:]
	if !strings.HasPrefix(vi, "BẢN XUẤT DỮ LIỆU QUIZZIVY") {
		t.Errorf("the README does not open in Vietnamese: %.40q", vi)
	}
	if !strings.Contains(en, "QUIZZIVY DATA EXPORT") {
		t.Error("the English half has no title")
	}
	for _, file := range files {
		for half, language := range map[string]string{vi: "vi", en: "en"} {
			if !strings.Contains(half, "\r\n"+file.Name+"\r\n") {
				t.Errorf("the %s half does not name %s", language, file.Name)
			}
		}
		if !strings.Contains(vi, file.VI) || !strings.Contains(en, file.EN) {
			t.Errorf("%s: a description is missing from its half", file.Name)
		}
		for _, c := range file.Columns {
			if !strings.Contains(vi, "  "+c.Name+": "+c.VI+"\r\n") {
				t.Errorf("%s.%s: the Vietnamese half lacks its description", file.Name, c.Name)
			}
			if !strings.Contains(en, "  "+c.Name+": "+c.EN+"\r\n") {
				t.Errorf("%s.%s: the English half lacks its description", file.Name, c.Name)
			}
		}
	}
}

// TestTheReadmeSaysAColleagueThreadIsCountsAndTwoParticipants fails when
// README.txt leaves colleague threads (F2) out of messages_summary.csv's
// description in either language, or stops saying that the file holds no
// message's text, file name or attachment.
func TestTheReadmeSaysAColleagueThreadIsCountsAndTwoParticipants(t *testing.T) {
	readme := domain.Readme(domain.Files(false))
	vi, en, _ := strings.Cut(readme, "\r\n==========\r\n")
	section := func(half string) string {
		_, rest, ok := strings.Cut(half, "\r\n"+domain.MessagesFile+"\r\n")
		if !ok {
			t.Fatalf("a half of the README does not describe %s", domain.MessagesFile)
		}
		if end := strings.Index(rest, ".csv\r\n"); end >= 0 {
			rest = rest[:end]
		}
		return rest
	}
	for _, c := range []struct {
		language, text string
		want           []string
	}{
		{"vi", section(vi), []string{"giữa hai nhân viên", "colleague là tin nhắn giữa hai nhân viên",
			"không có nội dung tin nhắn, tên tệp hay tệp đính kèm", "  colleague_a_id: ", "  colleague_b_id: "}},
		{"en", section(en), []string{"between two staff members", "colleague for messages between two staff members",
			"no message's text, no file's name and no attachment", "  colleague_a_id: ", "  colleague_b_id: "}},
	} {
		for _, want := range c.want {
			if !strings.Contains(c.text, want) {
				t.Errorf("the %s description of %s lacks %q", c.language, domain.MessagesFile, want)
			}
		}
	}
}

// TestMessagesSummaryKeepsR7sColumnsInPlace fails when a column is added
// anywhere but the end of messages_summary.csv: a reader that takes the file
// by position (a spreadsheet macro, R5's consumers) would read the wrong cell.
func TestMessagesSummaryKeepsR7sColumnsInPlace(t *testing.T) {
	r7 := []string{"id", "kind", "class_id", "staff_id", "student_id", "message_count", "first_message_at", "last_message_at"}
	want := append(slices.Clone(r7), "colleague_a_id", "colleague_b_id")
	for _, file := range domain.Files(false) {
		if file.Name != domain.MessagesFile {
			continue
		}
		if got := file.Header(); !slices.Equal(got, want) {
			t.Fatalf("%s header = %v, want %v: R7's columns first and in place, F2's after them", file.Name, got, want)
		}
		return
	}
	t.Fatalf("%s is not a file of the export", domain.MessagesFile)
}

func TestTheReadmeUsesWindowsLineEndings(t *testing.T) {
	readme := domain.Readme(domain.Files(false))
	if strings.Contains(strings.ReplaceAll(readme, "\r\n", ""), "\n") {
		t.Error("a line of the README ends in a bare line feed")
	}
}

func TestTheReadmeOfAnExportWithoutAnswersDoesNotDescribeThem(t *testing.T) {
	readme := domain.Readme(domain.Files(false))
	if strings.Contains(readme, domain.AnswersFile) {
		t.Errorf("the README describes %s, which the ZIP does not hold", domain.AnswersFile)
	}
}

func TestTheStorageKeyIsPerExportAndInsideExports(t *testing.T) {
	if got := domain.StorageKey("0198f000-0000-7000-8000-000000000001"); got != "exports/0198f000-0000-7000-8000-000000000001.zip" {
		t.Fatalf("storage key = %q", got)
	}
}
