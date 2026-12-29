package models

import "time"

const (
	// UsageMerged is the address of a row that stands for a team's whole day.
	UsageMerged = "*"
	// UsageTCP is the address of all TCP tunnels, whose ports are random.
	UsageTCP = ""
)

// UsageCounts is what tunnels carried. It never holds contents or anything
// about visitors.
type UsageCounts struct {
	// Requests counts a WebSocket once. TCP tunnels only have bytes.
	Requests int64 `gorm:"not null;default:0" json:"requests"`
	// Status2xx also holds answers that opened a WebSocket.
	Status2xx int64 `gorm:"column:status_2xx;not null;default:0" json:"status_2xx"`
	Status3xx int64 `gorm:"column:status_3xx;not null;default:0" json:"status_3xx"`
	Status4xx int64 `gorm:"column:status_4xx;not null;default:0" json:"status_4xx"`
	Status5xx int64 `gorm:"column:status_5xx;not null;default:0" json:"status_5xx"`
	// Failures are 5xx answers and requests that got no answer.
	Failures int64 `gorm:"not null;default:0" json:"failures"`
	// Bytes counts both directions, with headers.
	Bytes int64 `gorm:"not null;default:0" json:"bytes"`
	// These count requests by the time to the first byte of the answer. Each
	// one holds those that took up to its number of milliseconds and longer
	// than the one before. WebSockets are left out.
	Ms25   int64 `gorm:"column:ms_25;not null;default:0" json:"-"`
	Ms50   int64 `gorm:"column:ms_50;not null;default:0" json:"-"`
	Ms100  int64 `gorm:"column:ms_100;not null;default:0" json:"-"`
	Ms200  int64 `gorm:"column:ms_200;not null;default:0" json:"-"`
	Ms400  int64 `gorm:"column:ms_400;not null;default:0" json:"-"`
	Ms800  int64 `gorm:"column:ms_800;not null;default:0" json:"-"`
	Ms1600 int64 `gorm:"column:ms_1600;not null;default:0" json:"-"`
	Ms3200 int64 `gorm:"column:ms_3200;not null;default:0" json:"-"`
	Ms6400 int64 `gorm:"column:ms_6400;not null;default:0" json:"-"`
	MsMore int64 `gorm:"column:ms_more;not null;default:0" json:"-"`
}

// UsageColumns are the columns of UsageCounts. All of them can be added up.
var UsageColumns = []string{
	"requests", "status_2xx", "status_3xx", "status_4xx", "status_5xx", "failures", "bytes",
	"ms_25", "ms_50", "ms_100", "ms_200", "ms_400", "ms_800", "ms_1600", "ms_3200", "ms_6400", "ms_more",
}

// UsageDaily is what one person's tunnels on one address carried in a day.
type UsageDaily struct {
	TeamID uint `gorm:"primaryKey;autoIncrement:false"`
	// Day is written as 2006-01-02, in the server's reporting time zone.
	Day     string `gorm:"primaryKey"`
	Address string `gorm:"primaryKey"`
	UserID  uint   `gorm:"primaryKey;autoIncrement:false"`
	UsageCounts
}

func (UsageDaily) TableName() string {
	return "usage_daily"
}

// UsageHourly is the same for one hour, for the last two days.
type UsageHourly struct {
	TeamID  uint      `gorm:"primaryKey;autoIncrement:false"`
	Hour    time.Time `gorm:"primaryKey"`
	Address string    `gorm:"primaryKey"`
	UserID  uint      `gorm:"primaryKey;autoIncrement:false"`
	UsageCounts
}

func (UsageHourly) TableName() string {
	return "usage_hourly"
}

// UsageTeamDaily is all the data that a team's tunnels carried in a day.
type UsageTeamDaily struct {
	TeamID uint   `gorm:"primaryKey;autoIncrement:false"`
	Day    string `gorm:"primaryKey"`
	Bytes  int64  `gorm:"not null;default:0"`
}

func (UsageTeamDaily) TableName() string {
	return "usage_team_daily"
}
