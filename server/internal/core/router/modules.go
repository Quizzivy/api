package router

import (
	accesshttp "quizzivy/internal/modules/access/http"
	aihttp "quizzivy/internal/modules/ai/http"
	assignmentshttp "quizzivy/internal/modules/assignments/http"
	attemptshttp "quizzivy/internal/modules/attempts/http"
	audithttp "quizzivy/internal/modules/audit/http"
	availabilityhttp "quizzivy/internal/modules/availability/http"
	classeshttp "quizzivy/internal/modules/classes/http"
	courseshttp "quizzivy/internal/modules/courses/http"
	dashboardhttp "quizzivy/internal/modules/dashboard/http"
	exportshttp "quizzivy/internal/modules/exports/http"
	gradebookhttp "quizzivy/internal/modules/gradebook/http"
	identityhttp "quizzivy/internal/modules/identity/http"
	importshttp "quizzivy/internal/modules/imports/http"
	leadshttp "quizzivy/internal/modules/leads/http"
	mediahttp "quizzivy/internal/modules/media/http"
	messaginghttp "quizzivy/internal/modules/messaging/http"
	notificationshttp "quizzivy/internal/modules/notifications/http"
	organizationhttp "quizzivy/internal/modules/organization/http"
	questionshttp "quizzivy/internal/modules/questions/http"
	sharinghttp "quizzivy/internal/modules/sharing/http"
	testshttp "quizzivy/internal/modules/tests/http"
	timetablehttp "quizzivy/internal/modules/timetable/http"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
)

// Modules is every module's transport, as core assembled it.
type Modules struct {
	Access        accesshttp.Access
	AI            aihttp.AI
	Audit         audithttp.Audit
	Imports       importshttp.Imports
	Dashboard     dashboardhttp.Dashboard
	Classes       classeshttp.Classes
	Identity      identityhttp.Identity
	Questions     questionshttp.Questions
	Media         mediahttp.Media
	Tests         testshttp.Tests
	Assignments   assignmentshttp.Assignments
	Attempts      attemptshttp.Attempts
	Availability  availabilityhttp.Availability
	Notifications notificationshttp.Notifications
	Organization  organizationhttp.Organization
	Exports       exportshttp.Exports
	Leads         leadshttp.Leads
	Sharing       sharinghttp.Sharing
	Messaging     messaginghttp.Staff
	Timetable     timetablehttp.Timetable
	Gradebook     gradebookhttp.Gradebook
	Vocabulary    vocabularyhttp.Vocabulary
	Courses       courseshttp.Courses
	// StudentMessaging is the student side of messaging, /app/messages.
	StudentMessaging messaginghttp.Student
}
