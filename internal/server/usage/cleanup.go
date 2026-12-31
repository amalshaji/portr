package usage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

const (
	keepHourly = 48 * time.Hour
	// keepDetails is how long days are kept by address and person. Random
	// addresses would otherwise fill the table.
	keepDetails = 90 * 24 * time.Hour
)

// CleanUp removes old hours and merges old days into one row per team.
func CleanUp(ctx context.Context, db *gorm.DB) error {
	now := time.Now().UTC()
	db = db.WithContext(ctx)
	if err := db.Where("hour < ?", now.Add(-keepHourly)).Delete(&models.UsageHourly{}).Error; err != nil {
		return err
	}

	columns := strings.Join(models.UsageColumns, ", ")
	sums := "SUM(" + strings.Join(models.UsageColumns, "), SUM(") + ")"
	updates := make([]string, len(models.UsageColumns))
	for i, column := range models.UsageColumns {
		updates[i] = fmt.Sprintf("%[1]s = usage_daily.%[1]s + excluded.%[1]s", column)
	}
	before := now.Add(-keepDetails).Format(time.DateOnly)
	return db.Transaction(func(tx *gorm.DB) error {
		merge := fmt.Sprintf(`INSERT INTO usage_daily (team_id, day, address, user_id, %s)
SELECT team_id, day, ?, 0, %s FROM usage_daily WHERE day < ? AND address <> ? GROUP BY team_id, day
ON CONFLICT (team_id, day, address, user_id) DO UPDATE SET %s`, columns, sums, strings.Join(updates, ", "))
		if err := tx.Exec(merge, models.UsageMerged, before, models.UsageMerged).Error; err != nil {
			return err
		}
		return tx.Where("day < ? AND address <> ?", before, models.UsageMerged).Delete(&models.UsageDaily{}).Error
	})
}
