package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/support/workos"
)

type Services struct {
	WorkOS workos.AuthKit
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{WorkOS: workos.FromEnv(env)}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
