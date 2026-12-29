package models

import "time"

const (
	ProviderGitHub = "github"
	ProviderGoogle = "google"
)

// ProviderName is how people know a provider.
func ProviderName(provider string) string {
	if provider == ProviderGoogle {
		return "Google"
	}
	return "GitHub"
}

// ProviderAccount is an account at GitHub or Google that someone signed in
// with. Email is empty unless the provider says it is verified.
type ProviderAccount struct {
	Provider  string
	ID        string
	Email     string
	Name      string
	AvatarURL string
	// RunsMailbox means that the provider itself runs the mailbox, so the
	// address certainly belongs to this account today.
	RunsMailbox bool `gorm:"-"`
}

// UserIdentity connects a provider account to a user. The provider's ID says
// who signs in. Email is only a record of the address at the time.
type UserIdentity struct {
	Model
	CreatedAt      time.Time
	UserID         uint   `gorm:"not null;uniqueIndex:idx_user_identity_user,priority:1"`
	User           User   `gorm:"constraint:OnDelete:CASCADE"`
	Provider       string `gorm:"not null;uniqueIndex:idx_user_identity_user,priority:2;uniqueIndex:idx_user_identity_account,priority:1"`
	ProviderUserID string `gorm:"not null;uniqueIndex:idx_user_identity_account,priority:2"`
	Email          string `gorm:"not null;default:''"`
	Name           string `gorm:"not null;default:''"`
	AvatarURL      string `gorm:"not null;default:''"`
}

func (UserIdentity) TableName() string {
	return "user_identity"
}

func NewUserIdentity(userID uint, account ProviderAccount) *UserIdentity {
	return &UserIdentity{
		UserID:         userID,
		Provider:       account.Provider,
		ProviderUserID: account.ID,
		Email:          account.Email,
		Name:           account.Name,
		AvatarURL:      account.AvatarURL,
	}
}
