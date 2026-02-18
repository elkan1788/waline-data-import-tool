package main

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"

	mysql "github.com/go-sql-driver/mysql"
	"gopkg.in/ini.v1"
)

// 程序版本信息
const (
	ToolName    = "Waline → TiDB Importer Tool"
	ToolVersion = "1.0.0"
	Author      = "elkan1788"
	Copyright   = "(c) 2026"
)

// Waline 导出文件顶层结构，简化为只解析 data 部分
type WalineFile struct {
	Data map[string][]map[string]interface{} `json:"data"`
}

func main() {
	// 解析命令行参数
	filePath := flag.String("f", "waline.json", "指定导入的 JSON 文件路径")
	cfgPath := flag.String("c", "waline-tidb.ini", "TiDB 连接配置 ini 文件路径")
	showVersion := flag.Bool("v", false, "显示版本信息")
	showHelp := flag.Bool("h", false, "显示帮助信息")
	flag.Parse()

	if *showHelp {
		flag.Usage()
		return
	}
	if *showVersion {
		fmt.Printf("%s %s\n", ToolName, ToolVersion)
		return
	}

	// 创建日志文件
	logFile, err := os.OpenFile("waline-tidb-import.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Println("打开主日志失败:", err)
		os.Exit(1)
	}
	defer logFile.Close()
	errFile, err := os.OpenFile("waline-tidb-import-err.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Println("打开错误日志失败:", err)
		os.Exit(1)
	}
	defer errFile.Close()

	logger := log.New(io.MultiWriter(os.Stdout, logFile), "INFO: ", log.LstdFlags)
	errLogger := log.New(io.MultiWriter(errFile), "ERR: ", log.LstdFlags|log.Lshortfile)

	// 输出工具信息和美观的日志头（已对齐、并使用更符合功能的名称）
	// 使用无前缀的原始输出保证对齐，不被 logger 的前缀打断
	printBannerRaw(logFile)
	logger.Printf("导入文件: %s", *filePath)
	logger.Printf("配置文件: %s", *cfgPath)

	// 读取 ini 并建立 DB 连接
	cfg, err := ini.Load(*cfgPath)
	if err != nil {
		errLogger.Println("读取配置文件失败:", err)
		os.Exit(1)
	}
	section := cfg.Section("tidb")
	host := section.Key("host").MustString("127.0.0.1")
	port := section.Key("port").MustString("4000")
	user := section.Key("user").MustString("root")
	password := section.Key("password").MustString("")
	database := section.Key("database").MustString("waline")

	// 如果配置了 CA 则加载并注册 TLS 配置，驱动使用注册的 tls 名称
	caPath := section.Key("ca").MustString("")
	tlsName := ""
	if caPath != "" {
		// 读取 CA 证书并加入根证书池
		caPem, err := os.ReadFile(caPath)
		if err != nil {
			errLogger.Println("读取 CA 文件失败:", err)
			logger.Println("ERROR: 无法读取配置的 CA 文件:", caPath)
			logger.Println("请检查 `waline-tidb.ini` 中的 `ca` 路径是否存在且可读，或删除该字段以使用非 TLS 连接（若服务器允许）。")
			os.Exit(1)
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(caPem) {
			errLogger.Println("将 CA 添加到证书池失败")
			os.Exit(1)
		}
		cfgTls := &tls.Config{RootCAs: roots}
		tlsName = "tidb_ca"
		if err := mysql.RegisterTLSConfig(tlsName, cfgTls); err != nil {
			errLogger.Println("注册 TLS 配置失败:", err)
			os.Exit(1)
		}
		logger.Printf("已加载 CA 并注册 TLS 名称: %s", tlsName)
	}

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=true&loc=Local", user, password, host, port, database)
	if tlsName != "" {
		dsn = dsn + fmt.Sprintf("&tls=%s", tlsName)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		errLogger.Println("打开数据库失败:", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		// 记录详细错误到错误日志
		errLogger.Println("数据库连接失败:", err)
		// 如果是因为不安全传输被拒绝，给出更明确的提示
		if containsIgnoreCase(err.Error(), "insecure transport") || containsIgnoreCase(err.Error(), "connections using insecure transport") {
			logger.Println("ERROR: 连接被服务器拒绝（不允许不安全传输）。请在 `waline-tidb.ini` 的 `[tidb]` 段中配置 `ca` 字段并指向 PEM 格式的 CA 文件，然后重试。")
			logger.Println("参考文档: https://docs.pingcap.com/tidbcloud/secure-connections-to-serverless-tier-clusters")
		} else {
			logger.Println("数据库连接失败，请检查配置与网络：", err)
		}
		os.Exit(1)
	}
	logger.Println("已连接到数据库")

	// 显示数据清除提示并等待用户确认
	logger.Println("")
	logger.Println("=== 数据清除提示 ===")
	logger.Println("为避免数据重复，程序将在导入前清除现有的 Comment、Counter 和 Users 表中的所有数据。")
	logger.Println("请确认是否继续？(y/n，默认 n)")
	if !confirmUser() {
		logger.Println("用户取消导入，程序退出。")
		os.Exit(0)
	}

	// 清除现有数据
	logger.Println("")
	logger.Println("清除现有数据中...")
	if err := clearExistingData(db, logger, errLogger); err != nil {
		errLogger.Println("清除数据失败:", err)
		logger.Println("ERROR: 清除数据失败，程序退出:", err)
		os.Exit(1)
	}
	logger.Println("数据清除完成")
	logger.Println("")

	// 读取 JSON 文件
	f, err := os.Open(*filePath)
	if err != nil {
		errLogger.Println("打开 JSON 文件失败:", err)
		os.Exit(1)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	var wf WalineFile
	if err := dec.Decode(&wf); err != nil {
		errLogger.Println("解析 JSON 失败:", err)
		os.Exit(1)
	}

	startAll := time.Now()
	summary := make(map[string]map[string]int)

	// 先处理 Users 表（建立 email 到 ID 的映射，供后续 Comment 导入使用）
	var emailToIDMap map[string]int64
	if arr, ok := wf.Data["Users"]; ok {
		logger.Println("开始导入 Users，共计", len(arr))
		t0 := time.Now()
		success, fail, m := importUsers(db, arr, logger, errLogger)
		emailToIDMap = m
		dt := time.Since(t0)
		logger.Printf("Users 导入完成: 成功 %d, 失败 %d, 耗时 %s", success, fail, dt)
		summary["Users"] = map[string]int{"success": success, "fail": fail}
	}

	// 处理 Comment 表（使用 Users 导入得到的 emailToIDMap）
	if arr, ok := wf.Data["Comment"]; ok {
		logger.Println("开始导入 Comment，共计", len(arr))
		t0 := time.Now()
		success, fail := importComments(db, arr, emailToIDMap, logger, errLogger)
		dt := time.Since(t0)
		logger.Printf("Comment 导入完成: 成功 %d, 失败 %d, 耗时 %s", success, fail, dt)
		summary["Comment"] = map[string]int{"success": success, "fail": fail}
	}

	// 处理 Counter 表
	if arr, ok := wf.Data["Counter"]; ok {
		logger.Println("开始导入 Counter，共计", len(arr))
		t0 := time.Now()
		success, fail := importCounter(db, arr, logger, errLogger)
		dt := time.Since(t0)
		logger.Printf("Counter 导入完成: 成功 %d, 失败 %d, 耗时 %s", success, fail, dt)
		summary["Counter"] = map[string]int{"success": success, "fail": fail}
	}

	totalDuration := time.Since(startAll)
	logger.Println("导入统计结果:")
	for k, v := range summary {
		logger.Printf("- %s: 成功 %d, 失败 %d", k, v["success"], v["fail"])
	}
	logger.Printf("总耗时: %s", totalDuration)

	// 告知日志保存位置
	absLog, _ := filepath.Abs("waline-tidb-import.log")
	absErrLog, _ := filepath.Abs("waline-tidb-import-err.log")
	logger.Printf("日志: %s", absLog)
	logger.Printf("错误日志: %s", absErrLog)
}

// 将任意值尝试转换为字符串
func toString(v interface{}) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// 打印漂亮的日志头信息
// printBannerRaw 将 banner 原样写到 stdout 和主日志文件，避免 logger 前缀导致对齐错位
func printBannerRaw(logFile *os.File) {
	// 动态生成 banner，使用常量变量以便于维护
	contents := []string{
		ToolName,
		"Version " + ToolVersion,
		"Author: " + Author + " " + Copyright,
	}
	// 计算内容显示宽度（考虑中文等宽字符）
	maxContentWidth := 0
	for _, c := range contents {
		w := runewidth.StringWidth(c)
		if w > maxContentWidth {
			maxContentWidth = w
		}
	}
	// 给两侧各留 40 个空格的内边距
	innerWidth := maxContentWidth + 40
	top := "╔" + strings.Repeat("═", innerWidth) + "╗"
	bottom := "╚" + strings.Repeat("═", innerWidth) + "╝"

	center := func(s string) string {
		w := runewidth.StringWidth(s)
		pad := innerWidth - w
		if pad <= 0 {
			return s
		}
		left := pad / 2
		right := pad - left
		return strings.Repeat(" ", left) + s + strings.Repeat(" ", right)
	}

	lines := []string{
		top,
		"║" + center(contents[0]) + "║",
		"║" + center(contents[1]) + "║",
		"║" + center(contents[2]) + "║",
		bottom,
	}
	for _, line := range lines {
		fmt.Fprintln(os.Stdout, line)
		logFile.WriteString(line + "\n")
	}
}

// 辅助：忽略大小写判断子串
func containsIgnoreCase(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// 解析时间字符串，尝试多个格式
func parseTime(s interface{}) (time.Time, error) {
	if s == nil {
		return time.Time{}, nil
	}
	ss := toString(s)
	if ss == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, ss); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, ss); err == nil {
		return t, nil
	}
	// 尝试去掉多余的毫秒
	if len(ss) > 0 {
		if t, err := time.Parse("2006-01-02T15:04:05.000Z", ss); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("无法解析时间: %s", ss)
}

// 导入 Comment
func importComments(db *sql.DB, arr []map[string]interface{}, emailToIDMap map[string]int64, logger, errLogger *log.Logger) (int, int) {
	// 使用事务提高一致性
	tx, err := db.Begin()
	if err != nil {
		errLogger.Println("开始 Comment 事务失败:", err)
		return 0, len(arr)
	}
	stmt, err := tx.Prepare(`INSERT INTO wl_Comment (nick, ip, mail, ua, insertedat, link, comment, url, createdat, updatedat, pid, rid, status, user_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		errLogger.Println("准备 Comment 插入语句失败:", err)
		tx.Rollback()
		return 0, len(arr)
	}
	defer stmt.Close()

	// 建立 objectId 到自增 ID 的映射
	objectIdToID := make(map[string]int64)
	success := 0
	fail := 0
	total := len(arr)

	for i, item := range arr {
		nick := toString(item["nick"])
		ip := toString(item["ip"])
		mail := toString(item["mail"])
		ua := toString(item["ua"])
		insertedAt, _ := parseTime(item["insertedAt"]) // 可为空
		link := toString(item["link"])
		comment := toString(item["comment"])
		url := toString(item["url"])
		createdAt, _ := parseTime(item["createdAt"])
		updatedAt, _ := parseTime(item["updatedAt"])

		// 处理 pid 和 rid：从 objectId 映射到自增 ID
		var pidVal interface{}
		var ridVal interface{}
		pidStr := toString(item["pid"])
		ridStr := toString(item["rid"])

		if pidStr != "" {
			if id, ok := objectIdToID[pidStr]; ok {
				pidVal = id
			} else {
				// 如果映射不存在，记录警告但继续（暂时设为 nil）
				errLogger.Printf("Comment 第 %d 条的 pid '%s' 在之前数据中未找到，设为 NULL", i, pidStr)
				pidVal = nil
			}
		} else {
			pidVal = nil
		}

		if ridStr != "" {
			if id, ok := objectIdToID[ridStr]; ok {
				ridVal = id
			} else {
				errLogger.Printf("Comment 第 %d 条的 rid '%s' 在之前数据中未找到，设为 NULL", i, ridStr)
				ridVal = nil
			}
		} else {
			ridVal = nil
		}

		status := toString(item["status"])
		// 通过 mail 字段查找对应的 user_id
		var userIDVal interface{}
		if mail != "" {
			if id, ok := emailToIDMap[mail]; ok {
				userIDVal = id
			} else {
				// 如果 emailToIDMap 中未找到，设为 nil
				userIDVal = nil
			}
		} else {
			userIDVal = nil
		}

		// 插入并获取自增 ID
		result, err := stmt.Exec(nick, ip, mail, ua, nullTime(insertedAt), link, comment, url, nullTime(createdAt), nullTime(updatedAt), pidVal, ridVal, status, userIDVal)
		if err != nil {
			errLogger.Printf("插入 Comment 第 %d 条失败: %v; 数据: %v", i, err, item)
			fail++
		} else {
			success++
			// 获取插入的自增 ID 并建立映射
			if lastID, err := result.LastInsertId(); err == nil {
				objectId := toString(item["objectId"])
				objectIdToID[objectId] = lastID
			}
		}
		// 每 100 条输出一次进度
		if (i+1)%100 == 0 || i+1 == total {
			logger.Printf("已处理 Comment %d/%d (成功 %d, 失败 %d)", i+1, total, success, fail)
		}
	}
	if err := tx.Commit(); err != nil {
		errLogger.Println("提交 Comment 事务失败:", err)
		return success, fail
	}
	return success, fail
}

// 导入 Counter
func importCounter(db *sql.DB, arr []map[string]interface{}, logger, errLogger *log.Logger) (int, int) {
	tx, err := db.Begin()
	if err != nil {
		errLogger.Println("开始 Counter 事务失败:", err)
		return 0, len(arr)
	}
	stmt, err := tx.Prepare(`INSERT INTO wl_Counter (time, reaction0, url, createdAt, updatedAt) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		errLogger.Println("准备 Counter 插入语句失败:", err)
		tx.Rollback()
		return 0, len(arr)
	}
	defer stmt.Close()
	success := 0
	fail := 0
	total := len(arr)
	for i, item := range arr {
		timeVal := int64(0)
		if v, ok := item["time"]; ok {
			switch t := v.(type) {
			case float64:
				timeVal = int64(t)
			}
		}
		reaction0 := int64(0)
		if v, ok := item["reaction0"]; ok {
			switch t := v.(type) {
			case float64:
				reaction0 = int64(t)
			}
		}
		url := toString(item["url"])
		createdAt, _ := parseTime(item["createdAt"])
		updatedAt, _ := parseTime(item["updatedAt"])

		if _, err := stmt.Exec(timeVal, reaction0, url, nullTime(createdAt), nullTime(updatedAt)); err != nil {
			errLogger.Printf("插入 Counter 第 %d 条失败: %v; 数据: %v", i, err, item)
			fail++
		} else {
			success++
		}
		if (i+1)%100 == 0 || i+1 == total {
			logger.Printf("已处理 Counter %d/%d (成功 %d, 失败 %d)", i+1, total, success, fail)
		}
	}
	if err := tx.Commit(); err != nil {
		errLogger.Println("提交 Counter 事务失败:", err)
		return success, fail
	}
	return success, fail
}

// 导入 Users，返回成功数、失败数和 email->id 的映射
func importUsers(db *sql.DB, arr []map[string]interface{}, logger, errLogger *log.Logger) (int, int, map[string]int64) {
	emailToIDMap := make(map[string]int64)
	tx, err := db.Begin()
	if err != nil {
		errLogger.Println("开始 Users 事务失败:", err)
		return 0, len(arr), emailToIDMap
	}
	stmt, err := tx.Prepare(`INSERT INTO wl_Users (display_name, email, password, type, label, url, createdat, updatedat) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		errLogger.Println("准备 Users 插入语句失败:", err)
		tx.Rollback()
		return 0, len(arr), emailToIDMap
	}
	defer stmt.Close()
	success := 0
	fail := 0
	total := len(arr)
	for i, item := range arr {
		display := toString(item["display_name"])
		email := toString(item["email"])
		password := toString(item["password"])
		typ := toString(item["type"])
		label := toString(item["label"])
		url := toString(item["url"])
		createdAt, _ := parseTime(item["createdAt"])
		updatedAt, _ := parseTime(item["updatedAt"])

		result, err := stmt.Exec(display, email, password, typ, label, url, nullTime(createdAt), nullTime(updatedAt))
		if err != nil {
			errLogger.Printf("插入 Users 第 %d 条失败: %v; 数据: %v", i, err, item)
			fail++
		} else {
			success++
			// 获取插入的自增 ID 并建立 email->id 映射
			if lastID, err := result.LastInsertId(); err == nil {
				emailToIDMap[email] = lastID
			}
		}
		if (i+1)%100 == 0 || i+1 == total {
			logger.Printf("已处理 Users %d/%d (成功 %d, 失败 %d)", i+1, total, success, fail)
		}
	}
	if err := tx.Commit(); err != nil {
		errLogger.Println("提交 Users 事务失败:", err)
		return success, fail, emailToIDMap
	}
	return success, fail, emailToIDMap
}

// nullTime 如果 t.IsZero 返回当前时间否则返回 t
func nullTime(t time.Time) interface{} {
	if t.IsZero() {
		return time.Now()
	}
	return t
}

// clearExistingData 清除 Comment、Counter 和 Users 表中的所有数据，避免重复导入
func clearExistingData(db *sql.DB, logger, errLogger *log.Logger) error {
	tables := []string{"wl_Comment", "wl_Counter", "wl_Users"}
	for _, table := range tables {
		// 使用 TRUNCATE 清除数据（更高效），需要先禁用外键检查
		if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=0"); err != nil {
			errLogger.Printf("禁用外键检查失败（表 %s）: %v", table, err)
			return err
		}
		if _, err := db.Exec(fmt.Sprintf("TRUNCATE TABLE %s", table)); err != nil {
			errLogger.Printf("清除表 %s 失败: %v", table, err)
			return err
		}
		logger.Printf("已清除表 %s", table)
	}
	// 重新启用外键检查
	if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=1"); err != nil {
		errLogger.Println("重新启用外键检查失败:", err)
		return err
	}
	return nil
}

// confirmUser 从标准输入读取用户确认（y/n）
func confirmUser() bool {
	fmt.Print("请输入 y 确认或按其他键取消: ")
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))
	return input == "y" || input == "yes"
}
