# waline-tidb-import

这是一个用于将 Waline 导出 JSON 导入 TiDB（兼容 MySQL 协议）的命令行工具示例实现，使用 Go 语言编写。

基本功能：
- 从 Waline 导出的 `waline.json` 导入 `wl_Comment`、`wl_Counter`、`wl_Users` 表。
- 支持使用 ini 配置文件指定 TiDB 连接信息（参考 `waline-tidb.ini`）。
- 记录日志：`waline-tidb-import.log`（常规）与 `waline-tidb-import-err.log`（错误）。

依赖（需要网络拉取）：
- `github.com/go-sql-driver/mysql` (MySQL/TiDB 驱动)
- `gopkg.in/ini.v1` (INI 配置解析)

安装依赖与构建：
```bash
go get github.com/go-sql-driver/mysql
go get gopkg.in/ini.v1
go build -o waline-tidb-import main.go
```

运行示例：
```bash
# 使用默认文件名 waline.json 与 waline-tidb.ini
./waline-tidb-import

# 指定文件或配置
./waline-tidb-import -f ./waline.json -c ./waline-tidb.ini
```

交叉编译示例：
```bash
# Linux amd64
GOOS=linux GOARCH=amd64 go build -o waline-tidb-import-linux main.go

# Windows
GOOS=windows GOARCH=amd64 go build -o waline-tidb-import.exe main.go

# macOS (默认)
go build -o waline-tidb-import main.go
```

注意事项与常见错误：
- 确保 `waline-tidb.ini` 中 `tidb` 段的数据库、用户、密码正确。
- 如果使用 TLS/CA，工具已支持通过 `waline-tidb.ini` 中设置 `ca` 字段来加载 CA 证书并建立加密连接，示例：
`waline-tidb.ini`:
```ini
[tidb]
host=127.0.0.1
port=4000
user=root
password=123456
database=waline
ca=/path/to/ca.pem
```

