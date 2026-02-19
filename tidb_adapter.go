package main

import (
	"database/sql"
	"log"

	"fmt"
)

// TiDBAdapter TiDB 数据库适配器实现
type TiDBAdapter struct {
	host     string
	port     string
	user     string
	password string
	database string
	tlsName  string

	db        *sql.DB
	logger    *log.Logger
	errLogger *log.Logger
}

// NewTiDBAdapter creates a new TiDB adapter instance
func NewTiDBAdapter(host, port, user, password, database, tlsName string) *TiDBAdapter {
	return &TiDBAdapter{
		host:     host,
		port:     port,
		user:     user,
		password: password,
		database: database,
		tlsName:  tlsName,
	}
}

// SetLoggers sets the loggers
func (a *TiDBAdapter) SetLoggers(logger *log.Logger, errLogger *log.Logger) {
	a.logger = logger
	a.errLogger = errLogger
}

// Connect connects to TiDB database
func (a *TiDBAdapter) Connect() error {
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=true&loc=Local",
		a.user, a.password, a.host, a.port, a.database)
	if a.tlsName != "" {
		dsn = dsn + fmt.Sprintf("&tls=%s", a.tlsName)
	}

	var err error
	a.db, err = sql.Open("mysql", dsn)
	if err != nil {
		// 记录隐藏密码的连接字符串用于调试
		sanitized := fmt.Sprintf("%s:******@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=true&loc=Local",
			a.user, a.host, a.port, a.database)
		if a.tlsName != "" {
			sanitized = sanitized + fmt.Sprintf("&tls=%s", a.tlsName)
		}
		a.errLogger.Printf("TiDB connection string (sanitized): %s", sanitized)
		return err
	}

	if err := a.db.Ping(); err != nil {
		// 记录隐藏密码的连接字符串用于调试
		sanitized := fmt.Sprintf("%s:******@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=true&loc=Local",
			a.user, a.host, a.port, a.database)
		if a.tlsName != "" {
			sanitized = sanitized + fmt.Sprintf("&tls=%s", a.tlsName)
		}
		a.errLogger.Printf("TiDB connection string (sanitized): %s", sanitized)
		return err
	}

	return nil
}

// Close closes database connection
func (a *TiDBAdapter) Close() error {
	if a.db != nil {
		return a.db.Close()
	}
	return nil
}

// ClearAllTables clears all tables
func (a *TiDBAdapter) ClearAllTables() error {
	tables := []string{"wl_Comment", "wl_Counter", "wl_Users"}

	// Disable foreign key checks
	if _, err := a.db.Exec("SET FOREIGN_KEY_CHECKS=0"); err != nil {
		return err
	}
	defer a.db.Exec("SET FOREIGN_KEY_CHECKS=1")

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, table := range tables {
		if _, err := tx.Exec("TRUNCATE TABLE " + table); err != nil {
			return err
		}
		a.logger.Printf("已清除表 %s", table)
	}

	return tx.Commit()
}

// ImportUsers imports user data
func (a *TiDBAdapter) ImportUsers(data []map[string]interface{}) (int, int, map[string]int64, error) {
	success := 0
	fail := 0
	emailToIDMap := make(map[string]int64)

	tx, err := a.db.Begin()
	if err != nil {
		return 0, 0, emailToIDMap, err
	}
	defer tx.Rollback()

	for i, record := range data {
		email := toString(record["email"])
		displayName := toString(record["display_name"])
		password := toString(record["password"])
		typeVal := toString(record["type"])
		label := toString(record["label"])
		url := toString(record["url"])
		avatar := toString(record["avatar"])

		stmt := "INSERT INTO wl_Users (email, display_name, password, type, label, url, avatar) VALUES (?, ?, ?, ?, ?, ?, ?)"

		result, err := tx.Exec(stmt, email, displayName, password, typeVal, label, url, avatar)
		if err != nil {
			a.errLogger.Printf("导入 User 失败: %v", err)
			fail++
		} else {
			id, _ := result.LastInsertId()
			emailToIDMap[email] = id
			success++

			if (i+1)%100 == 0 || i == len(data)-1 {
				a.logger.Printf("已处理 Users %d/%d (成功 %d, 失败 %d)", i+1, len(data), success, fail)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, emailToIDMap, err
	}

	return success, fail, emailToIDMap, nil
}

// ImportComments imports comment data
func (a *TiDBAdapter) ImportComments(data []map[string]interface{}, emailToIDMap map[string]int64) (int, int, error) {
	success := 0
	fail := 0

	tx, err := a.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	objectIDToNewID := make(map[string]int64)

	for i, record := range data {
		nick := toString(record["nick"])
		mail := toString(record["mail"])
		comment := toString(record["comment"])
		link := toString(record["link"])
		ua := toString(record["ua"])
		ip := toString(record["ip"])
		url := toString(record["url"])
		status := toString(record["status"])
		sticky := record["sticky"]
		likeVal := record["like"]

		insertedAt, _ := parseTime(record["insertedAt"])
		createdAt, _ := parseTime(record["createdAt"])
		updatedAt, _ := parseTime(record["updatedAt"])

		var userID interface{}
		if id, ok := emailToIDMap[mail]; ok {
			userID = id
		}

		stmt := "INSERT INTO wl_Comment (nick, mail, comment, link, ua, ip, url, status, sticky, `like`, user_id, insertedAt, createdAt, updatedAt) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"

		result, err := tx.Exec(stmt, nick, mail, comment, link, ua, ip, url, status, sticky, likeVal, userID, nullTime(insertedAt), nullTime(createdAt), nullTime(updatedAt))
		if err != nil {
			a.errLogger.Printf("导入 Comment 失败: %v", err)
			fail++
			continue
		}

		newID, _ := result.LastInsertId()
		success++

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
				_, err := tx.Exec("UPDATE wl_Comment SET pid = ? WHERE id = ?", pidNewID, newID)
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
				_, err := tx.Exec("UPDATE wl_Comment SET rid = ? WHERE id = ?", ridNewID, newID)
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

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}

	return success, fail, nil
}

// ImportCounter imports counter data
func (a *TiDBAdapter) ImportCounter(data []map[string]interface{}) (int, int, error) {
	success := 0
	fail := 0

	tx, err := a.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	for i, record := range data {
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

		stmt := "INSERT INTO wl_Counter (url, time, reaction0, reaction1, reaction2, reaction3, reaction4, reaction5, reaction6, reaction7, reaction8, createdAt, updatedAt) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"

		_, err := tx.Exec(stmt, url, timeVal, reaction0, reaction1, reaction2, reaction3, reaction4, reaction5, reaction6, reaction7, reaction8, nullTime(createdAt), nullTime(updatedAt))
		if err != nil {
			a.errLogger.Printf("导入 Counter 失败: %v", err)
			fail++
		} else {
			success++

			if (i+1)%100 == 0 || i == len(data)-1 {
				a.logger.Printf("已处理 Counter %d/%d (成功 %d, 失败 %d)", i+1, len(data), success, fail)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}

	return success, fail, nil
}

// GetDB returns database connection
func (a *TiDBAdapter) GetDB() *sql.DB {
	return a.db
}

// GetDatabaseType returns database type identifier
func (a *TiDBAdapter) GetDatabaseType() string {
	return "TiDB"
}

// GetLogPrefix returns log file prefix
func (a *TiDBAdapter) GetLogPrefix() string {
	return "waline-tidb"
}
