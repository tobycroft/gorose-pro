package gorose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type chunkRegressionUser struct {
	Uid  int    `orm:"uid"`
	Name string `orm:"name"`
}

func (chunkRegressionUser) TableName() string { return "users" }

type scanRegressionUser struct {
	Uid    int    `orm:"uid"`
	Name   string `orm:"name"`
	secret string // 未导出字段必须被扫描逻辑跳过
}

func (scanRegressionUser) TableName() string { return "users" }

func newRegressionDB(t *testing.T) *Engin {
	t.Helper()
	e, err := Open(&Config{Driver: "sqlite3", Dsn: filepath.Join(t.TempDir(), "regression.db")})
	if err != nil {
		t.Fatal(err)
	}
	e.TagName("orm")
	e.IgnoreName("ignore")
	session := e.NewSession()
	if _, err = session.Execute(`CREATE TABLE users (uid INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err = session.Execute(`INSERT INTO users (uid, name) VALUES (1,'a'),(2,'b'),(3,'c'),(4,'d'),(5,'e')`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

func TestRawFragmentsRejectInjection(t *testing.T) {
	payloads := []string{
		"uid, (SELECT 1)",
		"uid desc; DROP TABLE users",
		"uid --",
		"uid /* comment */",
		"count(*) > 1 UNION SELECT 1",
		"uid` OR 1=1",
	}
	for _, payload := range payloads {
		o := newVectorOrm(t)
		o.Table("users").Order(payload)
		if _, _, err := o.BuildSql(); err == nil {
			t.Errorf("Order 接受了注入片段 %q", payload)
		}
		o = newVectorOrm(t)
		o.Table("users").Fields(payload)
		if _, _, err := o.BuildSql(); err == nil {
			t.Errorf("Fields 接受了注入片段 %q", payload)
		}
		o = newVectorOrm(t)
		o.Table("users").Group(payload)
		if _, _, err := o.BuildSql(); err == nil {
			t.Errorf("Group 接受了注入片段 %q", payload)
		}
		o = newVectorOrm(t)
		o.Table("users").Having(payload)
		if _, _, err := o.BuildSql(); err == nil {
			t.Errorf("Having 接受了注入片段 %q", payload)
		}
	}
}

func TestIdentifiersQuotedAndOrderDirectionWhitelisted(t *testing.T) {
	o := newVectorOrm(t)
	o.Table("users").Fields("a.uid,a.age").Group("uid").Order("uid desc")
	sqlStr, _, err := o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sqlStr, "SELECT `a`.`uid`,`a`.`age`") {
		t.Fatalf("Fields 未引用标识符: %s", sqlStr)
	}
	if !strings.Contains(sqlStr, "GROUP BY `uid`") {
		t.Fatalf("Group 未引用标识符: %s", sqlStr)
	}
	if !strings.Contains(sqlStr, "ORDER BY `uid` DESC") {
		t.Fatalf("Order 未规范化方向: %s", sqlStr)
	}
	o = newVectorOrm(t)
	o.Table("users").Order("count(*) desc")
	sqlStr, _, err = o.BuildSql()
	if err != nil || !strings.Contains(sqlStr, "ORDER BY count(*) DESC") {
		t.Fatalf("聚合表达式排序被破坏: %s %v", sqlStr, err)
	}
}

func TestDriverSpecificIdentifierQuotes(t *testing.T) {
	if got := NewBuilderMsSql().AddFieldQuotes("dbo.users"); got != "[dbo].[users]" {
		t.Fatalf("MSSQL 标识符引用错误: %s", got)
	}
	if got := NewBuilderOracle(nil).AddFieldQuotes("app.users"); got != `"app"."users"` {
		t.Fatalf("Oracle 标识符引用错误: %s", got)
	}
}

func TestNilDataBindsSQLNull(t *testing.T) {
	o := newVectorOrm(t)
	o.Table("users").Data(Data{"name": nil}).Where("uid", 1)
	_, args, err := o.BuildSql("update")
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 2 || args[0] != nil {
		t.Fatalf("nil 应绑定为 SQL NULL, 实际: %#v", args)
	}
}

func TestPageWithoutLimitUsesDefault(t *testing.T) {
	o := newVectorOrm(t)
	o.Page(2)
	if o.GetOffset() != 15 {
		t.Fatalf("未设置 Limit 时 Page(2) 的 offset 错误: %d", o.GetOffset())
	}
}

func TestStructForScanSkipsUnexportedFields(t *testing.T) {
	u := &scanRegressionUser{}
	targets := structForScan(u)
	if len(targets) != 2 {
		t.Fatalf("未导出字段未正确跳过: %d", len(targets))
	}
	bindFields := getTagName(u, "orm")
	if len(bindFields) != 2 {
		t.Fatalf("查询列与扫描目标数量不一致: %v", bindFields)
	}
}

func TestChunkStructTerminatesAndBindsRows(t *testing.T) {
	e := newRegressionDB(t)
	rows := []chunkRegressionUser{}
	db := e.NewOrm().Table(&rows)
	calls := 0
	err := db.ChunkStruct(2, func() error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("ChunkStruct 调用次数错误: %d", calls)
	}
	if len(rows) != 1 || rows[0].Uid != 5 {
		t.Fatalf("ChunkStruct 最后一批绑定错误: %+v", rows)
	}
}

func TestLoggerPermissionsRotationAndTraversal(t *testing.T) {
	dir := t.TempDir()
	if got := normalizeLogDir(dir + "/../outside"); got != "./" {
		t.Fatalf("日志路径穿越未拦截: %s", got)
	}
	t.Cleanup(func() { logger = NewLogger(&LogOption{}) })
	l := NewLogger(&LogOption{FilePath: dir, EnableSqlLog: true, MaxFileSize: 1})
	l.Sql("select 1", time.Millisecond)
	l.Sql("select 2", time.Millisecond)
	l.Close()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("日志轮转未生成备份文件: %v", entries)
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("日志文件权限过宽: %s %v", entry.Name(), info.Mode().Perm())
		}
	}
}

type dynamicTable struct {
	name string
}

func (d dynamicTable) TableName() string { return d.name }

func TestSessionCloseKeepsSharedPoolUsable(t *testing.T) {
	e := newRegressionDB(t)
	first := NewOrm(e)
	second := NewOrm(e)
	first.Close()
	var u scanRegressionUser
	if _, err := second.Table(&u).Where("uid", 1).First(); err != nil {
		t.Fatalf("关闭一个 Session 后共享连接池不可用: %v", err)
	}
}

func TestTransactionPanicRollsBackAndReleases(t *testing.T) {
	e := newRegressionDB(t)
	s := e.NewSession()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("closer 内 panic 未被重新抛出")
			}
		}()
		_ = s.Transaction(func(ses ISession) error {
			if _, err := ses.Execute("INSERT INTO users (uid, name) VALUES (99, 'x')"); err != nil {
				return err
			}
			panic("boom")
		})
	}()
	next := e.NewSession()
	if err := next.Begin(); err != nil {
		t.Fatalf("panic 后事务未释放: %v", err)
	}
	_ = next.Rollback()
	row, err := NewOrm(e).Table("users").Where("uid", 99).First()
	if err != nil {
		t.Fatal(err)
	}
	if len(row) != 0 {
		t.Fatalf("panic 后的事务数据未回滚: %v", row)
	}
}

func TestOracleSubWhereFourParamsAndDefaultReject(t *testing.T) {
	o := newVectorOrm(t)
	o.table = "users"
	o.SubWhere("tenant_id", "=", "u.id = ?", []interface{}{1})
	sqlStr, args, err := NewBuilderOracle(o).BuildQuery(o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sqlStr, `"tenant_id" = (u.id = ?)`) || len(args) != 1 {
		t.Fatalf("Oracle 四参 SubWhere 构造错误: %s %v", sqlStr, args)
	}
	o = newVectorOrm(t)
	o.table = "users"
	o.Where("a", "=", 1, 2, 3)
	if _, _, err = NewBuilderOracle(o).BuildQuery(o); err == nil {
		t.Fatal("Oracle 未拒绝非法参数个数")
	}
}

func TestDynamicTableNameIsNotCached(t *testing.T) {
	first := newVectorOrm(t)
	first.Table(dynamicTable{name: "tenant_a"})
	sqlA, _, err := first.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	second := newVectorOrm(t)
	second.Table(dynamicTable{name: "tenant_b"})
	sqlB, _, err := second.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sqlA, "`tenant_a`") || !strings.Contains(sqlB, "`tenant_b`") {
		t.Fatalf("动态表名被缓存: %s / %s", sqlA, sqlB)
	}
}

// ==== 第二轮安全复审修复的回归用例 ====

func TestMssqlBracketIdentifierRejectsEscape(t *testing.T) {
	b := NewBuilderMsSql()
	payloads := []string{
		"[a] or 1=1 --[b]",
		"[x] ; DROP TABLE users --[y]",
		"[a]]; DELETE FROM users; --[b]",
	}
	for _, p := range payloads {
		quoted := b.AddFieldQuotes(p)
		if !strings.HasPrefix(quoted, "[[") {
			t.Errorf("MSSQL 未对恶意方括号片段整体转义: %q => %q", p, quoted)
		}
		if strings.Contains(quoted, "]]; ") {
			// 原始 ] 必须被转义成 ]], 保证不提前闭合
			if !strings.Contains(quoted, "]]]") {
				t.Errorf("MSSQL 方括号未正确转义: %q => %q", p, quoted)
			}
		}
	}
	// 结构良好的方括号标识符应原样保留
	if got := b.AddFieldQuotes("[dbo].[users]"); got != "[dbo].[users]" {
		t.Errorf("合法方括号标识符被改动: %s", got)
	}
	// 结构良好但内部含转义 ] 的标识符应保留
	if got := b.AddFieldQuotes("[a]]b]"); got != "[a]]b]" {
		t.Errorf("含转义 ] 的合法标识符被改动: %s", got)
	}
}

func TestWhereParamCountOutOfRangeErrors(t *testing.T) {
	o := newVectorOrm(t)
	o.Table("users").Where("tenant_id", "=", 1, 2, 3)
	sqlStr, _, err := o.BuildSql()
	if err == nil {
		t.Fatalf("where 参数个数越界未报错, 可能静默丢弃条件: %s", sqlStr)
	}
}

func TestSubWhereFragmentValidated(t *testing.T) {
	o := newVectorOrm(t)
	o.Table("users").SubWhere("id", "=", "1=1) OR (1=1", []interface{}{1})
	if _, _, err := o.BuildSql(); err == nil {
		t.Fatal("SubWhere 未拦截括号逃逸片段")
	}
	// 带占位符的合法片段应通过
	o = newVectorOrm(t)
	o.Table("users").SubWhere("id", "=", "u.id = ?", []interface{}{1})
	if _, _, err := o.BuildSql(); err != nil {
		t.Fatalf("合法 SubWhere 片段被误拦: %v", err)
	}
}

func TestOracleEmptyDataRejected(t *testing.T) {
	for _, oper := range []string{"insert", "update", "replace"} {
		o := newVectorOrm(t)
		o.table = "users"
		o.Data(12345) // 非 struct/map/slice/string, 解析不出列
		if oper != "delete" {
			o.Where("id", 1)
		}
		if _, _, err := NewBuilderOracle(o).BuildExecute(o, oper); err == nil {
			t.Errorf("Oracle %s 空数据未报错", oper)
		}
	}
}

func TestOracleReplaceMalformedDataNoPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("BuildReplace 发生 panic: %v", r)
		}
	}()
	_, _, _, _, _, err := NewBuilderOracle(nil).BuildReplace("name", "id = :1")
	if err == nil {
		t.Fatal("缺少 = 分隔的 update 片段未报错")
	}
}

func TestLoggerEscapesNewlines(t *testing.T) {
	dir := t.TempDir()
	l := NewLogger(&LogOption{FilePath: dir, EnableSqlLog: true})
	l.Sql("select 1\n[ERROR] 2026-01-01 00:00:00 --- 0 --- fake", time.Millisecond)
	l.Close()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("日志文件缺失: %v %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "\n") != 1 {
		t.Fatalf("日志换行注入未被转义: %q", data)
	}
	if !strings.Contains(string(data), `\n[ERROR]`) {
		t.Fatalf("换行未转义为字面量: %q", data)
	}
}

func TestExecuteRejectsReadOnlyWithCommentPrefix(t *testing.T) {
	e := newRegressionDB(t)
	s := e.NewSession()
	for _, sql := range []string{"/*x*/select 1", "  -- c\n select 1", "SHOW TABLES", "EXPLAIN SELECT 1"} {
		if _, err := s.Execute(sql); err == nil {
			t.Errorf("Execute 放行了只读语句: %q", sql)
		}
	}
	// 写入语句仍应正常执行
	if _, err := s.Execute("INSERT INTO users (uid, name) VALUES (10, 'j')"); err != nil {
		t.Fatalf("Execute 误拦写入语句: %v", err)
	}
}

func TestLimitOffsetRejectNegativeAndOverflow(t *testing.T) {
	o := newVectorOrm(t)
	o.Table("users").Limit(-5).Offset(-10)
	sqlStr, _, err := o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sqlStr, "LIMIT") || strings.Contains(sqlStr, "OFFSET") {
		t.Fatalf("负数 limit/offset 仍被输出: %s", sqlStr)
	}

	o = newVectorOrm(t)
	o.Table("users").Limit(1 << 40).Page(1 << 30)
	sqlStr, _, err = o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sqlStr, "OFFSET -") {
		t.Fatalf("Page 计算溢出成负数 OFFSET: %s", sqlStr)
	}
}

func TestTransactionOrmReuseKeepsTableBinding(t *testing.T) {
	o := newVectorOrm(t)
	o.SetTransaction(true)
	o.Table("users").Where("tenant_id", 1)
	first, _, err := o.BuildSql()
	if err != nil || !strings.Contains(first, "`users`") {
		t.Fatalf("事务内首次构建错误: %s %v", first, err)
	}
	o.Where("tenant_id", 2)
	second, _, err := o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(second, "`users`") {
		t.Fatalf("事务内复用 Orm 后表绑定丢失: %s", second)
	}
}
