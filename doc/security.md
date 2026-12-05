---
title: 安全相关（SQL 注入防护）
description: 参数化查询、标识符引用、原始 SQL 接口边界及升级兼容性说明。
order: 8
category: 安全
---

# 安全相关（SQL 注入防护）

## 核心原则

Gorose Pro 将 **SQL 值** 与 **SQL 标识符** 分开处理：

- 查询值通过 `database/sql` 的占位符和独立参数传入，不能拼接到 SQL 文本中。
- 表名、字段名不能使用值占位符。MySQL 构造器会对它们加反引号，并转义标识符内部的反引号。
- 标识符来自用户输入时，仍应使用白名单限定允许的表名、字段名和排序方向。安全引用只能防止突破标识符边界，不能阻止用户访问其权限之外的数据。

库调用的是 `Query`/`Exec`，不承诺固定的 prepare 协议行为；是否由驱动启用服务端预处理取决于驱动和配置。

## 1. 值使用占位符

**危险：**

```go
db.Query("SELECT * FROM users WHERE name=" + name)
```

**安全：**

```go
db.Query("SELECT * FROM users WHERE name=?", name)
```

结构化查询同样应把值作为参数传入：

```go
db.Table("users").Where("name", name).First()
db.Table("users").Where("age", ">", 18).Where("id", []interface{}{1, 2}).Get()
db.Table("users").Data(gorose.Data{"name": name}).Where("id", id).Update()
```

`WhereNull`、`WhereNotNull`、`OrWhereNull`、`OrWhereNotNull` 只接收字段名，字段会自动引用：

```go
db.Table("users").WhereNull("deleted_at").Get()
```

## 2. 标识符必须可信或白名单化

字段名、map 的键和表名会进入 SQL 标识符位置，不能当作普通绑定值。推荐从固定白名单选择：

```go
allowedSorts := map[string]string{
	"newest": "created_at DESC",
	"oldest": "created_at ASC",
}
sort, ok := allowedSorts[userInput]
if !ok {
	return errors.New("不支持的排序方式")
}
db.Table("users").Order(sort).Get()
```

结构化 Join 会引用表名、别名和字段：

```go
db.Table("users").
	Join("profiles p", "p.uid", "=", "p.user_id").
	Get()
```

`Increment`/`Decrement` 的字段必须是合法标识符，步长必须是有限数值，运算符只能是 `+` 或 `-`：

```go
db.Table("users").Where("id", id).Increment("login_count", 1)
db.Table("users").Where("id", id).Decrement("credits", "2")
```

## 3. 以下字符串接口会原样进入 SQL

以下接口用于显式表达 SQL 片段，**只允许传入开发者可控的常量或经过严格白名单的片段**。占位符参数不能保护 SQL 字符串本身。`BuildSql` 会对这些片段做注入边界校验：注释、分号、反斜杠、不匹配的括号和堆叠语句关键字会直接报错；`Fields`、`Group`、`Order` 中可识别的字段名会自动加引号，`Order` 方向只接受 `asc`/`desc`：

- `Query`、`Execute` 的 SQL 文本。
- 单字符串形式的 `Where`、`OrWhere`、`SubWhere` 条件。
- 字符串形式的 `Data`。
- `Fields`、`AddFields`、`Order`、`Group`、`Having` 的字符串内容。
- 单参数 `Join`，以及两参数 `Join` 中的第二个原始 ON 条件。
- `SubQuery` 的 SQL 主体；其 alias 会被自动引用。

**危险示例：**

```go
db.Where("name=" + name)
db.Order(request.Query("order"))
db.Group(request.Query("group"))
db.Having("COUNT(*) > " + request.Query("count"))
db.Join("profiles", "p.uid=" + id)
```

这些字符串可能包含函数、运算符或完整表达式，框架无法在保留原始 SQL 能力的同时可靠区分“合法表达式”和“注入片段”。不要把请求参数直接传入这些位置。

## 4. 本次安全修复的兼容性说明

升级时注意以下行为变化：

- 非法或复杂的标识符不再原样放行，而是作为一个完整标识符加引号并转义。依赖字段名、表名中夹带 SQL 表达式或额外语句的用法会失效。
- `Table("users u")`、`Table("users AS u")` 会规范化为 `` `users` AS `u` ``；已加引号的表名和带空格表名仍可使用。
- 结构化 Join 的表名、别名、字段和关系运算符会被校验；运算符必须在框架支持列表中。
- `Increment`/`Decrement` 不再接受 SQL 表达式作为步长，只接受整数、浮点数或纯数字字符串；`NaN`、`Inf` 和布尔值会被拒绝。
- `Count`、`Sum`、`Avg`、`Max`、`Min`、`Column` 的字段参数会作为标识符引用，支持合法限定字段和聚合字段前的 `DISTINCT`；复杂聚合表达式不再作为原始 SQL 放行。
- 子查询状态在 `Table` 覆盖或 `Reset` 后清除，避免复用 ORM 时把普通表名误当作原始子查询 SQL。
- `Truncate` 会引用表名；子查询 alias 和 savepoint 名称也会引用。
- `Data` 中的 `nil` 绑定为真正的 SQL `NULL`，不再是字面量字符串 `"null"`。
- PostgreSQL 的标识符由失败放行改为安全引用。
- Oracle 改用双引号引用标识符，MSSQL 改用方括号并转义 `]`；`Fields`/`Group` 中的简单字段名和 `Order` 的方向会被规范化，例如 `Order("uid desc")` 生成 ``ORDER BY `uid` DESC``。
- MSSQL 的方括号标识符只接受结构良好的 `[name]`：内部出现裸 `[`、裸 `]`、分号、引号、反引号或控制字符时不再原样放行，而是整体转义为单个标识符。`[a] or 1=1 --[b]` 之类的输入不会再突破引号边界。
- `Where`/`OrWhere`/`SubWhere` 的条件参数个数不在 1~4 范围内时直接报错，不再静默丢弃该条件。此前个数 ≥5 会生成不带 `WHERE` 的语句，可能造成越权读取。
- `SubWhere` 的第三个参数（条件片段）与 `Fields`/`Group`/`Order`/`Having` 使用同一套边界校验：注释、分号、不匹配括号、堆叠语句关键字会报错；`?` 与 `:N` 占位符允许出现。
- Oracle 的 `Insert`/`Update`/`Replace` 在数据解析不出任何列时与默认构造器一致，返回“传入数据为空”，不再拼出 `INSERT INTO t () VALUES` 这类非法语句，也不会因缺少 `=` 分隔而 panic。
- `Session.Execute` 会跳过前置空白与 SQL 注释后比对首个关键字，`/*x*/select ...`、`WITH ... SELECT`、`(select ...)` 等只读语句会被拒绝，请改用 `Query`。
- `Limit`/`Offset` 为负数时不输出对应子句；`Page` 的 offset 用 int64 计算并钳制上限，避免大页码乘积溢出成负数 `OFFSET`。
- SQL/慢查询/错误日志会把消息中的换行转义为 `\n` 字面量，业务数据中的换行无法伪造额外日志行。
- 事务内复用同一个 ORM 对象时，语句构建完成后的状态重置会保留表绑定，第二条语句不会再退化成空表名。
- SQL/慢查询日志只写语句骨架（不含绑定参数），日志文件权限为 0600，超过 32MiB 轮转为 `.1`，日志目录拒绝 `..` 路径穿越；进程退出前可调用 `Engin.Close()` 释放连接池和日志句柄。
- 若需防止已公开漏洞的自动升级 PR，还需在 GitHub 仓库设置中开启 Dependabot security updates；workflow 文件本身不能启用该开关。

如需保留原始 SQL 表达式，请将其视为开发者编写的可信 SQL，并通过参数绑定传入所有外部值。不可信输入必须先走字段名/排序方向白名单，不能依赖引用转义来放行。

## 小结

安全使用顺序是：优先结构化 API，值使用绑定参数，标识符使用白名单，原始 SQL 片段仅使用可信常量。

## 目录

0. [基础准备](./base.md)
1. [Select 方法](./select.md)
2. [Find/First 方法](./find.md)
3. [Update 方法](./update.md)
4. [Delete 方法](./delete.md)
5. [安全相关](./security.md)
