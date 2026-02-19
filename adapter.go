package main

import (
	"database/sql"
	"log"
)

// DatabaseAdapter 数据库适配器接口，定义所有数据库实现必须遵循的接口
type DatabaseAdapter interface {
	// SetLogger 设置日志记录器
	SetLoggers(logger *log.Logger, errLogger *log.Logger)

	// Connect 连接到数据库
	Connect() error

	// Close 关闭数据库连接
	Close() error

	// ClearAllTables 清除所有相关表的数据
	ClearAllTables() error

	// ImportUsers 导入用户数据，返回成功数、失败数和 email 到 ID 的映射
	ImportUsers(data []map[string]interface{}) (success int, fail int, emailToIDMap map[string]int64, err error)

	// ImportComments 导入评论数据，使用 emailToIDMap 关联用户ID
	ImportComments(data []map[string]interface{}, emailToIDMap map[string]int64) (success int, fail int, err error)

	// ImportCounter 导入计数器数据
	ImportCounter(data []map[string]interface{}) (success int, fail int, err error)

	// GetDB 返回数据库连接（用于某些特殊操作）
	GetDB() *sql.DB

	// GetDatabaseType 返回数据库类型标识
	GetDatabaseType() string

	// GetLogPrefix 返回日志前缀标识（用于日志文件名等）
	GetLogPrefix() string
}
