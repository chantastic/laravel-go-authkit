package actions

import (
	"cmp"
	"context"
	"database/sql"
	"errors"

	"go.laravel.com/auth/social"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// FindOrCreateUser finds the user by their WorkOS user ID, else links the
// account with the same verified email, else creates one. It returns no user
// when the profile has no verified email to link or create an account with.
func FindOrCreateUser(ctx context.Context, profile *social.Profile) (*models.User, error) {
	linked, err := model.Query[models.User]().
		Where("provider", "=", profile.Provider).
		Where("provider_id", "=", profile.ID).
		First(ctx)
	if err == nil {
		return &linked, model.Update(ctx, &linked, db.Values{"avatar": avatarOf(profile)})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	email := profile.VerifiedEmail()
	if email == "" {
		return nil, nil
	}

	user, err := model.Query[models.User]().Where("email", "=", email).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		now := date.Now(ctx)
		user = models.User{
			Name:            cmp.Or(profile.Name, email),
			Email:           email,
			EmailVerifiedAt: &now,
			Provider:        &profile.Provider,
			ProviderID:      &profile.ID,
			Avatar:          avatarOf(profile),
		}

		return &user, model.Create(ctx, &user)
	}
	if err != nil {
		return nil, err
	}

	// Linking an address the app never verified drops the password, so whoever
	// set it can't keep using it once the address's owner signs in...
	if user.EmailVerifiedAt == nil {
		values := db.Values{"password": nil, "email_verified_at": date.Now(ctx)}
		if err := model.Update(ctx, &user, values); err != nil {
			return nil, err
		}
	}

	values := db.Values{"provider": profile.Provider, "provider_id": profile.ID, "avatar": avatarOf(profile)}

	return &user, model.Update(ctx, &user, values)
}

func avatarOf(profile *social.Profile) *string {
	if profile.Avatar == "" {
		return nil
	}

	return &profile.Avatar
}
