package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"golang.org/x/oauth2"
)

type GoogleService struct {
	config *oauth2.Config
}

func NewGoogleService(cfg *serverConfig.AdminConfig) *GoogleService {
	if !cfg.GoogleEnabled() {
		return nil
	}
	return &GoogleService{config: &oauth2.Config{
		ClientID:     cfg.GoogleClientID,
		ClientSecret: cfg.GoogleSecret,
		RedirectURL:  cfg.DomainAddress() + "/api/v1/auth/google/callback",
		Scopes:       []string{"openid", "email", "profile"},
		Endpoint: oauth2.Endpoint{
			AuthURL:   "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL:  "https://oauth2.googleapis.com/token",
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}}
}

func (g *GoogleService) AuthURL(state, verifier, nonce string) string {
	return g.config.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.SetAuthURLParam("prompt", "select_account"))
}

// Account exchanges the code from Google for the account that signed in.
func (g *GoogleService) Account(ctx context.Context, code, verifier, nonce string) (models.ProviderAccount, error) {
	token, err := g.config.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return models.ProviderAccount{}, err
	}
	idToken, _ := token.Extra("id_token").(string)
	return googleAccount(idToken, g.config.ClientID, nonce, time.Now())
}

type googleClaims struct {
	Issuer        string `json:"iss"`
	Audience      string `json:"aud"`
	ExpiresAt     int64  `json:"exp"`
	Nonce         string `json:"nonce"`
	Subject       string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"` // a boolean, or "true" in some answers
	HostedDomain  string `json:"hd"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// googleAccount reads an ID token. It does not check the signature, because the
// token comes straight from Google over an encrypted connection.
func googleAccount(idToken, clientID, nonce string, now time.Time) (models.ProviderAccount, error) {
	var account models.ProviderAccount
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return account, errors.New("google sent no ID token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return account, fmt.Errorf("invalid ID token: %w", err)
	}
	var claims googleClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return account, fmt.Errorf("invalid ID token: %w", err)
	}

	switch {
	case claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com":
		return account, errors.New("ID token has the wrong issuer")
	case claims.Audience != clientID:
		return account, errors.New("ID token is for another app")
	case now.Unix() >= claims.ExpiresAt:
		return account, errors.New("ID token has expired")
	case nonce == "" || claims.Nonce != nonce:
		return account, errors.New("ID token is for another sign-in")
	case claims.Subject == "":
		return account, errors.New("ID token has no account")
	}

	account = models.ProviderAccount{
		Provider:  models.ProviderGoogle,
		ID:        claims.Subject,
		Name:      claims.Name,
		AvatarURL: claims.Picture,
	}
	if claims.EmailVerified == true || claims.EmailVerified == "true" {
		account.Email = models.NormalizeEmail(claims.Email)
		// Other addresses were verified once, and may have a new owner by now.
		account.RunsMailbox = strings.HasSuffix(account.Email, "@gmail.com") || claims.HostedDomain != ""
	}
	return account, nil
}
