// Package auth issues and checks JWTs: short-lived access tokens and
// refresh tokens that are recorded so they can be rotated and revoked.
package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalidToken = errors.New("token is invalid or expired")

type Tokens struct {
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
}

type Issuer struct {
	DB         *pgxpool.Pool
	Key        []byte
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

type claims struct {
	jwt.RegisteredClaims
	UserID    int    `json:"user_id"`
	TokenType string `json:"token_type"`
}

// Issue creates an access token and a recorded refresh token for the user.
func (is *Issuer) Issue(ctx context.Context, userID int) (Tokens, error) {
	now := time.Now()
	access, err := is.sign(userID, "access", uuid.New(), now, is.AccessTTL)
	if err != nil {
		return Tokens{}, err
	}
	jti := uuid.New()
	refresh, err := is.sign(userID, "refresh", jti, now, is.RefreshTTL)
	if err != nil {
		return Tokens{}, err
	}
	if _, err := is.DB.Exec(ctx, `INSERT INTO auth_refresh_tokens (jti, user_id, expires_at) VALUES ($1,$2,$3)`,
		jti, userID, now.Add(is.RefreshTTL)); err != nil {
		return Tokens{}, err
	}
	return Tokens{Access: access, Refresh: refresh}, nil
}

func (is *Issuer) sign(userID int, typ string, jti uuid.UUID, now time.Time, ttl time.Duration) (string, error) {
	c := claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.Itoa(userID),
			ID:        jti.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
		UserID:    userID,
		TokenType: typ,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(is.Key)
}

func (is *Issuer) parse(token, typ string) (*claims, error) {
	c := &claims{}
	_, err := jwt.ParseWithClaims(token, c, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return is.Key, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || c.TokenType != typ || c.UserID == 0 {
		return nil, ErrInvalidToken
	}
	return c, nil
}

// AccessUser returns the user ID in a valid access token.
func (is *Issuer) AccessUser(token string) (int, error) {
	c, err := is.parse(token, "access")
	if err != nil {
		return 0, err
	}
	return c.UserID, nil
}

// Rotate exchanges a valid, unrevoked refresh token for a new pair and
// revokes the old one.
func (is *Issuer) Rotate(ctx context.Context, refresh string) (Tokens, error) {
	c, err := is.parse(refresh, "refresh")
	if err != nil {
		return Tokens{}, err
	}
	jti, err := uuid.Parse(c.ID)
	if err != nil {
		return Tokens{}, ErrInvalidToken
	}
	var userID int
	err = is.DB.QueryRow(ctx, `UPDATE auth_refresh_tokens SET revoked_at = now()
		WHERE jti = $1 AND revoked_at IS NULL AND expires_at > now()
		  AND user_id IN (SELECT id FROM auth_user WHERE is_active)
		RETURNING user_id`, jti).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tokens{}, ErrInvalidToken
	}
	if err != nil {
		return Tokens{}, err
	}
	return is.Issue(ctx, userID)
}

// Revoke ends a refresh token (logout). Unknown or invalid tokens are ignored.
func (is *Issuer) Revoke(ctx context.Context, userID int, refresh string) error {
	c, err := is.parse(refresh, "refresh")
	if err != nil || c.UserID != userID {
		return ErrInvalidToken
	}
	_, err = is.DB.Exec(ctx, `UPDATE auth_refresh_tokens SET revoked_at = now() WHERE jti = $1 AND revoked_at IS NULL`, c.ID)
	return err
}
