// Package database 负责 GORM + SQLite(纯 Go) 的连接初始化与自动迁移。
package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"xtokenhub/internal/config"
	"xtokenhub/internal/model"
	"xtokenhub/internal/pkg/logger"
	"xtokenhub/internal/repository"
)

const (
	// defaultMaxOpenConns 未配置（或配置非法）时的连接池上限。
	defaultMaxOpenConns = 4
	// pageCacheKiB 每连接 page cache（负值单位为 KiB）。生产库约 5~11MB，
	// 16MB 足以让整库常驻内存，聚合查询不再反复读 eMMC。
	pageCacheKiB = -16000
	// mmapBytes 内存映射窗口，省去读路径的页拷贝。
	mmapBytes = 134217728 // 128MB
	// memoryFTSVersion 记忆全文索引结构版本：2 = 正文全量索引（旧版只索引前 4000 字）。
	memoryFTSVersion = 2
)

// Open 建立数据库连接（path 为 ":memory:" 时用于测试）。
func Open(cfg *config.DatabaseConfig) (*gorm.DB, error) {
	dsn := cfg.Path
	if dsn != ":memory:" {
		if dir := filepath.Dir(dsn); dir != "." {
			// 数据目录由调用方保证存在；这里再兜底创建。
			_ = ensureDir(dir)
		}
		dsn += fmt.Sprintf(
			"?_pragma=journal_mode(WAL)"+
				"&_pragma=busy_timeout(5000)"+
				"&_pragma=synchronous(NORMAL)"+
				"&_pragma=cache_size(%d)"+
				"&_pragma=mmap_size(%d)",
			pageCacheKiB, mmapBytes,
		)
	}

	gormCfg := &gorm.Config{
		Logger: gormlogger.Default.LogMode(logMode(cfg.EnableLog)),
	}
	db, err := gorm.Open(sqlite.Open(dsn), gormCfg)
	if err != nil {
		return nil, fmt.Errorf("打开 sqlite(%s): %w", cfg.Path, err)
	}

	if dsn != ":memory:" {
		sqlDB, err := db.DB()
		if err != nil {
			return nil, fmt.Errorf("获取底层 sql.DB: %w", err)
		}
		maxConns := cfg.MaxOpenConns
		if maxConns < 1 {
			maxConns = defaultMaxOpenConns
		}
		// WAL 模式下读可并发：连接数 > 1 才能让仪表盘的并发查询真正并行执行。
		// 写仍由 SQLite 串行化，busy_timeout(5000) 负责写锁竞争的重试兜底。
		sqlDB.SetMaxOpenConns(maxConns)
		sqlDB.SetMaxIdleConns(maxConns)
		sqlDB.SetConnMaxLifetime(time.Hour)
		logEffectiveSettings(db, maxConns)
	}
	return db, nil
}

// logEffectiveSettings 启动时回读并记录实际生效的 PRAGMA 与连接池大小。
// WAL 是多连接并发读的前提：若它没生效（例如旧库或 pragma 被忽略），
// 连接数 > 1 会争抢数据库锁，必须启动即暴露而不是靠推断。
func logEffectiveSettings(db *gorm.DB, maxConns int) {
	log := logger.L("database")
	var journalMode string
	var cacheSize int
	if err := db.Raw("PRAGMA journal_mode").Row().Scan(&journalMode); err != nil {
		log.Warn("读取 journal_mode 失败", logger.Err(err))
		journalMode = "unknown"
	}
	if err := db.Raw("PRAGMA cache_size").Row().Scan(&cacheSize); err != nil {
		log.Warn("读取 cache_size 失败", logger.Err(err))
	}
	log.Info("数据库连接池就绪",
		"max_open_conns", maxConns,
		"journal_mode", journalMode,
		"cache_size_kib", cacheSize,
	)
	if !strings.EqualFold(journalMode, "wal") {
		log.Warn("journal_mode 非 WAL：多连接并发读可能争锁，建议检查数据目录权限与磁盘",
			"journal_mode", journalMode)
	}
}

// Migrate 自动迁移全部业务表，并补建 AutoMigrate 建不了的 FTS5 虚表。
func Migrate(db *gorm.DB) error {
	hadRequestLogs := db.Migrator().HasTable(&model.RequestLog{})
	hadRequestSummary := hadRequestLogs && db.Migrator().HasColumn(&model.RequestLog{}, "request_summary")

	if err := db.AutoMigrate(
		&model.Channel{},
		&model.APIKey{},
		&model.RequestLog{},
		&model.CustomModel{},
		&model.SessionHeaderConfig{},
		&model.ModelPrice{},
		&model.HolidayDate{},
		&model.BillingSettings{},
		&model.DailyUsageStat{},
		&model.DailyModelStat{},
		&model.DataSettings{},
		&model.ReasoningRewrite{},
		&model.MimoSettings{},
		&model.Memory{},
		&model.MemoryNamespace{},
		&model.MemoryLink{},
		&model.MemorySettings{},
		&model.CodexSettings{},
		&model.CodexModelProfile{},
		&model.CodexResearchJob{},
	); err != nil {
		return fmt.Errorf("AutoMigrate: %w", err)
	}
	// 旧版曾保存完整请求体快照；升级到轻量摘要后一次性清空，避免历史上下文继续占库。
	if hadRequestLogs && !hadRequestSummary {
		if err := clearLegacyRequestSnapshots(db); err != nil {
			return fmt.Errorf("clear legacy request params: %w", err)
		}
	}
	if err := backfillRequestUpstreamProtocols(db); err != nil {
		return fmt.Errorf("backfill upstream_protocol: %w", err)
	}
	if err := ensureMemoryFTS(db); err != nil {
		return err
	}
	if err := ensureMemoryConstraints(db); err != nil {
		return err
	}
	return nil
}

func clearLegacyRequestSnapshots(db *gorm.DB) error {
	if !db.Migrator().HasColumn(&model.RequestLog{}, "request_params") {
		return nil
	}
	if db.Migrator().HasColumn(&model.RequestLog{}, "request_params_truncated") {
		return db.Exec("UPDATE request_logs SET request_params = '', request_params_truncated = 0 WHERE (request_params IS NOT NULL AND request_params <> '') OR (request_params_truncated IS NOT NULL AND request_params_truncated <> 0)").Error
	}
	return db.Exec("UPDATE request_logs SET request_params = '' WHERE request_params IS NOT NULL AND request_params <> ''").Error
}

// backfillRequestUpstreamProtocols 为新增 upstream_protocol 列的历史日志补快照：
// 透传行直接等于入站协议；转换行按当前渠道配置推算目标协议，渠道已删除则保留空值。
func backfillRequestUpstreamProtocols(db *gorm.DB) error {
	const missing = "(upstream_protocol IS NULL OR upstream_protocol = '')"
	if err := db.Model(&model.RequestLog{}).
		Where("forward_mode = ? AND "+missing, model.ForwardNativePassthrough).
		Update("upstream_protocol", gorm.Expr("protocol")).Error; err != nil {
		return err
	}

	var rows []struct {
		ID        int64
		Protocol  model.Protocol
		ChannelID int64
	}
	if err := db.Model(&model.RequestLog{}).
		Select("id, protocol, channel_id").
		Where("forward_mode = ? AND "+missing, model.ForwardConverted).
		Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	var channels []model.Channel
	if err := db.Select("id, provider, protocols").Find(&channels).Error; err != nil {
		return err
	}
	byID := make(map[int64]model.Channel, len(channels))
	for i := range channels {
		byID[channels[i].ID] = channels[i]
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			ch, ok := byID[row.ChannelID]
			if !ok {
				continue
			}
			target := ch.ConvertedUpstreamProtocol(row.Protocol)
			if target == "" {
				continue
			}
			if err := tx.Model(&model.RequestLog{}).
				Where("id = ?", row.ID).
				UpdateColumn("upstream_protocol", target).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ensureMemoryFTS 建立记忆库全文索引虚表（AutoMigrate 无法创建虚拟表，用幂等 DDL 补）。
// unicode61 作用于 textseg 预切分后的 *_seg 列：ASCII 词与中文 bigram 已是空格分隔的 token，
// 因此中文子串检索不再受「整段中文=一个 token」之困；短查询由 LIKE 兜底。
func ensureMemoryFTS(db *gorm.DB) error {
	err := db.Exec(`CREATE VIRTUAL TABLE IF NOT EXISTS memories_fts USING fts5(
		title_seg, content_seg, tags_seg, tokenize='unicode61 remove_diacritics 2'
	)`).Error
	if err != nil {
		return fmt.Errorf("创建 memories_fts: %w", err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS memory_fts_meta (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		version INTEGER NOT NULL DEFAULT 0
	)`).Error; err != nil {
		return fmt.Errorf("创建 memory_fts_meta: %w", err)
	}
	if err := db.Exec(`INSERT OR IGNORE INTO memory_fts_meta(id, version) VALUES (1, 0)`).Error; err != nil {
		return fmt.Errorf("初始化 memory_fts_meta: %w", err)
	}
	var version int
	if err := db.Raw(`SELECT version FROM memory_fts_meta WHERE id = 1`).Scan(&version).Error; err != nil {
		return fmt.Errorf("读取 memory_fts_meta: %w", err)
	}
	if version < memoryFTSVersion {
		n, err := repository.NewMemoryRepository(db).RebuildFTS(context.Background())
		if err != nil {
			return fmt.Errorf("重建 memories_fts: %w", err)
		}
		if err := db.Exec(`UPDATE memory_fts_meta SET version = ? WHERE id = 1`, memoryFTSVersion).Error; err != nil {
			return fmt.Errorf("更新 memory_fts_meta: %w", err)
		}
		logger.L("database").Info("记忆全文索引已重建", "version", memoryFTSVersion, "rows", n)
	}
	return nil
}

// ensureMemoryConstraints 先收敛历史重复活跃记忆，再建部分唯一索引，兜住并发写入去重。
// 重复项只标记 archived（不删数据，可在控制台追溯），保留同命名空间同哈希的最早一条。
func ensureMemoryConstraints(db *gorm.DB) error {
	res := db.Exec(`UPDATE memories SET status = 'archived'
		WHERE status = 'active' AND content_hash <> ''
		  AND id NOT IN (
			SELECT MIN(id) FROM memories
			WHERE status = 'active' AND content_hash <> ''
			GROUP BY namespace, content_hash
		  )`)
	if res.Error != nil {
		return fmt.Errorf("收敛重复记忆: %w", res.Error)
	}
	if res.RowsAffected > 0 {
		logger.L("database").Warn("发现同命名空间重复活跃记忆，已归档多余项", "archived", res.RowsAffected)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_memories_active_ns_hash
		ON memories(namespace, content_hash)
		WHERE status = 'active' AND content_hash <> ''`).Error; err != nil {
		return fmt.Errorf("创建记忆去重唯一索引: %w", err)
	}
	return nil
}

func ensureDir(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

func logMode(enable bool) gormlogger.LogLevel {
	if enable {
		return gormlogger.Info
	}
	return gormlogger.Warn
}
