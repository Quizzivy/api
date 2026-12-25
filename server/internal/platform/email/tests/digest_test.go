package email_test

import (
	"slices"
	"strings"
	"testing"

	"quizzivy/internal/platform/email"
)

// studentNotices are the notification emails a digest can list.
func studentNotices() []email.Template {
	return slices.DeleteFunc(notices(), func(tmpl email.Template) bool { return email.StaffOnly(tmpl) || tmpl == email.StudentDigest })
}

// digest lists every email a student can be sent, and stands for three more.
func digest(t *testing.T, name string) email.StudentDigestParams {
	t.Helper()
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	out := noticeFixture(t, email.StudentDigest, name).(email.StudentDigestParams)
	out.Lines, out.More = nil, 3
	for _, tmpl := range studentNotices() {
		line, err := r.Line(email.Letter{Locale: "vi", Org: "Trung tâm Ánh Dương", AppURL: studentURL, Params: noticeFixture(t, tmpl, name)})
		if err != nil {
			t.Fatalf("%s has no line: %v", tmpl, err)
		}
		out.Lines = append(out.Lines, line)
	}
	return out
}

// TestALineSaysWhatItsEmailSaysAndLinksWhereItLinks fails when a line of a
// digest differs from the sentence of the email it stands for, spans lines, or
// leads elsewhere.
func TestALineSaysWhatItsEmailSaysAndLinksWhereItLinks(t *testing.T) {
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	for _, tmpl := range studentNotices() {
		for _, locale := range email.Locales {
			l := email.Letter{Locale: locale, Org: "Ánh Dương", AppURL: studentURL, Params: noticeFixture(t, tmpl, "An")}
			line, err := r.Line(l)
			if err != nil {
				t.Fatalf("%s/%s: %v", tmpl, locale, err)
			}
			got, err := r.Render(l)
			if err != nil {
				t.Fatal(err)
			}
			if line.Text == "" || strings.ContainsAny(line.Text, "\r\n") || strings.Contains(line.Text, "{{") {
				t.Errorf("%s/%s: the line is %q", tmpl, locale, line.Text)
			}
			if tmpl != email.SessionChanged && !strings.Contains(got.Text, line.Text) {
				t.Errorf("%s/%s: the email does not say %q:\n%s", tmpl, locale, line.Text, got.Text)
			}
			if !strings.Contains(got.Text, "\n"+line.Link+"\n") {
				t.Errorf("%s/%s: the line links to %s, which the email does not", tmpl, locale, line.Link)
			}
		}
	}
}

// TestAnEmailNoDigestListsHasNoLine fails when staff mail or R5's own can be
// asked for a line it does not have without an error.
func TestAnEmailNoDigestListsHasNoLine(t *testing.T) {
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	for _, tmpl := range []email.Template{email.AttemptFlagged, email.AccountInvite, email.StudentDigest} {
		if line, err := r.Line(letterFor(t, tmpl, "vi", "An")); err == nil {
			t.Errorf("%s has the line %q", tmpl, line.Text)
		}
	}
}

func TestAMarkIsWrittenAsItsReaderWritesIt(t *testing.T) {
	for p, want := range map[email.Points][2]string{
		10: {"10", "10"}, 6.5: {"6,5", "6.5"}, 7.25: {"7,25", "7.25"}, 0: {"0", "0"}, 3.3333333: {"3,33", "3.33"}, 9.999: {"10", "10"},
	} {
		if got := [2]string{p.With(","), p.With(".")}; got != want {
			t.Errorf("%v is written %q, want %q", float64(p), got, want)
		}
	}
}
