package main

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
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
	"gopkg.in/ini.v1"

	mysql "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
)

// 程序版本信息
const (
	ToolName    = "Waline Data Import Tool"
	ToolVersion = "2.0.0"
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
	cfgPath := flag.String("c", "waline-tidb.ini", "数据库连接配置 ini 文件路径（支持 TiDB 和 Neon）")
	dbType := flag.String("d", "", "数据库类型: tidb 或 neon（为空则自动识别）")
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

	// 读取 ini 配置文件
	cfg, err := ini.Load(*cfgPath)
	if err != nil {
		fmt.Printf("ERROR: 读取配置文件失败: %v\n", err)
		os.Exit(1)
	}

	// 自动识别或使用指定的数据库类型
	detectedDBType := ""
	if *dbType != "" {
		detectedDBType = strings.ToLower(*dbType)
	} else {
		// 根据 section 名称自动识别
		if cfg.HasSection("tidb") {
			detectedDBType = "tidb"
		} else if cfg.HasSection("neon") {
			detectedDBType = "neon"
		}
	}

	if detectedDBType == "" {
		fmt.Println("ERROR: 未能识别数据库类型")
		fmt.Println("请确保配置文件中有 [tidb] 或 [neon] section，或使用 -d 参数指定")
		os.Exit(1)
	}

	// 根据数据库类型创建相应适配器
	var adapter DatabaseAdapter
	logPrefix := ""

	if detectedDBType == "tidb" {
		adapter = createTiDBAdapter(cfg)
		logPrefix = "waline-tidb"
	} else if detectedDBType == "neon" {
		adapter = createNeonAdapter(cfg)
		logPrefix = "waline-neon"
	}

	if adapter == nil {
		fmt.Println("ERROR: 无法创建数据库适配器")
		os.Exit(1)
	}

	// 创建日志文件
	logFile, err := os.OpenFile(logPrefix+"-import.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Println("打开主日志失败:", err)
		os.Exit(1)
	}
	defer logFile.Close()

	errFile, err := os.OpenFile(logPrefix+"-import-err.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Println("打开错误日志失败:", err)
		os.Exit(1)
	}
	defer errFile.Close()

	logger := log.New(io.MultiWriter(os.Stdout, logFile), "INFO: ", log.LstdFlags)
	errLogger := log.New(io.MultiWriter(errFile), "ERR: ", log.LstdFlags|log.Lshortfile)

	// 设置适配器的日志记录器
	adapter.SetLoggers(logger, errLogger)

	// 输出工具信息和美观的日志头
	printBannerRaw(logFile)
	logger.Printf("数据库类型: %s", adapter.GetDatabaseType())
	logger.Printf("导入文件: %s", *filePath)
	logger.Printf("配置文件: %s", *cfgPath)

	// 连接到数据库
	if err := adapter.Connect(); err != nil {
		errLogger.Println("连接数据库失败:", err)

		if adapter.GetDatabaseType() == "TiDB" &&
			(containsIgnoreCase(err.Error(), "insecure transport") || containsIgnoreCase(err.Error(), "connections using insecure transport")) {
			logger.Println("ERROR: 连接被服务器拒绝（不允许不安全传输）。请在配置文件的 [tidb] 段中配置 `ca` 字段并指向 PEM 格式的 CA 文件，然后重试。")
			logger.Println("参考文档: https://docs.pingcap.com/tidbcloud/secure-connections-to-serverless-tier-clusters")
		} else {
			logger.Printf("ERROR: 数据库连接失败，请检查配置与网络: %v", err)
		}
		os.Exit(1)
	}
	defer adapter.Close()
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
	if err := adapter.ClearAllTables(); err != nil {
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
		logger.Printf("开始导入 Users，共计 %d", len(arr))
		t0 := time.Now()
		success, fail, m, err := adapter.ImportUsers(arr)
		if err != nil {
			errLogger.Println("导入 Users 失败:", err)
		}
		emailToIDMap = m
		dt := time.Since(t0)
		logger.Printf("Users 导入完成: 成功 %d, 失败 %d, 耗时 %s", success, fail, dt)
		summary["Users"] = map[string]int{"success": success, "fail": fail}
	}

	// 处理 Comment 表（使用 Users 导入得到的 emailToIDMap）
	if arr, ok := wf.Data["Comment"]; ok {
		logger.Printf("开始导入 Comment，共计 %d", len(arr))
		t0 := time.Now()
		success, fail, err := adapter.ImportComments(arr, emailToIDMap)
		if err != nil {
			errLogger.Println("导入 Comment 失败:", err)
		}
		dt := time.Since(t0)
		logger.Printf("Comment 导入完成: 成功 %d, 失败 %d, 耗时 %s", success, fail, dt)
		summary["Comment"] = map[string]int{"success": success, "fail": fail}
	}

	// 处理 Counter 表
	if arr, ok := wf.Data["Counter"]; ok {
		logger.Printf("开始导入 Counter，共计 %d", len(arr))
		t0 := time.Now()
		success, fail, err := adapter.ImportCounter(arr)
		if err != nil {
			errLogger.Println("导入 Counter 失败:", err)
		}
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
	absLog, _ := filepath.Abs(logPrefix + "-import.log")
	absErrLog, _ := filepath.Abs(logPrefix + "-import-err.log")
	logger.Printf("日志: %s", absLog)
	logger.Printf("错误日志: %s", absErrLog)
}

// 创建 TiDB 适配器
func createTiDBAdapter(cfg *ini.File) DatabaseAdapter {
	section := cfg.Section("tidb")
	host := section.Key("host").MustString("127.0.0.1")
	port := section.Key("port").MustString("4000")
	user := section.Key("user").MustString("root")
	password := section.Key("password").MustString("")
	database := section.Key("database").MustString("waline")

	// 如果配置了 CA，加载并注册 TLS 配置
	caPath := section.Key("ca").MustString("")
	tlsName := ""
	if caPath != "" {
		caPem, err := os.ReadFile(caPath)
		if err != nil {
			fmt.Println("ERROR: 无法读取配置的 CA 文件:", caPath)
			fmt.Println("请检查路径是否存在且可读，或删除该字段以使用非 TLS 连接。")
			return nil
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(caPem) {
			fmt.Println("ERROR: 将 CA 添加到证书池失败")
			return nil
		}
		cfgTls := &tls.Config{RootCAs: roots}
		tlsName = "tidb_ca"
		if err := mysql.RegisterTLSConfig(tlsName, cfgTls); err != nil {
			fmt.Println("ERROR: 注册 TLS 配置失败:", err)
			return nil
		}
	}

	return NewTiDBAdapter(host, port, user, password, database, tlsName)
}

// 创建 Neon 适配器
func createNeonAdapter(cfg *ini.File) DatabaseAdapter {
	section := cfg.Section("neon")
	host := section.Key("host").MustString("localhost")
	port := section.Key("port").MustString("5432")
	user := section.Key("user").MustString("postgres")
	password := section.Key("password").MustString("")
	database := section.Key("database").MustString("neondb")
	sslMode := section.Key("sslmode").MustString("require")

	return NewNeonAdapter(host, port, user, password, database, sslMode)
}

// 打印漂亮的日志头信息
func printBannerRaw(logFile *os.File) {
	contents := []string{
		ToolName,
		"Version " + ToolVersion,
		"Author: " + Author + " " + Copyright,
	}
	maxContentWidth := 0
	for _, c := range contents {
		w := runewidth.StringWidth(c)
		if w > maxContentWidth {
			maxContentWidth = w
		}
	}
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

// nullTime 如果 t.IsZero 返回当前时间，否则返回 t
func nullTime(t time.Time) interface{} {
	if t.IsZero() {
		return time.Now()
	}
	return t
}

// confirmUser 从标准输入读取用户确认（y/n）
func confirmUser() bool {
	fmt.Print("请输入 y 确认或按其他键取消: ")
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))
	return input == "y" || input == "yes"
}
