package database_test

import (
	"xtokenhub/internal/database"

	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"xtokenhub/internal/config"
	"xtokenhub/internal/model"
)

func TestOpenMemoryAndMigrate(t *testing.T) {
	cfg := &config.DatabaseConfig{Path: ":memory:"}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	// 表存在性
	for _, table := range []string{"channels", "request_logs"} {
		if !db.Migrator().HasTable(table) {
			t.Errorf("表 %s 未创建", table)
		}
	}
	// 迁移幂等
	if err := database.Migrate(db); err != nil {
		t.Errorf("重复迁移失败: %v", err)
	}
}

// 旧版 request_params 明细快照在升级到轻量摘要时清理一次，不再保留上下文正文。
func TestMigrateClearsLegacyRequestSnapshots(t *testing.T) {
	db, err := database.Open(&config.DatabaseConfig{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("初始化 Migrate: %v", err)
	}
	// 模拟上一版库结构：没有 request_summary，但存在 request_params 明细列。
	if err := db.Migrator().DropColumn(&model.RequestLog{}, "request_summary"); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE request_logs ADD COLUMN request_params TEXT").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE request_logs ADD COLUMN request_params_truncated numeric DEFAULT 0").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO request_logs (protocol, forward_mode, model, created_at, request_params, request_params_truncated)
		VALUES ('chat_completions', 'native_passthrough', 'm', CURRENT_TIMESTAMP, '{"messages":[{"content":"不应继续保留"}]}', 1)`).Error; err != nil {
		t.Fatal(err)
	}

	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	var row struct {
		RequestParams          string
		RequestParamsTruncated bool
		RequestSummary         string
	}
	if err := db.Table("request_logs").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.RequestParams != "" || row.RequestParamsTruncated {
		t.Errorf("旧明细快照未清理: params=%q truncated=%v", row.RequestParams, row.RequestParamsTruncated)
	}
	if !db.Migrator().HasColumn(&model.RequestLog{}, "request_summary") {
		t.Error("未迁移 request_summary 列")
	}
}

// 历史重复活跃记忆迁移时收敛为一条 active，其余归档；并建立部分唯一索引兜住并发写入。
func TestMigrateMemoryDedupeIndex(t *testing.T) {
	db, err := database.Open(&config.DatabaseConfig{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Memory{}); err != nil {
		t.Fatal(err)
	}
	base := model.Memory{
		Title: "重复", Content: "重复内容", Namespace: "ns", Kind: model.MemoryKindNote,
		Importance: 3, Status: model.MemoryStatusActive, Source: model.MemorySourceAPI,
		ContentHash: "same-hash",
	}
	first, second := base, base
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	var rows []model.Memory
	if err := db.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Status != model.MemoryStatusActive || rows[1].Status != model.MemoryStatusArchived {
		t.Fatalf("重复活跃记忆收敛异常: %+v", rows)
	}
	var version int
	if err := db.Raw(`SELECT version FROM memory_fts_meta WHERE id = 1`).Scan(&version).Error; err != nil || version != 2 {
		t.Fatalf("FTS 版本 = %d err=%v", version, err)
	}
	// 再次插入同命名空间同哈希 active 必须被唯一索引拦住。
	third := base
	if err := db.Create(&third).Error; err == nil || !strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
		t.Fatalf("重复 active 应触发唯一约束: %v", err)
	}
	// 不同命名空间仍允许同内容。
	other := base
	other.Namespace = "other"
	if err := db.Create(&other).Error; err != nil {
		t.Fatalf("不同命名空间应允许同内容: %v", err)
	}
}

func TestMigrateBackfillsUpstreamProtocol(t *testing.T) {
	db, err := database.Open(&config.DatabaseConfig{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	oa := model.Channel{Name: "oa", Provider: model.ProviderOpenAICompatible, BaseURL: "u", APIKey: "k", Protocols: "chat_completions"}
	anth := model.Channel{Name: "anth", Provider: model.ProviderAnthropic, BaseURL: "u2", APIKey: "k", Protocols: "messages"}
	if err := db.Create(&oa).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&anth).Error; err != nil {
		t.Fatal(err)
	}
	rows := []model.RequestLog{
		{Model: "m", Protocol: model.ProtocolMessages, ForwardMode: model.ForwardConverted, ChannelID: oa.ID},
		{Model: "m", Protocol: model.ProtocolChatCompletions, ForwardMode: model.ForwardConverted, ChannelID: anth.ID},
		{Model: "m", Protocol: model.ProtocolResponses, ForwardMode: model.ForwardNativePassthrough, ChannelID: oa.ID},
		{Model: "m", Protocol: model.ProtocolMessages, ForwardMode: model.ForwardConverted, ChannelID: 999},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	var got []model.RequestLog
	if err := db.Order("id").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	want := []model.Protocol{
		model.ProtocolChatCompletions,
		model.ProtocolMessages,
		model.ProtocolResponses,
		"",
	}
	for i, w := range want {
		if got[i].UpstreamProtocol != w {
			t.Errorf("row[%d].upstream_protocol = %q, want %q", i, got[i].UpstreamProtocol, w)
		}
	}
}

func TestOpenFileDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "t.db")
	cfg := &config.DatabaseConfig{Path: path}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	// 数据落盘验证：写一条再新开连接读
	if err := db.Exec("INSERT INTO channels (name, provider, base_url, api_key) VALUES ('x','openai_compatible','u','k')").Error; err != nil {
		t.Fatal(err)
	}
	db2, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db2.Raw("SELECT COUNT(*) FROM channels").Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("持久化失败: count=%d", count)
	}
}

func TestOpenBadPath(t *testing.T) {
	// 非法路径应返回错误而非 panic
	cfg := &config.DatabaseConfig{Path: "/nonexistent-root-dir/a/b/c.db"}
	if _, err := database.Open(cfg); err == nil {
		t.Error("非法路径应报错")
	}
}

// 多连接并发读的前提是 WAL：非 WAL 下连接数 > 1 只会争抢数据库锁。
func TestOpenFileDBEnablesWALAndCache(t *testing.T) {
	cfg := &config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "wal.db")}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}

	var journalMode string
	if err := db.Raw("PRAGMA journal_mode").Row().Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Errorf("journal_mode = %q, 期望 wal", journalMode)
	}

	// cache_size 以负数（KiB）配置时，回读应得到同样的负值
	var cacheSize int
	if err := db.Raw("PRAGMA cache_size").Row().Scan(&cacheSize); err != nil {
		t.Fatal(err)
	}
	if cacheSize >= 0 {
		t.Errorf("cache_size = %d, 期望负数（KiB 口径）", cacheSize)
	}
}

func TestOpenUsesConfiguredPoolSize(t *testing.T) {
	cfg := &config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "pool.db"), MaxOpenConns: 4}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if got := sqlDB.Stats().MaxOpenConnections; got != 4 {
		t.Errorf("MaxOpenConnections = %d, 期望 4", got)
	}
	// 未配置时回退默认值，保证连接数不会退化成 1（=串行执行）
	def, err := database.Open(&config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "def.db")})
	if err != nil {
		t.Fatal(err)
	}
	defSQL, err := def.DB()
	if err != nil {
		t.Fatal(err)
	}
	if got := defSQL.Stats().MaxOpenConnections; got != 4 {
		t.Errorf("默认 MaxOpenConnections = %d, 期望 4", got)
	}
}

// 并发读必须全部成功：这正是仪表盘多接口同时拉取的场景。
func TestConcurrentReads(t *testing.T) {
	cfg := &config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "conc.db"), MaxOpenConns: 4}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if err := db.Exec(
			"INSERT INTO request_logs (created_at, protocol, forward_mode, model, prompt_tokens, completion_tokens) VALUES (datetime('now'), 'messages', 'native_passthrough', 'm', 10, 5)",
		).Error; err != nil {
			t.Fatal(err)
		}
	}

	const workers = 8
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				var count int64
				if err := db.Raw(
					"SELECT COUNT(*) FROM request_logs WHERE created_at >= datetime('now','-1 day')",
				).Scan(&count).Error; err != nil {
					errCh <- err
					return
				}
				if count != 50 {
					errCh <- fmt.Errorf("count = %d, 期望 50", count)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("并发读失败: %v", err)
	}
}

// 并发写读混合：写仍是串行的，busy_timeout 负责重试，不应出现 SQLITE_BUSY。
func TestConcurrentWriteWithReads(t *testing.T) {
	cfg := &config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "mix.db"), MaxOpenConns: 4}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if err := db.Exec(
					"INSERT INTO request_logs (created_at, protocol, forward_mode, model) VALUES (datetime('now'), 'messages', 'native_passthrough', 'm')",
				).Error; err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				var count int64
				if err := db.Raw("SELECT COUNT(*) FROM request_logs").Scan(&count).Error; err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("并发读写失败: %v", err)
	}

	var total int64
	if err := db.Raw("SELECT COUNT(*) FROM request_logs").Scan(&total).Error; err != nil {
		t.Fatal(err)
	}
	if total != 40 {
		t.Errorf("写入总数 = %d, 期望 40", total)
	}
}
