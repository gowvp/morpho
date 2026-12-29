package studiodb

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type DB struct{ db *gorm.DB }

func Open(dataDir string) (DB, func(), error) {
	db, e := gorm.Open(sqlite.Open(filepath.Join(dataDir, "studio.sqlite")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		return DB{}, nil, e
	}
	sqlDB, e := db.DB()
	if e != nil {
		return DB{}, nil, e
	}
	closeFn := func() { _ = sqlDB.Close() }
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	// Local durable intent record must be committed before charged submission.
	for _, stmt := range []string{"PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA busy_timeout=5000", "PRAGMA foreign_keys=ON"} {
		if e = db.Exec(stmt).Error; e != nil {
			closeFn()
			return DB{}, nil, e
		}
	}
	if e = db.AutoMigrate(&studio.Provider{}, &studio.Asset{}, &studio.Job{}); e != nil {
		closeFn()
		return DB{}, nil, e
	}
	return DB{db: db}, closeFn, nil
}
func notFound(e error) error {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return studio.ErrNotFound
	}
	return e
}
func (d DB) ListAssets(ctx context.Context) ([]studio.Asset, error) {
	out := []studio.Asset{}
	e := d.db.WithContext(ctx).Order("created_at DESC, id DESC").Find(&out).Error
	return out, e
}
func (d DB) GetAsset(ctx context.Context, id string) (studio.Asset, error) {
	var out studio.Asset
	e := d.db.WithContext(ctx).First(&out, "id = ?", id).Error
	return out, notFound(e)
}
func (d DB) CreateAsset(ctx context.Context, a studio.Asset) error {
	return d.db.WithContext(ctx).Create(&a).Error
}
func (d DB) ListProviders(ctx context.Context) ([]studio.Provider, error) {
	out := []studio.Provider{}
	e := d.db.WithContext(ctx).Order("created_at, id").Find(&out).Error
	return out, e
}
func (d DB) GetProvider(ctx context.Context, id string) (studio.Provider, error) {
	var out studio.Provider
	e := d.db.WithContext(ctx).First(&out, "id = ?", id).Error
	return out, notFound(e)
}
func (d DB) SaveProvider(ctx context.Context, p studio.Provider) error {
	return d.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"name", "model", "enabled", "updated_at"})}).Create(&p).Error
}
func (d DB) ListJobs(ctx context.Context) ([]studio.Job, error) {
	out := []studio.Job{}
	e := d.db.WithContext(ctx).Order("created_at DESC, id DESC").Find(&out).Error
	return out, e
}
func (d DB) GetJob(ctx context.Context, id string) (studio.Job, error) {
	var out studio.Job
	e := d.db.WithContext(ctx).First(&out, "id = ?", id).Error
	return out, notFound(e)
}
func (d DB) CreateJob(ctx context.Context, j studio.Job) error {
	return d.db.WithContext(ctx).Create(&j).Error
}
func (d DB) UpdateJob(ctx context.Context, j studio.Job, rev uint64) error {
	if j.Revision != rev+1 {
		return studio.ErrConflict
	}
	r := d.db.WithContext(ctx).Model(&studio.Job{}).Where("id = ? AND revision = ?", j.ID, rev).Select("*").Updates(&j)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return studio.ErrConflict
	}
	return nil
}
func (d DB) CompleteJob(ctx context.Context, j studio.Job, rev uint64, a studio.Asset) error {
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		x := DB{db: tx}
		if err := x.UpdateJob(ctx, j, rev); err != nil {
			return err
		}
		old, e := x.GetAsset(ctx, a.ID)
		if errors.Is(e, studio.ErrNotFound) {
			return x.CreateAsset(ctx, a)
		}
		if e != nil {
			return e
		}
		if old.SHA256 != a.SHA256 || old.JobID != a.JobID || old.StorageKey != a.StorageKey {
			return studio.ErrConflict
		}
		return nil
	})
}
func (d DB) DueJobs(ctx context.Context, now time.Time, n int) ([]studio.Job, error) {
	out := []studio.Job{}
	e := d.db.WithContext(ctx).Where("state IN ? AND next_check_at <= ?", []studio.State{studio.Queued, studio.Running, studio.Downloading}, now).Order("next_check_at, id").Limit(n).Find(&out).Error
	return out, e
}
func (d DB) RecoverSubmissions(ctx context.Context) error {
	return d.db.WithContext(ctx).Model(&studio.Job{}).Where("state = ?", studio.Submitting).Updates(map[string]any{"state": studio.Unknown, "error": "上次提交未确认；不自动重复收费请求", "revision": gorm.Expr("revision + 1"), "updated_at": time.Now()}).Error
}

var _ studio.Storer = DB{}
