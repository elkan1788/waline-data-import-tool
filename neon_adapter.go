package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/url"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// NeonAdapter Neon PostgreSQL database adapter implementation
type NeonAdapter struct {
	host           string
	port           string
	user           string
	password       string
	database       string
	sslMode        string

	db        *sql.DB
	logger    *log.Logger
	errLogger *log.Logger
}

// NewNeonAdapter creates a new Neon adapter instance
func NewNeonAdapter(host, port, user, password, database, sslMode string) *NeonAdapter {
	return &NeonAdapter{
		host:           host,
		port:           port,
		user:           user,
		password:       password,
		database:       database,
		sslMode:        sslMode,
	}
}

// SetLoggers sets the loggers
func (a *NeonAdapter) SetLoggers(logger *log.Logger, errLogger *log.Logger) {
	a.logger = logger
	a.errLogger = errLogger
}

// Connect connects to Neon PostgreSQL database
func (a *NeonAdapter) Connect() error {
	// For Neon, use URL format connection string which better handles SCRAM-SHA-256
	// pgx is a more modern PostgreSQL driver that handles SCRAM-SHA-256 better than lib/pq
	// URL format: postgresql://user:password@host:port/database?param1=value1&param2=value2

	// Construct the connection string in URL format for pgx
	// pgx expects connect_timeout in seconds as an integer
	connURL := fmt.Sprintf("postgresql://%s:%s@%s:%s/%s?sslmode=%s&application_name=waline_importer&connect_timeout=50",
		url.QueryEscape(a.user),
		url.QueryEscape(a.password),
		a.host,
		a.port,
		a.database,
		a.sslMode)


	var err error
	a.db, err = sql.Open("pgx", connURL)
	if err != nil {
		// 记录隐藏密码的连接字符串用于调试
		sanitized := fmt.Sprintf("postgresql://%s:***@%s:%s/%s?sslmode=%s&application_name=waline_importer",
			a.user, a.host, a.port, a.database, a.sslMode)
		a.errLogger.Printf("Neon connection URL (sanitized): %s", sanitized)
		return err
	}

	// 优化连接池设置以提高性能
	// 增加连接数以支持并发插入
	a.db.SetMaxOpenConns(20)   // 增加最大开连接数
	a.db.SetMaxIdleConns(10)   // 增加最大闲置连接数
	a.db.SetConnMaxLifetime(0) // 禁用连接生命周期限制

	if err := a.db.PingContext(context.Background()); err != nil {
		// 记录隐藏密码的连接字符串用于调试
		sanitized := fmt.Sprintf("postgresql://%s:***@%s:%s/%s?sslmode=%s&application_name=waline_importer",
			a.user, a.host, a.port, a.database, a.sslMode)
		a.errLogger.Printf("Neon connection URL (sanitized): %s", sanitized)
		return err
	}

	return nil
}

// Close closes database connection
func (a *NeonAdapter) Close() error {
	if a.db != nil {
		return a.db.Close()
	}
	return nil
}

// ClearAllTables clears all tables
func (a *NeonAdapter) ClearAllTables() error {
	tables := []string{"wl_comment", "wl_counter", "wl_users"}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, table := range tables {
		if _, err := tx.Exec("TRUNCATE TABLE " + table + " CASCADE"); err != nil {
			return err
		}
		a.logger.Printf("已清除表 %s", table)
	}

	return tx.Commit()
}

// ImportUsers imports user data
func (a *NeonAdapter) ImportUsers(data []map[string]interface{}) (int, int, map[string]int64, error) {
	success := 0
	fail := 0
	emailToIDMap := make(map[string]int64)

	for i, record := range data {
		email := toString(record["email"])
		displayName := toString(record["display_name"])
		password := toString(record["password"])
		typeVal := toString(record["type"])
		label := toString(record["label"])
		url := toString(record["url"])
		avatar := toString(record["avatar"])
		github := toString(record["github"])
		twitter := toString(record["twitter"])
		facebook := toString(record["facebook"])
		google := toString(record["google"])
		weibo := toString(record["weibo"])
		qq := toString(record["qq"])
		oidc := toString(record["oidc"])
		twoFA := toString(record["2fa"])

		createdAt, _ := parseTime(record["createdAt"])
		updatedAt, _ := parseTime(record["updatedAt"])

		stmt := "INSERT INTO wl_users (display_name, email, password, type, label, url, avatar, github, twitter, facebook, google, weibo, qq, oidc, \"2fa\", createdAt, updatedAt) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17) RETURNING id"

		var id int64
		err := a.db.QueryRow(stmt, displayName, email, password, typeVal, label, url, avatar, github, twitter, facebook, google, weibo, qq, oidc, twoFA, nullTime(createdAt), nullTime(updatedAt)).Scan(&id)
		if err != nil {
			a.errLogger.Printf("导入 User 失败: %v", err)
			fail++
		} else {
			emailToIDMap[email] = id
			success++

			if (i+1)%100 == 0 || i == len(data)-1 {
				a.logger.Printf("已处理 Users %d/%d (成功 %d, 失败 %d)", i+1, len(data), success, fail)
			}
		}
	}

	return success, fail, emailToIDMap, nil
}

// ImportComments imports comment data
func (a *NeonAdapter) ImportComments(data []map[string]interface{}, emailToIDMap map[string]int64) (int, int, error) {
	success := 0
	fail := 0
	objectIDToNewID := make(map[string]int64)

	// Process each comment record individually to handle errors gracefully
	for i, record := range data {
		nick := toString(record["nick"])
		mail := toString(record["mail"])
		comment := toString(record["comment"])
		link := toString(record["link"])
		ua := toString(record["ua"])
		ip := toString(record["ip"])
		url := toString(record["url"])
		status := toString(record["status"])

		// Convert sticky - handle boolean values
		stickyVal := record["sticky"]
		var sticky interface{}
		if b, ok := stickyVal.(bool); ok {
			if b {
				sticky = 1
			} else {
				sticky = 0
			}
		} else if stickyVal != nil {
			sticky = stickyVal
		}

		// Convert like - handle boolean values
		likeVal := record["like"]
		var likeNum interface{}
		if b, ok := likeVal.(bool); ok {
			if b {
				likeNum = 1
			} else {
				likeNum = 0
			}
		} else if likeVal != nil {
			likeNum = likeVal
		}

		insertedAt, _ := parseTime(record["insertedAt"])
		createdAt, _ := parseTime(record["createdAt"])
		updatedAt, _ := parseTime(record["updatedAt"])

		var userID interface{}
		if id, ok := emailToIDMap[mail]; ok {
			userID = id
		}

		// INSERT with 14 standard fields (rid and pid updated separately)
		stmt := "INSERT INTO wl_comment (nick, mail, comment, link, ua, ip, url, status, sticky, \"like\", user_id, insertedAt, createdAt, updatedAt) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id"

		var newID int64
		err := a.db.QueryRow(stmt,
			nick, mail, comment, link, ua, ip, url, status, sticky, likeNum,
			userID, nullTime(insertedAt), nullTime(createdAt), nullTime(updatedAt),
		).Scan(&newID)
		if err != nil {
			// 打印详细的错误信息和失败的数据
			a.errLogger.Printf("导入 Comment 失败 (记录索引 %d): %v", i, err)
			a.errLogger.Printf("  记录数据: %+v", record)
			a.errLogger.Printf("  转换后的值: nick=%s, mail=%s, sticky=%v, like=%v",
				nick, mail, sticky, likeNum)
			fail++
			continue
		}

		success++

		// 建立 objectId → newID 的映射，用于后续 pid/rid 的更新
		// 支持两种可能的 id 字段名：objectId 或 _id
		if oid, ok := record["objectId"].(string); ok {
			objectIDToNewID[oid] = newID
		} else if oid, ok := record["_id"].(string); ok {
			objectIDToNewID[oid] = newID
		}

		if (i+1)%100 == 0 || i == len(data)-1 {
			a.logger.Printf("已处理 Comment %d/%d (成功 %d, 失败 %d)", i+1, len(data), success, fail)
		}
	}

	a.logger.Println("正在更新评论的 pid 和 rid 关系...")
	// 第二轮：根据映射关系更新 pid 和 rid
	pidUpdateCount := 0
	ridUpdateCount := 0
	for i, record := range data {
		// 支持 objectId 或 _id
		oid := toString(record["objectId"])
		if oid == "" {
			oid = toString(record["_id"])
		}
		newID, exists := objectIDToNewID[oid]
		if !exists {
			continue
		}

		// 处理 pid：从 objectId 映射到自增 ID
		pidStr := toString(record["pid"])
		if pidStr != "" && pidStr != "0" {
			if pidNewID, ok := objectIDToNewID[pidStr]; ok {
				_, err := a.db.Exec("UPDATE wl_comment SET pid = $1 WHERE id = $2", pidNewID, newID)
				if err != nil {
					a.errLogger.Printf("更新 Comment pid 失败 (id=%d, pid=%d): %v", newID, pidNewID, err)
				} else {
					pidUpdateCount++
				}
			}
		}

		// 处理 rid：从 objectId 映射到自增 ID
		ridStr := toString(record["rid"])
		if ridStr != "" && ridStr != "0" {
			if ridNewID, ok := objectIDToNewID[ridStr]; ok {
				_, err := a.db.Exec("UPDATE wl_comment SET rid = $1 WHERE id = $2", ridNewID, newID)
				if err != nil {
					a.errLogger.Printf("更新 Comment rid 失败 (id=%d, rid=%d): %v", newID, ridNewID, err)
				} else {
					ridUpdateCount++
				}
			}
		}

		if (i+1)%100 == 0 || i == len(data)-1 {
			a.logger.Printf("已更新 Comment pid/rid %d/%d (pid更新:%d, rid更新:%d)", i+1, len(data), pidUpdateCount, ridUpdateCount)
		}
	}

	return success, fail, nil
}

// ImportCounter imports counter data
func (a *NeonAdapter) ImportCounter(data []map[string]interface{}) (int, int, error) {
	success := 0
	fail := 0

	// 使用批量插入优化性能：每100条记录为一个批次
	batchSize := 100
	for batch := 0; batch < len(data); batch += batchSize {
		end := batch + batchSize
		if end > len(data) {
			end = len(data)
		}

		// 开始事务
		tx, err := a.db.Begin()
		if err != nil {
			a.errLogger.Printf("开始事务失败: %v", err)
			// 降级为逐条插入
			for i := batch; i < end; i++ {
				record := data[i]
				if insertResult := a.insertCounterRecord(record); insertResult {
					success++
				} else {
					fail++
				}
				if (i+1)%100 == 0 || i == len(data)-1 {
					a.logger.Printf("已处理 Counter %d/%d (成功 %d, 失败 %d)", i+1, len(data), success, fail)
				}
			}
			continue
		}

		// 批量插入本批次
		stmt := "INSERT INTO wl_counter (url, time, reaction0, reaction1, reaction2, reaction3, reaction4, reaction5, reaction6, reaction7, reaction8, createdAt, updatedAt) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)"
		for i := batch; i < end; i++ {
			record := data[i]
			url := toString(record["url"])
			timeVal := record["time"]
			reaction0 := record["reaction0"]
			reaction1 := record["reaction1"]
			reaction2 := record["reaction2"]
			reaction3 := record["reaction3"]
			reaction4 := record["reaction4"]
			reaction5 := record["reaction5"]
			reaction6 := record["reaction6"]
			reaction7 := record["reaction7"]
			reaction8 := record["reaction8"]

			createdAt, _ := parseTime(record["createdAt"])
			updatedAt, _ := parseTime(record["updatedAt"])

			_, err := tx.Exec(stmt, url, timeVal, reaction0, reaction1, reaction2, reaction3, reaction4, reaction5, reaction6, reaction7, reaction8, nullTime(createdAt), nullTime(updatedAt))
			if err != nil {
				a.errLogger.Printf("导入 Counter 失败 (记录索引 %d): %v", i, err)
				fail++
			} else {
				success++
			}
		}

		// 提交事务
		if err := tx.Commit(); err != nil {
			a.errLogger.Printf("提交 Counter 事务失败: %v (回滚本批次)", err)
			tx.Rollback()
			// 回滚本批次的成功计数
			fail += (end - batch - fail%batchSize)
			success -= (success - fail - (batch/batchSize)*batchSize)
		}

		if end%100 == 0 || end == len(data) {
			a.logger.Printf("已处理 Counter %d/%d (成功 %d, 失败 %d)", end, len(data), success, fail)
		}
	}

	return success, fail, nil
}

// insertCounterRecord 单条插入Counter记录（用于降级处理）
func (a *NeonAdapter) insertCounterRecord(record map[string]interface{}) bool {
	url := toString(record["url"])
	timeVal := record["time"]
	reaction0 := record["reaction0"]
	reaction1 := record["reaction1"]
	reaction2 := record["reaction2"]
	reaction3 := record["reaction3"]
	reaction4 := record["reaction4"]
	reaction5 := record["reaction5"]
	reaction6 := record["reaction6"]
	reaction7 := record["reaction7"]
	reaction8 := record["reaction8"]

	createdAt, _ := parseTime(record["createdAt"])
	updatedAt, _ := parseTime(record["updatedAt"])

	stmt := "INSERT INTO wl_counter (url, time, reaction0, reaction1, reaction2, reaction3, reaction4, reaction5, reaction6, reaction7, reaction8, createdAt, updatedAt) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)"

	_, err := a.db.Exec(stmt, url, timeVal, reaction0, reaction1, reaction2, reaction3, reaction4, reaction5, reaction6, reaction7, reaction8, nullTime(createdAt), nullTime(updatedAt))
	return err == nil
}

// GetDB returns database connection
func (a *NeonAdapter) GetDB() *sql.DB {
	return a.db
}

// GetDatabaseType returns database type identifier
func (a *NeonAdapter) GetDatabaseType() string {
	return "Neon (PostgreSQL)"
}

// GetLogPrefix returns log file prefix
func (a *NeonAdapter) GetLogPrefix() string {
	return "waline-neon"
}
