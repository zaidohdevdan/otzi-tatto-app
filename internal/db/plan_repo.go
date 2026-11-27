package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"otzi-tattoo-api/internal/plan"
)

// PlanRepository persists SaaS tiers and atomic daily AI usage counts in PostgreSQL.
type PlanRepository struct {
	db *sql.DB
}

// NewPlanRepository creates a PostgreSQL-backed plan.Repository.
func NewPlanRepository(sqlDB *sql.DB) *PlanRepository {
	return &PlanRepository{db: sqlDB}
}

func (r *PlanRepository) Get(ctx context.Context, key, todayUTC string) (plan.Record, error) {
	monthUTC := todayUTC
	if len(todayUTC) >= 7 {
		monthUTC = todayUTC[:7]
	}
	rec := plan.Record{
		Tier:       plan.TierDemo,
		UsageDay:   todayUTC,
		UsageMonth: monthUTC,
		Provider:   "manual",
		Status:     "active",
	}

	var tierRaw, provider, status, extCust, extProd, lastEvt string
	var expiresAt sql.NullTime
	var lifetimeUsed int
	err := r.db.QueryRowContext(
		ctx,
		`SELECT tier, provider, status, external_customer_id, external_product_id, expires_at, last_event_id, ai_used_lifetime
		 FROM subscriptions WHERE subject_key = $1 LIMIT 1;`,
		key,
	).Scan(&tierRaw, &provider, &status, &extCust, &extProd, &expiresAt, &lastEvt, &lifetimeUsed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return plan.Record{}, fmt.Errorf("query subscription tier: %w", err)
	}
	if err == nil {
		if tier, ok := plan.ParseTier(tierRaw); ok {
			rec.Tier = tier
		}
		if provider != "" {
			rec.Provider = provider
		}
		if status != "" {
			rec.Status = status
		}
		rec.ExternalCustomerID = extCust
		rec.ExternalProductID = extProd
		rec.LastEventID = lastEvt
		rec.AIUsedLifetime = lifetimeUsed
		if expiresAt.Valid {
			t := expiresAt.Time.UTC()
			rec.ExpiresAt = &t
		}
	}

	var usedDay int
	err = r.db.QueryRowContext(
		ctx,
		`SELECT used_count FROM daily_ai_usage WHERE subject_key = $1 AND usage_day = $2::date LIMIT 1;`,
		key,
		todayUTC,
	).Scan(&usedDay)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return plan.Record{}, fmt.Errorf("query daily ai usage: %w", err)
	}
	rec.AIUsedDay = usedDay

	var usedMonth int
	err = r.db.QueryRowContext(
		ctx,
		`SELECT used_count FROM monthly_ai_usage WHERE subject_key = $1 AND usage_month = $2 LIMIT 1;`,
		key,
		monthUTC,
	).Scan(&usedMonth)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return plan.Record{}, fmt.Errorf("query monthly ai usage: %w", err)
	}
	rec.AIUsedMonth = usedMonth
	return rec, nil
}

func (r *PlanRepository) SetTier(ctx context.Context, key string, tier plan.Tier, todayUTC string) (plan.Record, error) {
	return r.ApplySubscription(ctx, key, plan.SubscriptionUpdate{
		Tier:     tier,
		Provider: "manual",
		Status:   "active",
	}, todayUTC)
}

func (r *PlanRepository) ApplySubscription(ctx context.Context, key string, update plan.SubscriptionUpdate, todayUTC string) (plan.Record, error) {
	provider := update.Provider
	if provider == "" {
		provider = "manual"
	}
	status := update.Status
	if status == "" {
		status = "active"
	}
	var expiresAt sql.NullTime
	if update.ExpiresAt != nil {
		expiresAt = sql.NullTime{Time: update.ExpiresAt.UTC(), Valid: true}
	}

	const upsertSQL = `
		INSERT INTO subscriptions (
			subject_key, tier, provider, external_customer_id, external_product_id, status, expires_at, last_event_id, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
		ON CONFLICT (subject_key) DO UPDATE
		SET tier = EXCLUDED.tier,
		    provider = EXCLUDED.provider,
		    external_customer_id = EXCLUDED.external_customer_id,
		    external_product_id = EXCLUDED.external_product_id,
		    status = EXCLUDED.status,
		    expires_at = EXCLUDED.expires_at,
		    last_event_id = EXCLUDED.last_event_id,
		    updated_at = NOW();`
	if _, err := r.db.ExecContext(
		ctx,
		upsertSQL,
		key,
		string(update.Tier),
		provider,
		update.ExternalCustomerID,
		update.ExternalProductID,
		status,
		expiresAt,
		update.LastEventID,
	); err != nil {
		return plan.Record{}, fmt.Errorf("upsert subscription: %w", err)
	}
	return r.Get(ctx, key, todayUTC)
}

func (r *PlanRepository) RecordBillingEvent(ctx context.Context, evt plan.BillingEvent) (bool, error) {
	const insertSQL = `
		INSERT INTO billing_events (event_id, provider, event_type, subject_key, tier)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (event_id) DO NOTHING;`
	res, err := r.db.ExecContext(ctx, insertSQL, evt.EventID, evt.Provider, evt.EventType, evt.SubjectKey, string(evt.Tier))
	if err != nil {
		return false, fmt.Errorf("record billing event: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("billing event rows affected: %w", err)
	}
	return affected == 0, nil
}

func (r *PlanRepository) ConsumeAIQuota(ctx context.Context, key, todayUTC, monthUTC string, limit plan.QuotaLimit) (int, int, string, bool, error) {
	if limit.PeriodLimit <= 0 {
		return 0, 0, plan.QuotaExhaustedLifetime, false, nil
	}

	if limit.IsLifetime {
		const atomicLifetimeSQL = `
			INSERT INTO subscriptions (subject_key, tier, ai_used_lifetime, updated_at)
			VALUES ($1, 'demo', 1, NOW())
			ON CONFLICT (subject_key) DO UPDATE
			SET ai_used_lifetime = subscriptions.ai_used_lifetime + 1,
			    updated_at = NOW()
			WHERE subscriptions.ai_used_lifetime < $2
			RETURNING ai_used_lifetime;`

		var usedLifetime int
		err := r.db.QueryRowContext(ctx, atomicLifetimeSQL, key, limit.PeriodLimit).Scan(&usedLifetime)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return limit.PeriodLimit, limit.PeriodLimit, plan.QuotaExhaustedLifetime, false, nil
			}
			return 0, 0, "", false, fmt.Errorf("consume lifetime ai quota: %w", err)
		}
		return usedLifetime, usedLifetime, "", true, nil
	}

	if limit.DailyLimit <= 0 {
		return 0, 0, plan.QuotaExhaustedDaily, false, nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, "", false, fmt.Errorf("begin quota tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	const atomicMonthlySQL = `
		INSERT INTO monthly_ai_usage (subject_key, usage_month, used_count)
		VALUES ($1, $2, 1)
		ON CONFLICT (subject_key, usage_month) DO UPDATE
		SET used_count = monthly_ai_usage.used_count + 1
		WHERE monthly_ai_usage.used_count < $3
		RETURNING used_count;`
	var usedMonth int
	if err := tx.QueryRowContext(ctx, atomicMonthlySQL, key, monthUTC, limit.PeriodLimit).Scan(&usedMonth); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, limit.PeriodLimit, plan.QuotaExhaustedMonthly, false, nil
		}
		return 0, 0, "", false, fmt.Errorf("consume monthly ai quota: %w", err)
	}

	const atomicDailySQL = `
		INSERT INTO daily_ai_usage (subject_key, usage_day, used_count)
		VALUES ($1, $2::date, 1)
		ON CONFLICT (subject_key, usage_day) DO UPDATE
		SET used_count = daily_ai_usage.used_count + 1
		WHERE daily_ai_usage.used_count < $3
		RETURNING used_count;`
	var usedDay int
	if err := tx.QueryRowContext(ctx, atomicDailySQL, key, todayUTC, limit.DailyLimit).Scan(&usedDay); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return limit.DailyLimit, usedMonth - 1, plan.QuotaExhaustedDaily, false, nil
		}
		return 0, 0, "", false, fmt.Errorf("consume daily ai quota: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, "", false, fmt.Errorf("commit quota tx: %w", err)
	}
	return usedDay, usedMonth, "", true, nil
}

func (r *PlanRepository) RefundAIQuota(ctx context.Context, key, todayUTC, monthUTC string, isLifetime bool) error {
	if isLifetime {
		_, err := r.db.ExecContext(
			ctx,
			`UPDATE subscriptions
			 SET ai_used_lifetime = GREATEST(0, ai_used_lifetime - 1),
			     updated_at = NOW()
			 WHERE subject_key = $1;`,
			key,
		)
		return err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE monthly_ai_usage
		 SET used_count = GREATEST(0, used_count - 1)
		 WHERE subject_key = $1 AND usage_month = $2;`,
		key,
		monthUTC,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE daily_ai_usage
		 SET used_count = GREATEST(0, used_count - 1)
		 WHERE subject_key = $1 AND usage_day = $2::date;`,
		key,
		todayUTC,
	); err != nil {
		return err
	}
	return tx.Commit()
}
