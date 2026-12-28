package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/isoweek"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// rebuildRollups computes on the reader before opening the primary publication transaction.
func rebuildRollups(ctx context.Context, readerPool, primary *pgxpool.Pool) error {
	reader := db.New(readerPool)
	asOf := pgconv.Instant(time.Now().UTC())
	prevTs := pgconv.Instant(asOf.Time.AddDate(0, 0, -growthWindowDays))
	priorTs := pgconv.Instant(prevTs.Time.AddDate(0, 0, -growthWindowDays))
	rowsJobDailyStats, err := computeRows(ctx, "ComputeJobDailyStats",
		func() ([]db.ComputeJobDailyStatsRow, error) { return reader.ComputeJobDailyStats(ctx, asOf) },
		func(row db.ComputeJobDailyStatsRow) db.CopyJobDailyStatsParams {
			return db.CopyJobDailyStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsRoleStatsGlobal, err := computeRows(ctx, "ComputeInsightsRoleStatsGlobal",
		func() ([]db.ComputeInsightsRoleStatsGlobalRow, error) {
			return reader.ComputeInsightsRoleStatsGlobal(ctx, prevTs)
		},
		func(row db.ComputeInsightsRoleStatsGlobalRow) db.CopyInsightsRoleStatsParams {
			return db.CopyInsightsRoleStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsRoleStatsByCountry, err := computeRows(ctx, "ComputeInsightsRoleStatsByCountry",
		func() ([]db.ComputeInsightsRoleStatsByCountryRow, error) {
			return reader.ComputeInsightsRoleStatsByCountry(ctx, prevTs)
		},
		func(row db.ComputeInsightsRoleStatsByCountryRow) db.CopyInsightsRoleStatsParams {
			return db.CopyInsightsRoleStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsRoleCountryStatsGlobal, err := computeRows(ctx, "ComputeInsightsRoleCountryStatsGlobal",
		func() ([]db.ComputeInsightsRoleCountryStatsGlobalRow, error) {
			return reader.ComputeInsightsRoleCountryStatsGlobal(ctx, prevTs)
		},
		func(row db.ComputeInsightsRoleCountryStatsGlobalRow) db.CopyInsightsRoleCountryStatsParams {
			return db.CopyInsightsRoleCountryStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsRoleCountryStatsByCountry, err := computeRows(ctx, "ComputeInsightsRoleCountryStatsByCountry",
		func() ([]db.ComputeInsightsRoleCountryStatsByCountryRow, error) {
			return reader.ComputeInsightsRoleCountryStatsByCountry(ctx, prevTs)
		},
		func(row db.ComputeInsightsRoleCountryStatsByCountryRow) db.CopyInsightsRoleCountryStatsParams {
			return db.CopyInsightsRoleCountryStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsRolePulse, err := computeRows(ctx, "ComputeInsightsRolePulse",
		func() ([]db.ComputeInsightsRolePulseRow, error) {
			return reader.ComputeInsightsRolePulse(ctx, db.ComputeInsightsRolePulseParams{AsOf: asOf, PriorStart: priorTs, WindowStart: prevTs})
		},
		func(row db.ComputeInsightsRolePulseRow) db.CopyInsightsRolePulseParams {
			return db.CopyInsightsRolePulseParams{
				Category:            row.Category,
				ViewsThrough:        row.ViewsThrough,
				Views:               row.Views,
				ViewsPrev:           row.ViewsPrev,
				ExposureDays:        row.ExposureDays,
				ExposureDaysPrev:    row.ExposureDaysPrev,
				Closed:              row.Closed,
				ClosedPrev:          row.ClosedPrev,
				MedianCloseDays:     pgtype.Float4{Float32: row.MedianCloseDays, Valid: row.MedianCloseDaysValid},
				MedianCloseDaysPrev: pgtype.Float4{Float32: row.MedianCloseDaysPrev, Valid: row.MedianCloseDaysPrevValid},
				Inflow:              row.Inflow,
			}
		})
	if err != nil {
		return err
	}
	rowsInsightsRoleSkillStats, err := computeRows(ctx, "ComputeInsightsRoleSkillStats",
		func() ([]db.ComputeInsightsRoleSkillStatsRow, error) {
			return reader.ComputeInsightsRoleSkillStats(ctx, defaultMinRoleSkillSample)
		},
		func(row db.ComputeInsightsRoleSkillStatsRow) db.CopyInsightsRoleSkillStatsParams {
			return db.CopyInsightsRoleSkillStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsRoleSkillSample, err := computeRows(ctx, "ComputeInsightsRoleSkillSample",
		func() ([]db.ComputeInsightsRoleSkillSampleRow, error) {
			return reader.ComputeInsightsRoleSkillSample(ctx)
		},
		func(row db.ComputeInsightsRoleSkillSampleRow) db.CopyInsightsRoleSkillSampleParams {
			return db.CopyInsightsRoleSkillSampleParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsSkillStatsGlobal, err := computeRows(ctx, "ComputeInsightsSkillStatsGlobal",
		func() ([]db.ComputeInsightsSkillStatsGlobalRow, error) {
			return reader.ComputeInsightsSkillStatsGlobal(ctx, prevTs)
		},
		func(row db.ComputeInsightsSkillStatsGlobalRow) db.CopyInsightsSkillStatsParams {
			return db.CopyInsightsSkillStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsSkillStatsByCategory, err := computeRows(ctx, "ComputeInsightsSkillStatsByCategory",
		func() ([]db.ComputeInsightsSkillStatsByCategoryRow, error) {
			return reader.ComputeInsightsSkillStatsByCategory(ctx, prevTs)
		},
		func(row db.ComputeInsightsSkillStatsByCategoryRow) db.CopyInsightsSkillStatsParams {
			return db.CopyInsightsSkillStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsSkillStatsByCountry, err := computeRows(ctx, "ComputeInsightsSkillStatsByCountry",
		func() ([]db.ComputeInsightsSkillStatsByCountryRow, error) {
			return reader.ComputeInsightsSkillStatsByCountry(ctx, prevTs)
		},
		func(row db.ComputeInsightsSkillStatsByCountryRow) db.CopyInsightsSkillStatsParams {
			return db.CopyInsightsSkillStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsSalaryStatsGlobal, err := computeRows(ctx, "ComputeInsightsSalaryStatsGlobal",
		func() ([]db.ComputeInsightsSalaryStatsGlobalRow, error) {
			return reader.ComputeInsightsSalaryStatsGlobal(ctx, minSalarySample)
		},
		func(row db.ComputeInsightsSalaryStatsGlobalRow) db.CopyInsightsSalaryStatsParams {
			return db.CopyInsightsSalaryStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsSalaryStatsByCountry, err := computeRows(ctx, "ComputeInsightsSalaryStatsByCountry",
		func() ([]db.ComputeInsightsSalaryStatsByCountryRow, error) {
			return reader.ComputeInsightsSalaryStatsByCountry(ctx, minSalarySample)
		},
		func(row db.ComputeInsightsSalaryStatsByCountryRow) db.CopyInsightsSalaryStatsParams {
			return db.CopyInsightsSalaryStatsParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsSalaryMonthly, err := computeRows(ctx, "ComputeInsightsSalaryMonthly",
		func() ([]db.ComputeInsightsSalaryMonthlyRow, error) {
			return reader.ComputeInsightsSalaryMonthly(ctx, db.ComputeInsightsSalaryMonthlyParams{AsOf: asOf, MinSample: minSalaryMonthSample})
		},
		func(row db.ComputeInsightsSalaryMonthlyRow) db.CopyInsightsSalaryMonthlyParams {
			return db.CopyInsightsSalaryMonthlyParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsSalaryMonthlyByCountry, err := computeRows(ctx, "ComputeInsightsSalaryMonthlyByCountry",
		func() ([]db.ComputeInsightsSalaryMonthlyByCountryRow, error) {
			return reader.ComputeInsightsSalaryMonthlyByCountry(ctx, db.ComputeInsightsSalaryMonthlyByCountryParams{AsOf: asOf, MinSample: minSalaryMonthSample})
		},
		func(row db.ComputeInsightsSalaryMonthlyByCountryRow) db.CopyInsightsSalaryMonthlyParams {
			return db.CopyInsightsSalaryMonthlyParams(row)
		})
	if err != nil {
		return err
	}
	rowsInsightsVelocityDaily, err := computeRows(ctx, "ComputeInsightsVelocityDaily",
		func() ([]db.ComputeInsightsVelocityDailyRow, error) { return reader.ComputeInsightsVelocityDaily(ctx) },
		func(row db.ComputeInsightsVelocityDailyRow) db.CopyInsightsVelocityDailyParams {
			return db.CopyInsightsVelocityDailyParams(row)
		})
	if err != nil {
		return err
	}
	tx, err := primary.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	writer := db.New(tx)
	if err := writer.DeleteAllJobDailyStats(ctx); err != nil {
		return fmt.Errorf("DeleteAllJobDailyStats: %w", err)
	}
	if _, err := writer.CopyJobDailyStats(ctx, rowsJobDailyStats); err != nil {
		return fmt.Errorf("CopyJobDailyStats: %w", err)
	}
	if err := writer.DeleteAllInsightsRoleStats(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsRoleStats: %w", err)
	}
	if _, err := writer.CopyInsightsRoleStats(ctx, rowsInsightsRoleStatsGlobal); err != nil {
		return fmt.Errorf("CopyInsightsRoleStats: %w", err)
	}
	if _, err := writer.CopyInsightsRoleStats(ctx, rowsInsightsRoleStatsByCountry); err != nil {
		return fmt.Errorf("CopyInsightsRoleStats: %w", err)
	}
	if err := writer.DeleteAllInsightsRoleCountryStats(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsRoleCountryStats: %w", err)
	}
	if _, err := writer.CopyInsightsRoleCountryStats(ctx, rowsInsightsRoleCountryStatsGlobal); err != nil {
		return fmt.Errorf("CopyInsightsRoleCountryStats: %w", err)
	}
	if _, err := writer.CopyInsightsRoleCountryStats(ctx, rowsInsightsRoleCountryStatsByCountry); err != nil {
		return fmt.Errorf("CopyInsightsRoleCountryStats: %w", err)
	}
	if err := writer.DeleteAllInsightsRolePulse(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsRolePulse: %w", err)
	}
	if _, err := writer.CopyInsightsRolePulse(ctx, rowsInsightsRolePulse); err != nil {
		return fmt.Errorf("CopyInsightsRolePulse: %w", err)
	}
	if err := writer.DeleteAllInsightsRoleSkillStats(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsRoleSkillStats: %w", err)
	}
	if _, err := writer.CopyInsightsRoleSkillStats(ctx, rowsInsightsRoleSkillStats); err != nil {
		return fmt.Errorf("CopyInsightsRoleSkillStats: %w", err)
	}
	if err := writer.DeleteAllInsightsRoleSkillSample(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsRoleSkillSample: %w", err)
	}
	if _, err := writer.CopyInsightsRoleSkillSample(ctx, rowsInsightsRoleSkillSample); err != nil {
		return fmt.Errorf("CopyInsightsRoleSkillSample: %w", err)
	}
	if err := writer.DeleteAllInsightsSkillStats(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsSkillStats: %w", err)
	}
	if _, err := writer.CopyInsightsSkillStats(ctx, rowsInsightsSkillStatsGlobal); err != nil {
		return fmt.Errorf("CopyInsightsSkillStats: %w", err)
	}
	if _, err := writer.CopyInsightsSkillStats(ctx, rowsInsightsSkillStatsByCategory); err != nil {
		return fmt.Errorf("CopyInsightsSkillStats: %w", err)
	}
	if _, err := writer.CopyInsightsSkillStats(ctx, rowsInsightsSkillStatsByCountry); err != nil {
		return fmt.Errorf("CopyInsightsSkillStats: %w", err)
	}
	if err := writer.DeleteAllInsightsSalaryStats(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsSalaryStats: %w", err)
	}
	if _, err := writer.CopyInsightsSalaryStats(ctx, rowsInsightsSalaryStatsGlobal); err != nil {
		return fmt.Errorf("CopyInsightsSalaryStats: %w", err)
	}
	if _, err := writer.CopyInsightsSalaryStats(ctx, rowsInsightsSalaryStatsByCountry); err != nil {
		return fmt.Errorf("CopyInsightsSalaryStats: %w", err)
	}
	if err := writer.DeleteAllInsightsSalaryMonthly(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsSalaryMonthly: %w", err)
	}
	if _, err := writer.CopyInsightsSalaryMonthly(ctx, rowsInsightsSalaryMonthly); err != nil {
		return fmt.Errorf("CopyInsightsSalaryMonthly: %w", err)
	}
	if _, err := writer.CopyInsightsSalaryMonthly(ctx, rowsInsightsSalaryMonthlyByCountry); err != nil {
		return fmt.Errorf("CopyInsightsSalaryMonthly: %w", err)
	}
	if err := writer.DeleteAllInsightsVelocityDaily(ctx); err != nil {
		return fmt.Errorf("DeleteAllInsightsVelocityDaily: %w", err)
	}
	if _, err := writer.CopyInsightsVelocityDaily(ctx, rowsInsightsVelocityDaily); err != nil {
		return fmt.Errorf("CopyInsightsVelocityDaily: %w", err)
	}
	weekStart := pgtype.Date{Time: isoweek.Start(asOf.Time), Valid: true}
	if _, err := writer.SnapshotInsightsSkillHistory(ctx, weekStart); err != nil {
		return err
	}
	cutoff := pgtype.Date{Time: asOf.Time.AddDate(0, 0, -skillHistoryRetentionWeeks*7), Valid: true}
	if _, err := writer.PruneInsightsSkillHistory(ctx, cutoff); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	log.Printf("rollup-stats: published analytics snapshot computed at %s", asOf.Time.Format(time.RFC3339))
	return nil
}

// computeRows runs one snapshot query on the reader and converts its rows into what the primary
// copies in.
func computeRows[R, P any](ctx context.Context, name string, query func() ([]R, error), convert func(R) P) ([]P, error) {
	log.Printf("analytics: starting %s", name)
	done := worker.Stage(name)
	rows, err := worker.RetryStandbyConflict(ctx, name, query)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	done()
	out := make([]P, len(rows))
	for i, row := range rows {
		out[i] = convert(row)
	}
	return out, nil
}
