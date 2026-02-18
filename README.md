# Waline → TiDB Importer Tool

一个高效的 Waline 评论系统数据迁移工具，将 Waline 导出的 JSON 数据导入到 TiDB 数据库。使用 Go 语言编写，支持跨平台编译。

## 功能特性

- ✅ **完整数据导入** — 支持导入 Users、Comments、Counter 三个表的所有数据
- ✅ **智能关系映射** — 自动将 Comment 中的 `pid`（父评论）和 `rid`（根评论）从 ObjectID 映射到 TiDB 自增 ID
- ✅ **用户关联** — 通过 email 字段自动关联 Comment 和 User 的对应关系
- ✅ **数据安全** — 导入前自动清除现有数据，支持用户交互确认
- ✅ **事务支持** — 每个表的导入都使用事务保证数据一致性
- ✅ **TLS/CA 支持** — 完整支持 TiDB Server/Serverless 的 TLS 加密连接
- ✅ **详细日志** — 分离的常规日志和错误日志，记录导入过程和统计数据
- ✅ **进度反馈** — 实时输出导入进度（每 100 条或表末记录一次）
- ✅ **跨平台编译** — 支持 Windows、Linux、macOS 和多架构生成可执行文件

## 前置条件

1. **Go 环境** — Go 1.20+ (任意 OS)
2. **TiDB 数据库** — TiDB Server 或 TiDB Serverless（带 CA 证书）
3. **Waline 导出文件** — 导出格式的 `waline.json`
4. **库表结构** — 需提前使用 `waline-tidb.sql` 创建表

## 快速开始

### 1. 安装依赖

```bash
go get github.com/go-sql-driver/mysql
go get gopkg.in/ini.v1
go get github.com/mattn/go-runewidth
```

### 2. 构建可执行文件

```bash
# macOS/Linux
go build -o waline-tidb-import main.go

# Windows
go build -o waline-tidb-import.exe main.go
```

### 3. 配置数据库连接

编辑 `waline-tidb.ini`（参考示例）：

```ini
[tidb]
host=your-tidb-host.com
port=4000
user=root
password=your_password
database=waline
ca=/path/to/ca.pem
```

- `host` — TiDB 服务器地址
- `port` — 连接端口（默认 4000）
- `user` — 数据库用户名
- `password` — 数据库密码
- `database` — 目标数据库名
- `ca` —  TLS 连接的 CA 证书路径（如无法连接，TiDB Serverless 通常需要此项）

### 4. 运行导入

```bash
# 使用默认文件 waline.json 和 waline-tidb.ini
./waline-tidb-import

# 指定文件路径
./waline-tidb-import -f /path/to/waline.json -c /path/to/waline-tidb.ini

# 查看版本
./waline-tidb-import -v

# 查看帮助
./waline-tidb-import -h
```

导入前会提示确认，输入 `y` 确认或其他按键取消。

## 交叉编译

```bash
# Linux amd64
GOOS=linux GOARCH=amd64 go build -o waline-tidb-import-linux main.go

# Linux arm64
GOOS=linux GOARCH=arm64 go build -o waline-tidb-import-arm64 main.go

# Windows amd64
GOOS=windows GOARCH=amd64 go build -o waline-tidb-import.exe main.go

# macOS (Intel)
GOOS=darwin GOARCH=amd64 go build -o waline-tidb-import-darwin-amd64 main.go

# macOS (Apple Silicon)
GOOS=darwin GOARCH=arm64 go build -o waline-tidb-import-darwin-arm64 main.go
```

## 运行日志示例

以下是一次成功的导入运行日志（导入 26 用户、477 条评论、577 条计数器记录）：

```
╔═══════════════════════════════════════════════════════════════════╗
║                    Waline → TiDB Importer Tool                    ║
║                           Version 1.0.0                           ║
║                    Author: elkan1788 (c) 2026                     ║
╚═══════════════════════════════════════════════════════════════════╝
INFO: 2026/02/18 18:55:36 导入文件: /Users/elkan/Downloads/waline-260218.json
INFO: 2026/02/18 18:55:36 配置文件: waline-tidb.ini
INFO: 2026/02/18 18:55:36 已加载 CA 并注册 TLS 名称: tidb_ca
INFO: 2026/02/18 18:55:38 已连接到数据库

INFO: 2026/02/18 18:55:38 === 数据清除提示 ===
INFO: 2026/02/18 18:55:38 为避免数据重复，程序将在导入前清除现有的 Comment、Counter 和 Users 表中的所有数据。
INFO: 2026/02/18 18:55:38 请确认是否继续？(y/n，默认 n)

INFO: 2026/02/18 18:55:40 清除现有数据中...
INFO: 2026/02/18 18:55:40 已清除表 wl_Comment
INFO: 2026/02/18 18:55:41 已清除表 wl_Counter
INFO: 2026/02/18 18:55:42 已清除表 wl_Users
INFO: 2026/02/18 18:55:42 数据清除完成

INFO: 2026/02/18 18:55:42 开始导入 Users，共计 26
INFO: 2026/02/18 18:55:50 已处理 Users 26/26 (成功 26, 失败 0)
INFO: 2026/02/18 18:55:51 Users 导入完成: 成功 26, 失败 0, 耗时 8.585583416s

INFO: 2026/02/18 18:55:51 开始导入 Comment，共计 477
INFO: 2026/02/18 18:56:21 已处理 Comment 100/477 (成功 100, 失败 0)
INFO: 2026/02/18 18:56:50 已处理 Comment 200/477 (成功 200, 失败 0)
INFO: 2026/02/18 18:57:20 已处理 Comment 300/477 (成功 300, 失败 0)
INFO: 2026/02/18 18:57:49 已处理 Comment 400/477 (成功 400, 失败 0)
INFO: 2026/02/18 18:58:12 已处理 Comment 477/477 (成功 477, 失败 0)
INFO: 2026/02/18 18:58:12 Comment 导入完成: 成功 477, 失败 0, 耗时 2m21.514350333s

INFO: 2026/02/18 18:58:12 开始导入 Counter，共计 577
INFO: 2026/02/18 18:58:42 已处理 Counter 100/577 (成功 100, 失败 0)
INFO: 2026/02/18 18:59:12 已处理 Counter 200/577 (成功 200, 失败 0)
INFO: 2026/02/18 18:59:43 已处理 Counter 300/577 (成功 300, 失败 0)
INFO: 2026/02/18 19:00:14 已处理 Counter 400/577 (成功 400, 失败 0)
INFO: 2026/02/18 19:00:44 已处理 Counter 500/577 (成功 500, 失败 0)
INFO: 2026/02/18 19:01:08 已处理 Counter 577/577 (成功 577, 失败 0)
INFO: 2026/02/18 19:01:08 Counter 导入完成: 成功 577, 失败 0, 耗时 2m56.231113125s

INFO: 2026/02/18 19:01:08 导入统计结果:
INFO: 2026/02/18 19:01:08 - Users: 成功 26, 失败 0
INFO: 2026/02/18 19:01:08 - Comment: 成功 477, 失败 0
INFO: 2026/02/18 19:01:08 - Counter: 成功 577, 失败 0
INFO: 2026/02/18 19:01:08 总耗时: 5m26.331725375s
INFO: 2026/02/18 19:01:08 日志: /Users/elkan/GitRepos/waline-tidb/waline-tidb-import.log
INFO: 2026/02/18 19:01:08 错误日志: /Users/elkan/GitRepos/waline-tidb/waline-tidb-import-err.log
```

## 常见问题与解决方案

### Q: 提示 "Connections using insecure transport are prohibited"

**原因**：TiDB Server/Serverless 不允许非 TLS 连接。

**解决方案**：
1. 获取 TiDB 的 CA 证书文件（通常 `ca.pem`）
2. 在 `waline-tidb.ini` 中添加 `ca=/path/to/ca.pem`
3. 重新运行导入

```ini
[tidb]
host=xxx.tidbcloud.com
port=4000
user=root
password=xxx
database=waline
ca=/path/to/tidb/ca.pem
```

### Q: 导入中途失败，下次运行会重复吗?

**答**：否。每次运行前，程序都会清除三个表的全部数据，然后导入。避免重复数据。

### Q: 如何查看详细的错误日志?

查看 `waline-tidb-import-err.log`，包含所有导入失败的详细信息和堆栈。

### Q: 能否不清除就进行增量导入?

当前版本不支持增量导入，每次都清除后全量重新导入。如需增量功能，可修改源码的 `clearExistingData()` 函数或跳过调用。

### Q: Comment 的 `pid` 和 `rid` 是什么?

- `pid`（Parent ID）— 所回复评论的 ID（用于评论回复链）
- `rid`（Reply ID）— 根评论的 ID（用于收集讨论线程）

程序自动将 Waline 的 ObjectID 转换为 TiDB 的自增 ID 进行映射。

## 数据库表结构说明

程序处理三个表：

| 表名 | 说明 | 重要字段 |
|-----|------|--------|
| `wl_Comment` | 评论表 | nick, mail, comment, user_id, pid, rid, status |
| `wl_Counter` | 计数表 | url, time, reaction0, ... |
| `wl_Users` | 用户表 | email, password, type, display_name |

Comment 通过 `user_id` 关联 Users，通过 `pid`/`rid` 关联自己。

## 技术细节

### 依赖库

- `github.com/go-sql-driver/mysql` — MySQL/TiDB 驱动
- `gopkg.in/ini.v1` — INI 配置文件解析
- `github.com/mattn/go-runewidth` — 中文字符显示宽度计算（用于对齐 Banner）

### 导入流程

1. 连接到 TiDB
2. 用户确认（交互式）
3. 清除三个表的全部数据
4. 导入 Users（建立 email->ID 映射）
5. 导入 Comments（使用映射关联 user_id 和 pid/rid）
6. 导入 Counter
7. 输出统计和日志位置

## 许可证

MIT

## 作者

- elkan1788 © 2026
