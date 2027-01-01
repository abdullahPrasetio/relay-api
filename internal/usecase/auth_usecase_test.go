package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	domainrepo "github.com/abdullahPrasetio/relay-api/internal/domain/repository"
	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

type fakeUserRepo struct {
	mu     sync.Mutex
	byID   map[uuid.UUID]*entity.User
	byMail map[string]*entity.User
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{byID: map[uuid.UUID]*entity.User{}, byMail: map[string]*entity.User{}}
}

func (r *fakeUserRepo) FindByID(_ context.Context, id uuid.UUID) (*entity.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.byID[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return u, nil
}

func (r *fakeUserRepo) FindByEmail(_ context.Context, email string) (*entity.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.byMail[strings.ToLower(email)]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return u, nil
}

func (r *fakeUserRepo) FindAll(context.Context) ([]*entity.User, error) { return nil, nil }

func (r *fakeUserRepo) Create(_ context.Context, user *entity.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if user.ID == uuid.Nil {
		user.ID = uuid.New()
	}
	r.byID[user.ID] = user
	r.byMail[strings.ToLower(user.Email)] = user
	return nil
}

func (r *fakeUserRepo) Update(context.Context, *entity.User) error { return nil }
func (r *fakeUserRepo) Delete(context.Context, uuid.UUID) error    { return nil }
func (r *fakeUserRepo) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	_, err := r.FindByEmail(ctx, email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

type fakeSessionRepo struct {
	mu     sync.Mutex
	byID   map[uuid.UUID]*entity.Session
	legacy map[string]uuid.UUID
}

func newFakeSessionRepo() *fakeSessionRepo {
	return &fakeSessionRepo{byID: map[uuid.UUID]*entity.Session{}}
}

func (r *fakeSessionRepo) Create(_ context.Context, s *entity.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	for _, existing := range r.byID {
		if existing.RefreshHash == s.RefreshHash {
			return errors.New("duplicate refresh hash")
		}
	}
	r.byID[s.ID] = s
	return nil
}

func (r *fakeSessionRepo) FindByRefreshHash(_ context.Context, hash string) (*entity.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.byID {
		if s.RefreshHash == hash {
			return s, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *fakeSessionRepo) FindByPrevHash(_ context.Context, hash string) (*entity.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.byID {
		if s.PrevHash != nil && *s.PrevHash == hash {
			return s, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *fakeSessionRepo) FindLegacyTokenSession(_ context.Context, hash string) (uuid.UUID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.legacy[hash]
	if !ok {
		return uuid.Nil, gorm.ErrRecordNotFound
	}
	return id, nil
}

func (r *fakeSessionRepo) FindByID(_ context.Context, id uuid.UUID) (*entity.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.byID[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return s, nil
}

func (r *fakeSessionRepo) Rotate(_ context.Context, id uuid.UUID, oldHash, newHash string,
	replacementCT []byte, prevExpiresAt, expiresAt, usedAt time.Time, deviceLabel string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.byID[id]
	if !ok || s.RefreshHash != oldHash || s.RevokedAt != nil {
		return false, nil
	}
	s.RefreshHash = newHash
	s.PrevHash = &oldHash
	s.PrevExpiresAt = &prevExpiresAt
	s.ReplacementCT = append([]byte(nil), replacementCT...)
	s.ExpiresAt = expiresAt
	s.LastUsedAt = &usedAt
	if deviceLabel != "" {
		s.DeviceLabel = deviceLabel
	}
	return true, nil
}

func (r *fakeSessionRepo) RevokeByID(_ context.Context, id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.byID[id]
	if ok && s.RevokedAt == nil {
		now := time.Now().UTC()
		s.RevokedAt = &now
	}
	return nil
}

func (r *fakeSessionRepo) RevokeByUser(_ context.Context, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	for _, s := range r.byID {
		if s.UserID == userID && s.RevokedAt == nil {
			s.RevokedAt = &now
		}
	}
	return nil
}

func (r *fakeSessionRepo) ListByUser(_ context.Context, userID uuid.UUID, now time.Time) ([]*entity.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*entity.Session
	for _, s := range r.byID {
		if s.UserID == userID && s.Active(now) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *fakeSessionRepo) Touch(_ context.Context, id uuid.UUID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.byID[id]; ok {
		s.LastUsedAt = &at
	}
	return nil
}

type fakeUserUC struct {
	repo *fakeUserRepo
}

func (f *fakeUserUC) GetUser(context.Context, string) (*entity.User, error) { return nil, nil }
func (f *fakeUserUC) ListUsers(context.Context) ([]*entity.User, error)     { return nil, nil }
func (f *fakeUserUC) UpdateUser(context.Context, string, *UpdateUserRequest) (*entity.User, error) {
	return nil, nil
}
func (f *fakeUserUC) DeleteUser(context.Context, string) error { return nil }
func (f *fakeUserUC) CreateUser(ctx context.Context, req *CreateUserRequest) (*entity.User, error) {
	exists, err := f.repo.ExistsByEmail(ctx, req.Email)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrEmailConflict
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.MinCost)
	if err != nil {
		return nil, err
	}
	user := &entity.User{Name: req.Name, Email: req.Email, Password: string(hash)}
	user.ID = uuid.New()
	if err := f.repo.Create(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

// ---------------------------------------------------------------------------
// Harness
// ---------------------------------------------------------------------------

type testClock struct{ t time.Time }

func (c *testClock) Now() time.Time          { return c.t }
func (c *testClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

func newAuthHarness(t *testing.T) (*authUseCase, *fakeUserRepo, *fakeSessionRepo, *testClock, *entity.User) {
	t.Helper()

	users := newFakeUserRepo()
	sessions := newFakeSessionRepo()
	uc := NewAuthUseCase(
		users,
		&fakeUserUC{repo: users},
		sessions,
		&stubInviteRepo{},
		&auth.Config{
			Secret:   strings.Repeat("k", 32),
			Issuer:   "relay-test",
			Audience: "relay-api",
			Expiry:   15 * time.Minute,
		},
		AuthOptions{AccessTTL: 15 * time.Minute, RefreshTTL: 30 * 24 * time.Hour, GracePeriod: 120 * time.Second},
	).(*authUseCase)

	clock := &testClock{t: time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)}
	uc.now = clock.Now

	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	require.NoError(t, err)
	user := &entity.User{ID: uuid.New(), Name: "Ada", Email: "ada@example.com", Password: string(hash)}
	require.NoError(t, users.Create(context.Background(), user))

	return uc, users, sessions, clock, user
}

func login(t *testing.T, uc *authUseCase, device string) *AuthTokens {
	t.Helper()
	tokens, err := uc.Login(context.Background(), &LoginRequest{
		Email: "ada@example.com", Password: "password123", DeviceLabel: device,
	})
	require.NoError(t, err)
	require.NotEmpty(t, tokens.AccessToken)
	require.NotEmpty(t, tokens.RefreshToken)
	return tokens
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestLoginIssuesTokensAndStoresOnlyHash(t *testing.T) {
	uc, _, sessions, _, user := newAuthHarness(t)

	tokens := login(t, uc, "MacBook")

	claims, err := auth.Verify(tokens.AccessToken, uc.jwtCfg)
	require.NoError(t, err)
	assert.Equal(t, user.ID.String(), claims.Subject)
	assert.Equal(t, "access", claims.TokenType)

	require.Len(t, sessions.byID, 1)
	for _, s := range sessions.byID {
		assert.Equal(t, s.ID.String(), claims.SessionID)
		assert.NotEqual(t, tokens.RefreshToken, s.RefreshHash, "refresh token must never be stored in plaintext")
		assert.Equal(t, hashToken(tokens.RefreshToken), s.RefreshHash)
		assert.Equal(t, "MacBook", s.DeviceLabel)
		assert.Nil(t, s.RevokedAt)
	}
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	uc, _, sessions, _, _ := newAuthHarness(t)

	cases := []struct {
		name string
		req  *LoginRequest
	}{
		{"wrong password", &LoginRequest{Email: "ada@example.com", Password: "nope"}},
		{"unknown email", &LoginRequest{Email: "ghost@example.com", Password: "password123"}},
		{"empty password", &LoginRequest{Email: "ada@example.com"}},
		{"nil request", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := uc.Login(context.Background(), tc.req)
			assert.ErrorIs(t, err, ErrInvalidCredentials)
		})
	}
	assert.Empty(t, sessions.byID)
}

func TestRefreshRotationAndGraceReplay(t *testing.T) {
	uc, _, _, clock, _ := newAuthHarness(t)
	first := login(t, uc, "device")

	clock.Advance(1 * time.Second)
	rotated, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)
	assert.NotEqual(t, first.RefreshToken, rotated.RefreshToken)
	assert.NotEmpty(t, rotated.AccessToken)

	// Replaying the old token inside the grace window must return the same
	// refresh token, not a second rotation, with an access token of its own.
	clock.Advance(30 * time.Second)
	replayed, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)
	assert.Equal(t, rotated.RefreshToken, replayed.RefreshToken)
	assert.NotEqual(t, rotated.AccessToken, replayed.AccessToken)

	// The replacement token itself is still a valid current token.
	clock.Advance(1 * time.Second)
	next, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: rotated.RefreshToken})
	require.NoError(t, err)
	assert.NotEqual(t, rotated.RefreshToken, next.RefreshToken)
}

func TestGraceReplayReplacesExpiredAccessToken(t *testing.T) {
	uc, _, sessions, clock, user := newAuthHarness(t)
	first := login(t, uc, "device")

	// Rotate with a token that is already expired, as with an access TTL shorter
	// than the grace window.
	uc.jwtCfg.Expiry = -time.Minute
	rotated, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)
	_, err = auth.Verify(rotated.AccessToken, uc.jwtCfg)
	require.Error(t, err)
	uc.jwtCfg.Expiry = 15 * time.Minute

	clock.Advance(30 * time.Second)
	replayed, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)
	assert.Equal(t, rotated.RefreshToken, replayed.RefreshToken, "a replay must not rotate again")
	claims, err := auth.Verify(replayed.AccessToken, uc.jwtCfg)
	require.NoError(t, err)
	assert.Equal(t, user.ID.String(), claims.Subject)
	require.Len(t, sessions.byID, 1)
	for id := range sessions.byID {
		assert.Equal(t, id.String(), claims.SessionID, "the replacement must stay revocable")
	}
}

// Clients schedule their next refresh a full lifetime after the response
// arrives, so a replayed token that is already part-way through its life leaves
// them holding an expired one.
func TestGraceReplayIssuesFullLifetimeAccessToken(t *testing.T) {
	uc, _, _, _, _ := newAuthHarness(t)
	first := login(t, uc, "device")

	// The lost response carried a token that is still valid but nearly spent.
	uc.jwtCfg.Expiry = time.Minute
	lost, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)
	_, err = auth.Verify(lost.AccessToken, uc.jwtCfg)
	require.NoError(t, err)
	uc.jwtCfg.Expiry = 15 * time.Minute

	replayed, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)
	assert.Equal(t, lost.RefreshToken, replayed.RefreshToken, "a replay must not rotate again")
	claims, err := auth.Verify(replayed.AccessToken, uc.jwtCfg)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(15*time.Minute), claims.ExpiresAt.Time, 5*time.Second)
}

func TestDefaultGraceSurvivesALongOutage(t *testing.T) {
	harness, users, sessions, clock, _ := newAuthHarness(t)
	uc := NewAuthUseCase(users, harness.userUC, sessions, harness.invites, harness.jwtCfg, AuthOptions{}).(*authUseCase)
	uc.now = clock.Now

	first := login(t, uc, "laptop")
	rotated, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)

	// The response was lost and the laptop slept for almost ten minutes.
	clock.Advance(10*time.Minute - time.Second)
	replayed, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)
	assert.Equal(t, rotated.RefreshToken, replayed.RefreshToken)

	clock.Advance(time.Second)
	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)
}

func TestRefreshSlidesSessionExpiry(t *testing.T) {
	uc, _, _, clock, _ := newAuthHarness(t)
	tokens := login(t, uc, "device")

	// 80 days in total, far beyond one 30-day lifetime, without a new login.
	for range 4 {
		clock.Advance(20 * 24 * time.Hour)
		next, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: tokens.RefreshToken})
		require.NoError(t, err)
		tokens = next
	}
}

func TestRefreshReuseAfterGraceRevokesSession(t *testing.T) {
	uc, _, sessions, clock, _ := newAuthHarness(t)
	first := login(t, uc, "device")

	clock.Advance(1 * time.Second)
	rotated, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)

	// Outside the 120s grace window the old token is reuse: 401 + whole session
	// revoked, including the token that was current until now.
	clock.Advance(121 * time.Second)
	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)

	require.Len(t, sessions.byID, 1)
	for _, s := range sessions.byID {
		require.NotNil(t, s.RevokedAt)
	}

	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: rotated.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)
}

func TestRefreshReuseOfAnyOlderTokenRevokesSession(t *testing.T) {
	const rotations = 6
	for reused := range rotations {
		t.Run(fmt.Sprintf("generation %d", reused), func(t *testing.T) {
			uc, _, sessions, clock, _ := newAuthHarness(t)
			other := login(t, uc, "other device")
			history := []string{login(t, uc, "stolen device").RefreshToken}
			for range rotations {
				clock.Advance(15 * time.Minute)
				next, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: history[len(history)-1]})
				require.NoError(t, err)
				history = append(history, next.RefreshToken)
			}
			clock.Advance(15 * time.Minute)

			_, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: history[reused]})
			assert.ErrorIs(t, err, ErrInvalidRefresh)
			_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: history[rotations]})
			assert.ErrorIs(t, err, ErrInvalidRefresh, "the newest token must die with its family")

			_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: other.RefreshToken})
			assert.NoError(t, err, "other sessions of the user must survive")
			assert.Len(t, sessions.byID, 2)
		})
	}
}

func TestRefreshReuseOfLegacyTokenRevokesSession(t *testing.T) {
	uc, _, sessions, clock, user := newAuthHarness(t)
	now := clock.Now()
	session := &entity.Session{
		ID: uuid.New(), UserID: user.ID, RefreshHash: hashToken("legacy"),
		ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now,
	}
	require.NoError(t, sessions.Create(context.Background(), session))
	sessions.legacy = map[string]uuid.UUID{hashToken("legacy"): session.ID}

	// A session from before the upgrade keeps working...
	first, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: "legacy"})
	require.NoError(t, err)
	second, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: first.RefreshToken})
	require.NoError(t, err)

	// ...and its old token is still recognised two rotations later.
	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: "legacy"})
	assert.ErrorIs(t, err, ErrInvalidRefresh)
	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: second.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)
}

func TestForgedRefreshTokenCannotRevokeSession(t *testing.T) {
	uc, _, sessions, _, _ := newAuthHarness(t)
	tokens := login(t, uc, "device")
	sessionID, ok := refreshTokenSession(uc.refreshKey, tokens.RefreshToken)
	require.True(t, ok)
	require.Contains(t, sessions.byID, sessionID)

	// Knowing a session id (it is the device id) is not enough to end it.
	forged, err := newRefreshToken(deriveRefreshKey("another secret"), sessionID)
	require.NoError(t, err)
	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: forged})
	assert.ErrorIs(t, err, ErrInvalidRefresh)
	require.NoError(t, uc.Logout(context.Background(), forged))

	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: tokens.RefreshToken})
	assert.NoError(t, err)
}

func TestLogoutWithOlderTokenRevokesSession(t *testing.T) {
	uc, _, _, _, _ := newAuthHarness(t)
	first := login(t, uc, "device")
	current := first
	for range 3 {
		next, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: current.RefreshToken})
		require.NoError(t, err)
		current = next
	}
	require.NoError(t, uc.Logout(context.Background(), first.RefreshToken))
	_, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: current.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)
}

func TestRefreshUnknownAndEmptyTokens(t *testing.T) {
	uc, _, sessions, _, _ := newAuthHarness(t)

	for _, token := range []string{"", "not-a-real-token"} {
		_, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: token})
		assert.ErrorIs(t, err, ErrInvalidRefresh)
	}
	_, err := uc.Refresh(context.Background(), nil)
	assert.ErrorIs(t, err, ErrInvalidRefresh)
	assert.Empty(t, sessions.byID)
}

func TestRefreshExpiredSession(t *testing.T) {
	uc, _, _, clock, _ := newAuthHarness(t)
	tokens := login(t, uc, "device")

	clock.Advance(30*24*time.Hour + time.Minute)

	_, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: tokens.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)
}

func TestLogoutRevokesRefreshToken(t *testing.T) {
	uc, _, sessions, _, _ := newAuthHarness(t)
	tokens := login(t, uc, "device")

	require.NoError(t, uc.Logout(context.Background(), tokens.RefreshToken))
	for _, s := range sessions.byID {
		assert.NotNil(t, s.RevokedAt)
	}

	_, err := uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: tokens.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)

	// Logout of an unknown/empty token is idempotent.
	assert.NoError(t, uc.Logout(context.Background(), "unknown"))
	assert.NoError(t, uc.Logout(context.Background(), ""))
}

func TestListAndRevokeDevices(t *testing.T) {
	uc, _, _, _, user := newAuthHarness(t)
	phone := login(t, uc, "phone")
	laptop := login(t, uc, "laptop")

	devices, err := uc.ListDevices(context.Background(), user.ID.String())
	require.NoError(t, err)
	require.Len(t, devices, 2)
	labels := []string{devices[0].DeviceLabel, devices[1].DeviceLabel}
	assert.ElementsMatch(t, []string{"phone", "laptop"}, labels)

	var laptopID string
	for _, d := range devices {
		if d.DeviceLabel == "laptop" {
			laptopID = d.ID
		}
	}
	require.NotEmpty(t, laptopID)

	require.NoError(t, uc.RevokeDevice(context.Background(), user.ID.String(), laptopID))
	devices, err = uc.ListDevices(context.Background(), user.ID.String())
	require.NoError(t, err)
	require.Len(t, devices, 1)
	assert.Equal(t, "phone", devices[0].DeviceLabel)

	_, err = uc.Refresh(context.Background(), &RefreshRequest{RefreshToken: laptop.RefreshToken})
	assert.ErrorIs(t, err, ErrInvalidRefresh)

	// A device belonging to somebody else is reported as not found.
	other := &entity.User{ID: uuid.New(), Name: "Bob", Email: "bob@example.com"}
	require.NoError(t, uc.users.Create(context.Background(), other))
	first, err := uc.ListDevices(context.Background(), user.ID.String())
	require.NoError(t, err)
	err = uc.RevokeDevice(context.Background(), other.ID.String(), first[0].ID)
	assert.ErrorIs(t, err, ErrNotFound)

	// Phone session still works after the unrelated revoke attempt.
	require.NoError(t, uc.Logout(context.Background(), phone.RefreshToken))
}

func TestRegisterValidationAndConflict(t *testing.T) {
	uc, _, _, _, _ := newAuthHarness(t)
	uc.opts.OpenRegistration = true

	cases := []struct {
		name string
		req  *RegisterRequest
		want error
	}{
		{"nil", nil, ErrInvalidInput},
		{"missing name", &RegisterRequest{Email: "x@example.com", Password: "password123"}, ErrInvalidInput},
		{"missing email", &RegisterRequest{Name: "X", Password: "password123"}, ErrInvalidInput},
		{"short password", &RegisterRequest{Name: "X", Email: "x@example.com", Password: "short"}, ErrInvalidInput},
		{"duplicate email", &RegisterRequest{Name: "Ada", Email: "ada@example.com", Password: "password123"}, ErrEmailConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := uc.Register(context.Background(), tc.req)
			assert.ErrorIs(t, err, tc.want)
		})
	}

	user, err := uc.Register(context.Background(), &RegisterRequest{
		Name: "Grace", Email: "grace@example.com", Password: "password123",
	})
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, user.ID)
	assert.NotEqual(t, "password123", user.Password, "password must be bcrypt hashed")
}

func TestRegisterWithoutInviteFollowsMode(t *testing.T) {
	ctx := context.Background()
	req := &RegisterRequest{Name: "New", Email: "new@example.com", Password: "password123"}

	closed, users, _, _, _ := newAuthHarness(t)
	_, err := closed.Register(ctx, req)
	assert.ErrorIs(t, err, ErrInviteRequired, "the zero-value options must keep registration closed")
	_, err = users.FindByEmail(ctx, req.Email)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	open, _, _, _, _ := newAuthHarness(t)
	open.opts.OpenRegistration = true
	user, err := open.Register(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, req.Email, user.Email)
}

func TestRegisterWithBadInviteDoesNotRevealEmails(t *testing.T) {
	for _, repoErr := range []error{
		domainrepo.ErrInviteNotFound, domainrepo.ErrInviteExpired, domainrepo.ErrInviteUsed,
	} {
		uc, _, _, _, existing := newAuthHarness(t)
		uc.opts.OpenRegistration = true // a bad token is rejected in open mode too
		uc.invites = &stubInviteRepo{infoErr: repoErr}

		_, err := uc.Register(context.Background(), &RegisterRequest{
			Name: "New", Email: existing.Email, Password: "password123", InviteToken: "bad",
		})
		assert.ErrorIs(t, err, ErrInviteInvalid)
	}
}
