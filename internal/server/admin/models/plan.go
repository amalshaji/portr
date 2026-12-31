package models

// Plan is what a hosted team can pay for. The numbers are data, so they can
// change without a release.
type Plan struct {
	ID   string `gorm:"primaryKey" json:"id"`
	Name string `gorm:"not null" json:"name"`
	// MonthlyPrice is in paise.
	MonthlyPrice     int `gorm:"not null" json:"-"`
	MaxPeople        int `gorm:"not null" json:"max_people"`
	MaxHTTPTunnels   int `gorm:"column:max_http_tunnels;not null" json:"max_http_tunnels"`
	MaxTCPTunnels    int `gorm:"column:max_tcp_tunnels;not null" json:"max_tcp_tunnels"`
	MaxCustomDomains int `gorm:"not null" json:"max_custom_domains"`
	// MaxDataGB is the data that tunnels may carry each month.
	MaxDataGB int `gorm:"column:max_data_gb;not null" json:"max_data_gb"`
}

func (Plan) TableName() string {
	return "plan"
}
