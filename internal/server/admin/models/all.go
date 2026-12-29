package models

// All returns one value of every table. The server prepares them all when it
// starts, see db.Connect. A test fails if a table is missing here.
func All() []any {
	return []any{
		&AutoSignupDomain{},
		&AutoSignupSettings{},
		&CLILoginCode{},
		&Connection{},
		&CustomDomain{},
		&DeletedTeamMember{},
		&Invoice{},
		&LoginCode{},
		&Plan{},
		&ServerKey{},
		&Session{},
		&SubdomainReservation{},
		&Subscription{},
		&TeamDomain{},
		&TeamHandover{},
		&TeamInvite{},
		&TeamRemoval{},
		&TeamUser{},
		&Team{},
		&TunnelLoginCode{},
		&UsageDaily{},
		&UsageHourly{},
		&UsageTeamDaily{},
		&UserIdentity{},
		&User{},
	}
}
