package email

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"net/url"
	"strings"
	texttemplate "text/template"
	"time"
)

// Template names a message the app sends. It is stored in the outbox, so a
// name never changes once it has shipped.
type Template string

// The templates the app sends.
const (
	AccountInvite     Template = "account_invite"
	PasswordResetLink Template = "password_reset_link"
	SignInInvite      Template = "sign_in_invite"
	DataExportReady   Template = "data_export_ready"
	LeadReceived      Template = "lead_received"
)

// Locales are the languages every template is written in, Vietnamese first.
var Locales = []string{"vi", "en"}

// DefaultLocale is the language of a message whose recipient has chosen none.
const DefaultLocale = "vi"

// Params are one template's parameters, stored as the outbox row's params.
// Each template has its own type, and Template says which.
type Params interface {
	Template() Template
}

// AccountInviteParams invite a new account to set its first password through
// a link that carries the outbox secret.
type AccountInviteParams struct {
	FullName string `json:"fullName"`
}

// PasswordResetLinkParams send an account a link, carrying the outbox
// secret, to set a new password.
type PasswordResetLinkParams struct {
	FullName string `json:"fullName"`
}

// SignInInviteParams tell a new account to sign in with Google, when the
// organization has password sign-in off.
type SignInInviteParams struct {
	FullName string `json:"fullName"`
}

// DataExportReadyParams tell the requester of a data export that its app page
// can download it.
type DataExportReadyParams struct {
	FullName string `json:"fullName"`
	ExportID string `json:"exportId"`
}

// LeadReceivedParams tell one of the centre's lead recipients that a
// consultation request arrived, and link to it in the Admin console. They hold
// the one word of the name a notification may carry and never the full name or
// the phone number: the person agreed to a call back, not to their number
// sitting in an inbox.
type LeadReceivedParams struct {
	LeadID     string    `json:"leadId"`
	GivenName  string    `json:"givenName"`
	Interests  []string  `json:"interests"`
	CourseFor  string    `json:"courseFor"`
	CallTime   string    `json:"callTime"`
	ReceivedAt time.Time `json:"receivedAt"`
}

func (AccountInviteParams) Template() Template { return AccountInvite }

func (PasswordResetLinkParams) Template() Template { return PasswordResetLink }

func (SignInInviteParams) Template() Template { return SignInInvite }

func (DataExportReadyParams) Template() Template { return DataExportReady }

func (LeadReceivedParams) Template() Template { return LeadReceived }

type definition struct {
	secret   bool
	staff    bool
	prepared bool
	event    string
	decode   func([]byte) (Params, error)
	link     func(appURL string, p Params, secret string) string
}

func decoder[P Params]() func([]byte) (Params, error) {
	return func(raw []byte) (Params, error) {
		var p P
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		return p, nil
	}
}

func setPasswordLink(appURL string, _ Params, secret string) string {
	return appURL + "/set-password#token=" + secret
}

var definitions = withNotices(map[Template]definition{
	AccountInvite:     {secret: true, decode: decoder[AccountInviteParams](), link: setPasswordLink},
	PasswordResetLink: {secret: true, decode: decoder[PasswordResetLinkParams](), link: setPasswordLink},
	SignInInvite: {decode: decoder[SignInInviteParams](), link: func(appURL string, _ Params, _ string) string {
		return appURL + "/login"
	}},
	DataExportReady: {staff: true, decode: decoder[DataExportReadyParams](), link: func(appURL string, p Params, _ string) string {
		return appURL + "/admin/exports/" + url.PathEscape(p.(DataExportReadyParams).ExportID)
	}},
	LeadReceived: {staff: true, decode: decoder[LeadReceivedParams](), link: func(appURL string, p Params, _ string) string {
		return appURL + "/admin/leads/" + url.PathEscape(p.(LeadReceivedParams).LeadID)
	}},
})

func withNotices(defs map[Template]definition) map[Template]definition {
	for t, def := range noticeDefinitions {
		defs[t] = def
	}
	return defs
}

// Templates lists every template the app sends: R5's account, export and
// lead mail, then the notification emails.
func Templates() []Template {
	return append([]Template{AccountInvite, PasswordResetLink, SignInInvite, DataExportReady, LeadReceived}, noticeTemplates...)
}

func templateNames() []string {
	names := make([]string, 0, len(definitions))
	for t := range definitions {
		names = append(names, string(t))
	}
	return names
}

// StaffOnly reports whether t's link opens a page of the staff host whoever
// receives it. The link of any other template opens at the recipient's own
// host.
func StaffOnly(t Template) bool { return definitions[t].staff }

// NeedsSecret reports whether t's link carries the outbox secret, so that a
// message of it cannot be enqueued without one and no other message with one.
func NeedsSecret(t Template) bool { return definitions[t].secret }

// ErrUnknownTemplate is a template name the app does not send.
var ErrUnknownTemplate = errors.New("email: unknown template")

// DecodeParams reads the stored params of a t message into t's own type. A
// field t's type does not know is ignored, so a binary reads a row a newer
// release wrote with a field added to its template.
func DecodeParams(t Template, raw []byte) (Params, error) {
	def, ok := definitions[t]
	if !ok {
		return nil, ErrUnknownTemplate
	}
	return def.decode(raw)
}

// Letter is what one message is rendered from: the recipient's locale, the
// organization's short name for the header, the origin of the web host its
// link points into, the template's params and, for a template that needs one,
// the secret its link carries. Zone is the time zone a template writes a time
// in, UTC when nil. Staff says that AppURL is the staff host's, so that the
// footer of a notification email links to the teacher workspace's settings
// rather than the student's.
type Letter struct {
	Locale string
	Org    string
	AppURL string
	Params Params
	Secret string
	Zone   *time.Location
	Staff  bool
}

// Rendered is a rendered message's subject on one line, and its text and HTML
// parts.
type Rendered struct {
	Subject string
	Text    string
	HTML    string
}

// view is what a template executes over. Settings is the recipient's
// notification settings on their own host, which the footer of a notification
// email links to when one of the switches there turns it off.
type view struct {
	Org      string
	Link     string
	Settings string
	Params   Params
	Zone     *time.Location
}

type pair struct {
	text *texttemplate.Template
	html *htmltemplate.Template
}

//go:embed templates
var files embed.FS

// Renderer renders the embedded templates. Each file defines "subject",
// "text" and "html": the first two are executed as text/template and the
// last as html/template, all with missingkey=error. templates/shared holds, for
// each locale, what more than one of them says.
type Renderer struct {
	pairs map[string]pair
}

// digestible reports whether t's email can reach a student, and so be one line
// of their digest.
func digestible(t Template) bool {
	return definitions[t].prepared && !definitions[t].staff && t != StudentDigest
}

// NewRenderer parses every template in every locale and refuses a missing
// file or a file that does not define all three parts, or the "line" of an
// email a digest can list.
func NewRenderer() (*Renderer, error) {
	r := &Renderer{pairs: map[string]pair{}}
	for _, locale := range Locales {
		for _, t := range Templates() {
			p, err := parseTemplate(locale, t)
			if err != nil {
				return nil, err
			}
			r.pairs[locale+"/"+string(t)] = p
		}
	}
	return r, nil
}

func parseTemplate(locale string, t Template) (pair, error) {
	name := locale + "/" + string(t) + ".tmpl"
	src, err := files.ReadFile("templates/" + name)
	if err != nil {
		return pair{}, fmt.Errorf("email template %s: %w", name, err)
	}
	shared, err := files.ReadFile("templates/shared/" + locale + ".tmpl")
	if err != nil {
		return pair{}, fmt.Errorf("email template %s: %w", name, err)
	}
	src = append(src, shared...)
	text, err := texttemplate.New(name).Option("missingkey=error").Parse(string(src))
	if err != nil {
		return pair{}, fmt.Errorf("email template %s: %w", name, err)
	}
	html, err := htmltemplate.New(name).Option("missingkey=error").Parse(string(src))
	if err != nil {
		return pair{}, fmt.Errorf("email template %s: %w", name, err)
	}
	parts := []string{"subject", "text", "html"}
	if digestible(t) {
		parts = append(parts, "line")
	}
	for _, part := range parts {
		if text.Lookup(part) == nil {
			return pair{}, fmt.Errorf("email template %s defines no %q", name, part)
		}
	}
	return pair{text: text, html: html}, nil
}

// prepare is l's templates and what they execute over. It refuses an unknown
// locale or template, and one that needs a secret without it.
func (r *Renderer) prepare(l Letter) (pair, view, error) {
	if l.Params == nil {
		return pair{}, view{}, ErrUnknownTemplate
	}
	t := l.Params.Template()
	def, ok := definitions[t]
	p, found := r.pairs[l.Locale+"/"+string(t)]
	if !ok || !found {
		return pair{}, view{}, fmt.Errorf("email: no %s template in %q", t, l.Locale)
	}
	if def.secret && l.Secret == "" {
		return pair{}, view{}, fmt.Errorf("email: %s needs a secret", t)
	}
	zone := l.Zone
	if zone == nil {
		zone = time.UTC
	}
	appURL := strings.TrimRight(l.AppURL, "/")
	settings := appURL + studentSettingsPath
	if l.Staff {
		settings = appURL + staffSettingsPath
	}
	return p, view{Org: l.Org, Link: def.link(appURL, l.Params, l.Secret), Settings: settings, Params: l.Params, Zone: zone}, nil
}

// Line renders l as one line of a digest: what its email would say, on one
// line, and the page it would link to.
func (r *Renderer) Line(l Letter) (DigestLine, error) {
	p, v, err := r.prepare(l)
	if err != nil {
		return DigestLine{}, err
	}
	var line bytes.Buffer
	if err := p.text.ExecuteTemplate(&line, "line", v); err != nil {
		return DigestLine{}, err
	}
	out := DigestLine{Text: strings.Join(strings.Fields(line.String()), " "), Link: v.Link}
	if out.Text == "" {
		return DigestLine{}, fmt.Errorf("email: %s in %q renders an empty line", l.Params.Template(), l.Locale)
	}
	return out, nil
}

// Render renders l. It refuses an unknown locale or template, a template that
// needs a secret without one, and any part that renders empty.
func (r *Renderer) Render(l Letter) (Rendered, error) {
	p, v, err := r.prepare(l)
	if err != nil {
		return Rendered{}, err
	}
	var subject, text, html bytes.Buffer
	if err := p.text.ExecuteTemplate(&subject, "subject", v); err != nil {
		return Rendered{}, err
	}
	if err := p.text.ExecuteTemplate(&text, "text", v); err != nil {
		return Rendered{}, err
	}
	if err := p.html.ExecuteTemplate(&html, "html", v); err != nil {
		return Rendered{}, err
	}
	out := Rendered{Subject: strings.Join(strings.Fields(subject.String()), " "), Text: strings.TrimSpace(text.String()) + "\n", HTML: strings.TrimSpace(html.String()) + "\n"}
	if out.Subject == "" || strings.TrimSpace(out.Text) == "" || strings.TrimSpace(out.HTML) == "" {
		return Rendered{}, fmt.Errorf("email: %s in %q renders an empty part", l.Params.Template(), l.Locale)
	}
	return out, nil
}
