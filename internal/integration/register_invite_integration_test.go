//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	"github.com/abdullahPrasetio/relay-api/internal/repository/db"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

func TestRegisterWithInvite(t *testing.T) {
	h := newInviteHarness(t)
	ctx := context.Background()

	users := db.NewUserRepository(h.gdb)
	authUC := usecase.NewAuthUseCase(
		users, usecase.NewUserUseCase(users), db.NewSessionRepository(h.gdb), db.NewInviteRepository(h.gdb),
		&auth.Config{Secret: strings.Repeat("i", 32), Issuer: "relay-test", Audience: "relay-api"},
		usecase.AuthOptions{}, // invite-only
	)
	register := func(email, token string) (*entity.User, error) {
		return authUC.Register(ctx, &usecase.RegisterRequest{
			Name: "Invitee", Email: email, Password: "password123", InviteToken: token,
		})
	}
	exists := func(email string) bool {
		ok, err := users.ExistsByEmail(ctx, email)
		require.NoError(t, err)
		return ok
	}

	ws, err := h.workspaces.CreateWorkspace(ctx, h.owner, "Register Team")
	require.NoError(t, err)
	token, _, err := h.invites.CreateInvite(ctx, h.owner, ws.ID, entity.RoleEditor, time.Hour)
	require.NoError(t, err)

	_, err = register("none@example.com", "")
	require.ErrorIs(t, err, usecase.ErrInviteRequired)
	_, err = register("unknown@example.com", "deadbeef")
	require.ErrorIs(t, err, usecase.ErrInviteInvalid)

	// The account joins the workspace with the invited role and can sign in.
	user, err := register("first@example.com", token)
	require.NoError(t, err)
	members, err := h.workspaces.ListMembers(ctx, h.owner, ws.ID)
	require.NoError(t, err)
	require.Equal(t, entity.RoleEditor, memberRole(t, members, user.ID))
	_, err = authUC.Login(ctx, &usecase.LoginRequest{Email: "first@example.com", Password: "password123"})
	require.NoError(t, err)

	// Single use.
	_, err = register("second@example.com", token)
	require.ErrorIs(t, err, usecase.ErrInviteInvalid)
	require.False(t, exists("second@example.com"))

	// A taken email leaves the invite usable.
	token, _, err = h.invites.CreateInvite(ctx, h.owner, ws.ID, entity.RoleViewer, time.Hour)
	require.NoError(t, err)
	_, err = register("first@example.com", token)
	require.ErrorIs(t, err, usecase.ErrEmailConflict)

	// Racing registrations on one invite create exactly one account.
	const racers = 5
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = register(fmt.Sprintf("race%d@example.com", i), token)
		}()
	}
	wg.Wait()
	created := 0
	for i, err := range errs {
		if exists(fmt.Sprintf("race%d@example.com", i)) {
			created++
			require.NoError(t, err)
		} else {
			require.True(t, errors.Is(err, usecase.ErrInviteInvalid), "racer %d: %v", i, err)
		}
	}
	require.Equal(t, 1, created)
}
