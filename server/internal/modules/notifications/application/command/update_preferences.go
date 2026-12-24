package command

import (
	"context"

	"quizzivy/internal/modules/notifications/application/internal/support"
	"quizzivy/internal/modules/notifications/domain"
)

// UpdatePreferences stores the switches in Preferences, each at most once, and
// answers every one of UserID's as it now stands, in domain.Events' order. One
// left out keeps its value. A student's are stored with each email equal to its
// switch in the app, whatever was given (DG-82).
type UpdatePreferences struct {
	UserID      string
	Recipient   domain.Recipient
	Preferences []domain.Preference
}

type UpdatePreferencesHandler struct {
	*support.Service
}

func (s UpdatePreferencesHandler) Handle(ctx context.Context, cmd UpdatePreferences) ([]domain.Preference, error) {
	if cmd.UserID == "" {
		return nil, domain.ErrNoRecipient
	}
	given, err := domain.Switches(cmd.Preferences)
	if err != nil {
		return nil, err
	}
	stored, err := s.Repo.SavePreferences(ctx, cmd.UserID, cmd.Recipient.Keep(given))
	if err != nil {
		return nil, err
	}
	return domain.WithDefaults(stored, cmd.Recipient), nil
}
