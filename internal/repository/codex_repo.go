package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"xtokenhub/internal/model"
)

// CodexRepository 管理 Codex 默认设置、模型档案和异步研究任务。
type CodexRepository struct {
	db *gorm.DB
}

func NewCodexRepository(db *gorm.DB) *CodexRepository {
	return &CodexRepository{db: db}
}

func (r *CodexRepository) GetSettings(ctx context.Context) (*model.CodexSettings, error) {
	var row model.CodexSettings
	if err := r.db.WithContext(ctx).First(&row, 1).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *CodexRepository) SaveSettings(ctx context.Context, s *model.CodexSettings) error {
	s.ID = 1
	return r.db.WithContext(ctx).Save(s).Error
}

func (r *CodexRepository) UpdateDefault(ctx context.Context, keyID int64, modelName string) error {
	return r.db.WithContext(ctx).Model(&model.CodexSettings{}).Where("id = ?", 1).
		Updates(map[string]any{"default_key_id": keyID, "default_model": modelName}).Error
}

func (r *CodexRepository) UpdateAnySearchKey(ctx context.Context, key string) error {
	return r.db.WithContext(ctx).Model(&model.CodexSettings{}).Where("id = ?", 1).
		Update("any_search_key", key).Error
}

func (r *CodexRepository) GetProfile(ctx context.Context, provider, modelName string) (*model.CodexModelProfile, error) {
	var row model.CodexModelProfile
	err := r.db.WithContext(ctx).Where("provider = ? AND model = ?", provider, modelName).First(&row).Error
	return &row, err
}

func (r *CodexRepository) GetProfileByID(ctx context.Context, id uint) (*model.CodexModelProfile, error) {
	var row model.CodexModelProfile
	err := r.db.WithContext(ctx).First(&row, id).Error
	return &row, err
}

func (r *CodexRepository) SaveProfile(ctx context.Context, p *model.CodexModelProfile) error {
	if p.ID == 0 {
		var existing model.CodexModelProfile
		err := r.db.WithContext(ctx).Where("provider = ? AND model = ?", p.Provider, p.Model).First(&existing).Error
		switch {
		case err == nil:
			p.ID = existing.ID
			p.CreatedAt = existing.CreatedAt
			return r.db.WithContext(ctx).Save(p).Error
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
	}
	return r.db.WithContext(ctx).Save(p).Error
}

func (r *CodexRepository) ListProfiles(ctx context.Context) ([]model.CodexModelProfile, error) {
	var rows []model.CodexModelProfile
	err := r.db.WithContext(ctx).Order("model ASC").Find(&rows).Error
	return rows, err
}

func (r *CodexRepository) CreateJob(ctx context.Context, j *model.CodexResearchJob) error {
	return r.db.WithContext(ctx).Create(j).Error
}

func (r *CodexRepository) SaveJob(ctx context.Context, j *model.CodexResearchJob) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(j).Error
}

func (r *CodexRepository) GetJob(ctx context.Context, id string) (*model.CodexResearchJob, error) {
	var row model.CodexResearchJob
	err := r.db.WithContext(ctx).First(&row, "id = ?", id).Error
	return &row, err
}

func (r *CodexRepository) ListJobs(ctx context.Context, limit int) ([]model.CodexResearchJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []model.CodexResearchJob
	err := r.db.WithContext(ctx).Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// FailInterruptedJobs 服务启动时把上次进程遗留的运行中任务标为失败。
func (r *CodexRepository) FailInterruptedJobs(ctx context.Context) error {
	return r.db.WithContext(ctx).Model(&model.CodexResearchJob{}).
		Where("status IN ?", []string{model.CodexResearchQueued, model.CodexResearchRunning}).
		Updates(map[string]any{
			"status": model.CodexResearchFailed,
			"error":  "服务重启导致研究任务中断，请重新发起",
		}).Error
}
